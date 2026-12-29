package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/reply"
	"devdomain/lang"
)

const pass = "correct horse 電池"

// locked 是設了密碼的管理畫面，cookie 是設密碼的那個瀏覽器的。
func locked(t *testing.T) (c *client, cookie string) {
	t.Helper()
	c = open(t, nil)
	w := c.send("PUT", "/api/password", map[string]string{"password": pass})
	c.want(w, http.StatusOK, nil)
	return c, cookieIn(t, w)
}

func cookieIn(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	list := w.Result().Cookies()
	if len(list) != 1 || list[0].Name != loginCookie || !list[0].HttpOnly || list[0].SameSite != http.SameSiteStrictMode || list[0].Path != "/" {
		t.Fatalf("cookie 是 %v", list)
	}
	return loginCookie + "=" + list[0].Value
}

func TestNoPasswordByDefault(t *testing.T) {
	c := open(t, nil)
	var s struct{ Login loginView }
	c.want(c.send("GET", "/api/state", nil), http.StatusOK, &s)
	if s.Login.On || s.Login.Token {
		t.Errorf("得到 %+v", s.Login)
	}
	c.want(c.send("GET", "/metrics", nil), http.StatusOK, nil)
}

// 每一個都試，之後新加的也會試到。
func TestEverythingNeedsSignIn(t *testing.T) {
	c, cookie := locked(t)
	routes := append([]string{"POST /mcp", "GET /mcp"}, c.s.routes...)
	if len(routes) < 60 {
		t.Fatalf("只找到 %d 個", len(routes))
	}
	wild := regexp.MustCompile(`\{[^}]*\}`)
	for _, pattern := range routes {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			method, path = "GET", pattern
		}
		path = wild.ReplaceAllString(path, "x")
		for what, h := range map[string][]string{"什麼都沒帶": {}, "亂猜的": {"Cookie", loginCookie + "=guess", "Authorization", "Bearer guess", control.TokenHeader, "guess"}, "空白的": {"Cookie", loginCookie + "=", "Authorization", "Bearer ", control.TokenHeader, ""}} {
			w := c.send(method, path, nil, h...)
			var e reply.Error
			if json.Unmarshal(w.Body.Bytes(), &e); w.Code != http.StatusUnauthorized || e.Code != "login" {
				t.Errorf("%s %s：得到 %d %.80s", what, pattern, w.Code, w.Body)
			}
		}
	}
	c.want(c.send("GET", "/api/state", nil, "Cookie", cookie), http.StatusOK, nil)
	c.want(c.send("GET", "/metrics", nil, "Cookie", cookie), http.StatusOK, nil)
	for _, path := range []string{"/", "/logs", "/assets/app.js", "/connect.ps1"} { // 登入的畫面要載得到
		if w := c.send("GET", path, nil); w.Code == http.StatusUnauthorized {
			t.Errorf("%s 得到 %d", path, w.Code)
		}
	}
	if w := c.send("GET", "/api/cert/root.crt", nil); w.Code == http.StatusUnauthorized {
		t.Error("根憑證是公開的")
	}
}

func TestPageBeforeSignIn(t *testing.T) {
	c, cookie := locked(t)
	c.want(c.send("PATCH", "/api/preferences", map[string]any{"view": map[string]string{"start": "secret-project"}}, "Cookie", cookie), http.StatusOK, nil)
	if text := c.send("GET", "/", nil).Body.String(); strings.Contains(text, "secret-project") || !strings.Contains(text, `data-view="{}"`) {
		t.Errorf("登入之前看得到 %s", text)
	}
	if text := c.send("GET", "/", nil, "Cookie", cookie).Body.String(); !strings.Contains(text, "secret-project") {
		t.Errorf("登入之後得到 %s", text)
	}
}

func TestSignInAndOut(t *testing.T) {
	c, first := locked(t)
	w := c.send("POST", "/api/login", map[string]string{"password": pass}, "X-Forwarded-Proto", "https")
	c.want(w, http.StatusOK, nil)
	second := cookieIn(t, w)
	if x := w.Result().Cookies()[0]; !x.Secure || x.MaxAge != 7*24*3600 {
		t.Errorf("https 打開的要加上 Secure：%v", x)
	}
	c.want(c.send("DELETE", "/api/login", nil, "Cookie", second), http.StatusOK, nil)
	c.want(c.send("GET", "/api/state", nil, "Cookie", second), http.StatusUnauthorized, nil)
	c.want(c.send("GET", "/api/state", nil, "Cookie", first), http.StatusOK, nil)

	for _, h := range [][]string{{"Sec-Fetch-Site", "cross-site", "Origin", "https://evil.test"}, {"Host", "evil.test"}} {
		if w := c.send("POST", "/api/login", map[string]string{"password": pass}, h...); w.Code != http.StatusForbidden {
			t.Errorf("別的網站不能替使用者登入，得到 %d", w.Code)
		}
	}

	var e struct{ Problems config.Problems }
	c.want(c.send("PUT", "/api/password", map[string]string{"now": "wrong password", "password": "another password"}, "Cookie", first), http.StatusUnprocessableEntity, &e)
	if len(e.Problems) != 1 || e.Problems[0].Field != "now" {
		t.Errorf("得到 %+v", e)
	}
	c.want(c.send("PUT", "/api/password", map[string]string{"now": pass, "password": "short"}, "Cookie", first), http.StatusUnprocessableEntity, &e)
	if len(e.Problems) != 1 || e.Problems[0].Field != "password" {
		t.Errorf("得到 %+v", e)
	}
	w = c.send("PUT", "/api/password", map[string]string{"now": pass, "password": "another password"}, "Cookie", first)
	c.want(w, http.StatusOK, nil)
	c.want(c.send("GET", "/api/state", nil, "Cookie", first), http.StatusUnauthorized, nil)
	third := cookieIn(t, w)
	c.want(c.send("GET", "/api/state", nil, "Cookie", third), http.StatusOK, nil)
	c.want(c.send("PUT", "/api/password", map[string]string{"now": "another password", "password": ""}, "Cookie", third), http.StatusOK, nil)
	c.want(c.send("GET", "/api/state", nil), http.StatusOK, nil)
}

func TestWrongPasswordSlowsDown(t *testing.T) {
	c, _ := locked(t)
	for range 3 {
		c.want(c.send("POST", "/api/login", map[string]string{"password": "wrong password"}), http.StatusUnprocessableEntity, nil)
	}
	w := c.send("POST", "/api/login", map[string]string{"password": pass})
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" || len(w.Result().Cookies()) != 0 {
		t.Errorf("等的時候對的也不收，得到 %d %v", w.Code, w.Header())
	}
}

func TestTokenIsOnlyForPrograms(t *testing.T) {
	c, cookie := locked(t)
	var got struct{ Token string }
	c.want(c.send("POST", "/api/token", nil, "Cookie", cookie), http.StatusOK, &got)
	with := []string{"Authorization", "Bearer " + got.Token}
	c.want(c.send("GET", "/metrics", nil, with...), http.StatusOK, nil)
	hello := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "x", "version": "1"}}}
	if w := c.send("POST", "/mcp", hello, append(with, "Accept", "application/json, text/event-stream", "Content-Type", "application/json")...); w.Code != http.StatusOK {
		t.Errorf("AI 工具得到 %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"GET /api/state", "GET /api/export", "PUT /api/settings", "POST /api/token", "PUT /api/password", "GET /api/host/state"} {
		method, path, _ := strings.Cut(path, " ")
		if w := c.send(method, path, nil, with...); w.Code != http.StatusUnauthorized {
			t.Errorf("token 不能用在 %s %s，得到 %d", method, path, w.Code)
		}
	}
	c.want(c.send("DELETE", "/api/token", nil, "Cookie", cookie), http.StatusOK, nil)
	c.want(c.send("GET", "/metrics", nil, with...), http.StatusUnauthorized, nil)
}

// 背景程式更新時要看新版起來了沒，只有這一個可以用它的 token。
func TestUpdaterCanLook(t *testing.T) {
	c, _ := locked(t)
	c.s.Engine.HostToken = "host-secret"
	with := []string{control.TokenHeader, "host-secret"}
	c.want(c.send("GET", "/api/state", nil, with...), http.StatusOK, nil)
	c.want(c.send("GET", "/api/export", nil, with...), http.StatusUnauthorized, nil)
	c.want(c.send("PUT", "/api/settings", nil, with...), http.StatusUnauthorized, nil)
}

// 密碼、cookie 和 token 不能出現在使用者會拿給別人看的地方。
func TestSecretsStayHidden(t *testing.T) {
	c, cookie := locked(t)
	var got struct{ Token string }
	c.want(c.send("POST", "/api/token", nil, "Cookie", cookie), http.StatusOK, &got)
	for range 3 {
		c.send("POST", "/api/login", map[string]string{"password": "wrong-secret"})
	}
	s := config.NewSite()
	s.Domains, s.Type, s.Body = []string{"shop"}, config.TypeRespond, "ok"
	c.want(c.send("POST", "/api/sites", siteBody{Site: s}, "Cookie", cookie), http.StatusOK, nil)
	var all strings.Builder
	for _, path := range []string{"/api/state", "/api/export", "/api/history", "/api/events?limit=500", "/api/logs?limit=500", "/api/messages?limit=500", "/api/caddyfile", "/metrics"} {
		all.WriteString(c.send("GET", path, nil, "Cookie", cookie).Body.String())
	}
	err := filepath.WalkDir(c.s.Engine.DataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || strings.Contains(path, "caddy") {
			return err
		}
		b, err := os.ReadFile(path)
		all.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for what, secret := range map[string]string{"密碼": pass, "打錯的密碼": "wrong-secret", "cookie": strings.TrimPrefix(cookie, loginCookie+"="), "token": got.Token} {
		if strings.Contains(all.String(), secret) {
			t.Errorf("%s出現在輸出或檔案裡", what)
		}
	}
	list, _, err := c.s.Engine.EventsAfter(t.Context(), engine.EventCursor{}, 100, lang.Source)
	if err != nil {
		t.Fatal(err)
	}
	text := ""
	for _, e := range list {
		if e.Kind == events.Settings {
			text += e.Text + "\n"
		}
	}
	if !strings.Contains(text, "設定管理畫面的密碼") || !strings.Contains(text, "產生給程式用的 token") {
		t.Errorf("事件是 %s", text)
	}
}
