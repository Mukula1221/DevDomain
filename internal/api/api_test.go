package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/moving"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
	"devdomain/internal/testkit/freeport"
)

type client struct {
	t *testing.T
	s *Server
	h http.Handler
}

func open(t *testing.T, github http.Handler) *client {
	t.Helper()
	t.Parallel()
	e := testkit.Open(t, github)
	middle := testkit.Filter(t, e)
	sup, _ := testkit.Start(t, e)
	s := &Server{Engine: e, Supervisor: sup, Filter: middle, Version: "0.0.0", Token: "tok", UI: fstest.MapFS{
		"index.html":    {Data: []byte(`<html lang="x"><title>DevDomain</title>`)},
		"assets/app.js": {Data: []byte("1")},
	}}
	return &client{t: t, s: s, h: s.Handler()}
}

func (c *client) send(method, path string, body any, headers ...string) *httptest.ResponseRecorder {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "http://localhost:8900"+path, r)
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	return w
}

func (c *client) want(w *httptest.ResponseRecorder, status int, into any) {
	c.t.Helper()
	if w.Code != status {
		c.t.Fatalf("得到 %d %s；要的是 %d", w.Code, w.Body, status)
	}
	if into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			c.t.Fatalf("%v：%s", err, w.Body)
		}
	}
}

func site(domain string) config.Site {
	s := config.NewSite()
	s.Domains, s.Type, s.Body = []string{domain}, config.TypeRespond, "ok"
	return s
}

func TestBlocksOtherWebsites(t *testing.T) {
	c := open(t, nil)
	for name, h := range map[string][]string{
		"別的網站送來的":       {"Sec-Fetch-Site", "cross-site", "Origin", "https://evil.test"},
		"別的本機網域送來的":     {"Sec-Fetch-Site", "same-site", "Origin", "https://shop.localhost"},
		"舊瀏覽器只送 Origin": {"Origin", "https://evil.test"},
		"網域指到本機":        {"Host", "evil.test"},
	} {
		if w := c.send("POST", "/api/service/pause", nil, h...); w.Code != http.StatusForbidden {
			t.Errorf("%s：得到 %d", name, w.Code)
		}
	}
	if cfg, _ := c.s.Engine.Store.Load(); cfg.Paused {
		t.Error("被擋掉的請求不能生效")
	}
	if w := c.send("GET", "/api/state", nil, "Host", "evil.test"); w.Code != http.StatusForbidden {
		t.Errorf("別的網域不能讀到設定：%d", w.Code)
	}
	for _, host := range []string{"localhost:8900", "127.0.0.1:8900", "[::1]:8900", "devdomain.localhost"} {
		c.want(c.send("POST", "/api/service/start", nil, "Host", host, "Sec-Fetch-Site", "same-origin"), 200, nil)
	}
	policy := c.send("GET", "/", nil).Header().Get("Content-Security-Policy")
	for _, want := range []string{"frame-ancestors 'none'", "default-src 'self'", "connect-src 'self' https://devdomain.localhost:*;"} {
		if !strings.Contains(policy, want) {
			t.Errorf("管理畫面的規則少了 %s", want)
		}
	}
}

func TestSiteLifecycle(t *testing.T) {
	c := open(t, nil)
	var a config.Site
	c.want(c.send("POST", "/api/sites", map[string]any{"site": site("https://Shop.localhost/")}), 200, &a)
	if a.ID == "" || a.Rev != 1 || a.Domains[0] != "shop.localhost" {
		t.Fatalf("得到 %+v", a)
	}
	var bad reply.Error
	c.want(c.send("POST", "/api/sites", map[string]any{"site": site("shop")}), 422, &bad)
	if bad.Code != "invalid" || bad.Problems[0].Field != "domains" {
		t.Errorf("得到 %+v", bad)
	}

	changed := a
	changed.Body = "new"
	c.want(c.send("PUT", "/api/sites/"+a.ID, map[string]any{"site": changed}), 200, nil)
	c.want(c.send("PUT", "/api/sites/"+a.ID, map[string]any{"site": changed}), 409, &bad)
	if bad.Code != "stale" {
		t.Errorf("得到 %+v", bad)
	}
	c.want(c.send("POST", "/api/sites/"+a.ID+"/pause", nil), 200, nil)
	c.want(c.send("POST", "/api/sites/"+a.ID+"/dance", nil), 404, nil)

	var st stateBody
	c.want(c.send("GET", "/api/state", nil), 200, &st)
	if len(st.Config.Sites) != 1 || !st.Config.Sites[0].Paused || st.Service.State != "running" || st.Cert == nil || st.Defaults.Site.Options.DialTimeout != "3s" {
		t.Errorf("得到 %+v", st)
	}
	if want := fmt.Sprintf("https://devdomain.localhost:%d/.devdomain/trust", c.s.Engine.HTTPSPort); st.App.TrustURL != want {
		t.Errorf("得到 %s", st.App.TrustURL)
	}

	c.want(c.send("DELETE", "/api/sites/"+a.ID, nil), 200, nil)
	c.want(c.send("DELETE", "/api/sites/"+a.ID, nil), 404, &bad)
	if bad.Code != "gone" {
		t.Errorf("得到 %+v", bad)
	}
}

func TestPreviewDoesNotSave(t *testing.T) {
	c := open(t, nil)
	var got map[string]string
	c.want(c.send("POST", "/api/preview", map[string]any{"site": site("shop")}), 200, &got)
	if !strings.Contains(got["caddyfile"], "https://shop.localhost {") || strings.Contains(got["caddyfile"], "admin") {
		t.Errorf("得到 %s", got["caddyfile"])
	}
	if cfg, _ := c.s.Engine.Store.Load(); len(cfg.Sites) != 0 {
		t.Error("預覽不能存檔")
	}
}

func TestReachIsCheckedInTheBackground(t *testing.T) {
	c := open(t, nil)
	s := config.NewSite()
	s.Domains, s.Targets = []string{"shop"}, []string{fmt.Sprintf("localhost:%d", freeport.Pick(t))}
	c.want(c.send("POST", "/api/sites", map[string]any{"site": s}), 200, nil)
	var st stateBody
	for range 50 {
		c.want(c.send("GET", "/api/state", nil), 200, &st)
		if st.Reach[s.Targets[0]] != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Reach[s.Targets[0]] != "refused" {
		t.Errorf("得到 %v", st.Reach)
	}
}

func TestSettingsResetHistoryImportExport(t *testing.T) {
	c := open(t, nil)
	c.want(c.send("POST", "/api/sites", map[string]any{"site": site("shop")}), 200, nil)

	bad := config.DefaultSettings()
	bad.IdleTimeout = "很久"
	var e reply.Error
	c.want(c.send("PUT", "/api/settings", bad), 422, &e)
	if e.Problems[0].Field != "settings.idleTimeout" {
		t.Errorf("得到 %+v", e)
	}
	good := config.DefaultSettings()
	good.LogKeep = 7
	c.want(c.send("PUT", "/api/settings", good), 200, nil)

	exported := c.send("GET", "/api/export", nil)
	if !strings.Contains(exported.Header().Get("Content-Disposition"), "devdomain-") {
		t.Errorf("得到 %v", exported.Header())
	}
	c.want(c.send("POST", "/api/reset", map[string]bool{"all": true}), 200, nil)
	var h []config.Entry
	c.want(c.send("GET", "/api/history", nil), 200, &h)
	if h[0].Label != "全部重設" || h[0].Sites != 0 {
		t.Errorf("得到 %+v", h[0])
	}

	c.want(c.send("POST", "/api/import", json.RawMessage(exported.Body.Bytes())), 200, nil)
	if cfg, _ := c.s.Engine.Store.Load(); len(cfg.Sites) != 1 || cfg.Settings.LogKeep != 7 {
		t.Errorf("匯入之後得到 %+v", cfg)
	}
	for _, junk := range []string{`{}`, `[]`, `{"name":"some package"}`, `{"schema":99,"sites":[]}`, `不是 JSON`} {
		req := httptest.NewRequest("POST", "http://localhost/api/import", strings.NewReader(junk))
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, req)
		if w.Code != 400 {
			t.Errorf("匯入 %s 得到 %d", junk, w.Code)
		}
	}
	if cfg, _ := c.s.Engine.Store.Load(); len(cfg.Sites) != 1 {
		t.Error("匯入失敗時，原本的設定要留著")
	}
	c.want(c.send("POST", "/api/history/"+h[0].ID+"/restore", nil), 200, nil)
	c.want(c.send("POST", "/api/history/nope/restore", nil), 404, nil)
}

// 選了 nginx 或 Caddy 的設定檔，先說看到什麼。要不要加進來，由畫面再送一次。
func TestReadForeign(t *testing.T) {
	c := open(t, nil)
	c.want(c.send("POST", "/api/sites", map[string]any{"site": site("shop")}), 200, nil)
	read := func(name, text string) (plan moving.Plan) {
		t.Helper()
		c.want(c.send("POST", "/api/import/read", map[string]string{"name": name, "text": text}), 200, &plan)
		return plan
	}
	plan := read("nginx.conf", "server { server_name shop.example.com; location / { proxy_pass http://localhost:3000; } }\nserver { server_name docs.example.com; root /srv; limit_req x; }")
	if plan.From != "nginx" || len(plan.Sites) != 2 || plan.Sites[0].Taken[0] != "shop.localhost" || plan.Sites[0].Waits || !plan.Sites[1].Waits || plan.Sites[1].Left[0].Why != "這裡沒有這個功能" {
		t.Errorf("得到 %+v", plan)
	}
	if plan = read("Caddyfile", "api.example.com {\n\treverse_proxy localhost:4000\n}\n"); plan.From != "caddy" || plan.Sites[0].Site.Targets[0] != "localhost:4000" {
		t.Errorf("得到 %+v", plan)
	}
	// nginx 當成一般文字的，Caddy 會換成 container 裡的內容
	if leak := read("a.conf", `server { server_name x.example.com; add_header X "{env.DEVDOMAIN_HOST_TOKEN}"; location / { proxy_pass http://example.org; } }`); len(leak.Sites[0].Problems) == 0 {
		t.Errorf("會把 token 送出去的不能加：%+v", leak.Sites[0])
	}
	if cfg, _ := c.s.Engine.Store.Load(); len(cfg.Sites) != 1 {
		t.Errorf("只是看，不能加進來：%+v", cfg.Sites)
	}
	add := map[string]any{"schema": 1, "sites": []config.Site{plan.Sites[0].Site}}
	c.want(c.send("POST", "/api/import?add", add), 200, nil)
	if cfg, _ := c.s.Engine.Store.Load(); len(cfg.Sites) != 2 || cfg.Sites[1].Domains[0] != "api.localhost" {
		t.Errorf("得到 %+v", cfg.Sites)
	}
	for _, text := range []string{"server {\n listen 80\n}", "respond ok\n}", ""} {
		c.want(c.send("POST", "/api/import/read", map[string]string{"text": text}), 400, nil)
	}
}

// 匯出檔會拿去給別人，不能有密碼。匯入之後還沒重新填的，不能變成不用登入就打得開。
func TestExportCanBeShared(t *testing.T) {
	c := open(t, nil)
	locked := site("shop")
	locked.Options.Username = "demo"
	c.want(c.send("POST", "/api/sites", map[string]any{"site": locked, "password": "hunter2"}), 200, nil)
	exported := c.send("GET", "/api/export", nil).Body.String()
	if strings.Contains(exported, "$2a$") || !strings.Contains(exported, `"username":"demo"`) {
		t.Errorf("得到 %s", exported)
	}
	load := func() (config.Site, []string) {
		var got struct{ Waiting []string }
		c.want(c.send("POST", "/api/import", json.RawMessage(exported)), 200, &got)
		cfg, err := c.s.Engine.Store.Load()
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Sites[0], got.Waiting
	}
	if s, waiting := load(); s.Paused || s.Options.PasswordHash == "" || waiting == nil || len(waiting) != 0 {
		t.Errorf("原本就有的要沿用：%+v %v", s, waiting)
	}
	c.want(c.send("POST", "/api/reset", map[string]bool{"all": true}), 200, nil)
	s, waiting := load()
	if !s.Paused || len(waiting) != 1 || waiting[0] != "shop.localhost" {
		t.Errorf("沒有密碼的要先暫停：%+v %v", s, waiting)
	}
	var e reply.Error
	c.want(c.send("POST", "/api/sites/"+s.ID+"/start", nil), 422, &e)
	if e.Problems[0].Field != "options.password" {
		t.Errorf("得到 %+v", e)
	}
	c.want(c.send("PUT", "/api/sites/"+s.ID, map[string]any{"site": s, "password": "hunter2"}), 200, nil)
	c.want(c.send("POST", "/api/sites/"+s.ID+"/start", nil), 200, nil)
}

func TestBrokenConfigIsExplained(t *testing.T) {
	c := open(t, nil)
	if err := os.WriteFile(filepath.Join(c.s.Engine.DataDir, "devdomain", "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var st stateBody
	c.want(c.send("GET", "/api/state", nil), 200, &st)
	if st.Error == nil || st.Error.Code != "broken" || st.Config != nil {
		t.Errorf("得到 %+v", st.Error)
	}
}

func TestRestartAndLogs(t *testing.T) {
	c := open(t, nil)
	s := site("shop")
	s.Options.HTTPS = config.HTTPSOff
	c.want(c.send("POST", "/api/sites", map[string]any{"site": s}), 200, nil)
	c.want(c.send("POST", "/api/service/restart", nil), 200, nil)
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/hello", c.s.Engine.HTTPPort), nil)
	req.Host = "shop.localhost"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("重新啟動回報完成之後要馬上能用：%v", err)
	}
	res.Body.Close()
	var got struct {
		Entries []struct{ URI, Host string }
		Next    string
	}
	for range 50 {
		c.want(c.send("GET", "/api/logs", nil), 200, &got)
		if len(got.Entries) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(got.Entries) != 1 || got.Entries[0].URI != "/hello" || got.Entries[0].Host != "shop.localhost" {
		t.Errorf("得到 %+v", got)
	}
	c.want(c.send("GET", "/api/messages", nil), 200, nil)
	c.want(c.send("DELETE", "/api/logs", nil), 200, nil)
	c.want(c.send("GET", "/api/logs", nil), 200, &got)
	if len(got.Entries) != 0 {
		t.Errorf("清空之後得到 %+v", got)
	}
}

func TestCertFoldersAndStaticFiles(t *testing.T) {
	c := open(t, nil)
	w := c.send("GET", "/api/cert/root.crt", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "BEGIN CERTIFICATE") || strings.Contains(w.Body.String(), "PRIVATE") {
		t.Errorf("得到 %d %s", w.Code, w.Body)
	}
	for _, d := range []string{"docs/guide", ".git/x", "node_modules/y"} {
		if err := os.MkdirAll(filepath.Join(c.s.Engine.SitesDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var folders []string
	c.want(c.send("GET", "/api/folders", nil), 200, &folders)
	if strings.Join(folders, ",") != "docs,docs/guide" {
		t.Errorf("得到 %v", folders)
	}
	if w := c.send("GET", "/logs", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "DevDomain") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("畫面自己的網址要回首頁：%d %s", w.Code, w.Body)
	}
	if w := c.send("GET", "/assets/app.js", nil); !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("得到 %v", w.Header())
	}
	if w := c.send("GET", "/api/nope", nil); w.Code != 404 {
		t.Errorf("得到 %d", w.Code)
	}
	if w := c.send("GET", "/.devdomain/ping", nil); w.Body.String() != "tok" {
		t.Errorf("得到 %s", w.Body)
	}
}

func TestUpdateChecksAndReportsFailure(t *testing.T) {
	c := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			http.Redirect(w, r, "/tag/v99.0.0", http.StatusFound)
			return
		}
		http.NotFound(w, r) // 新版的檔案下載不到
	}))
	var st stateBody
	c.want(c.send("POST", "/api/update/check", nil), 200, nil)
	c.want(c.send("GET", "/api/state", nil), 200, &st)
	if !st.Caddy.Newer || st.Caddy.Latest != "v99.0.0" {
		t.Fatalf("得到 %+v", st.Caddy)
	}
	c.want(c.send("POST", "/api/update/apply", map[string]string{"version": "v1.0.0"}), 400, nil)
	c.want(c.send("POST", "/api/update/apply", map[string]string{"version": "v99.0.0"}), 202, nil)
	for range 100 {
		c.want(c.send("GET", "/api/state", nil), 200, &st)
		if st.Update != nil && st.Update.Step == stepFailed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Update == nil || st.Update.Step != stepFailed || st.Update.Error == "" || st.Caddy.Current == "v99.0.0" {
		t.Errorf("得到 %+v", st.Update)
	}
	c.want(c.send("DELETE", "/api/notice", nil), 200, nil)
	c.want(c.send("POST", "/api/update/skip", map[string]string{"version": "v99.0.0"}), 200, nil)
	c.want(c.send("GET", "/api/state", nil), 200, &st)
	if st.Update != nil || !st.Caddy.Skipped {
		t.Errorf("得到 %+v %+v", st.Update, st.Caddy)
	}
}

func TestDetectHost(t *testing.T) {
	c := open(t, nil)
	called := false
	c.s.Detect = func(context.Context) error { called = true; return nil }
	c.want(c.send("POST", "/api/host/detect", nil), 200, nil)
	if !called {
		t.Error("沒有重新偵測")
	}
	var _ engine.Options
}
