package caddyfile

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"devdomain/internal/config"
)

// hostProgram 代替 devdomain-host：回報收到什麼，stopped 開頭的網域說沒有在跑。
func hostProgram(t *testing.T) (*httptest.Server, func(*Env)) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Host, "stopped") {
			w.Header().Set("X-DevDomain-Page", "stopped")
			w.WriteHeader(http.StatusBadGateway)
			io.WriteString(w, "DevDomain: 沒有在跑")
			return
		}
		if strings.HasPrefix(r.Host, "closed") {
			w.Header().Set("X-DevDomain-Page", "unreachable")
			w.WriteHeader(http.StatusBadGateway)
			io.WriteString(w, "DevDomain: localhost:5173 沒有回應")
			return
		}
		if strings.HasPrefix(r.Host, "starting") {
			w.Header().Set("X-DevDomain-Page", "starting")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if strings.HasPrefix(r.Host, "missing") {
			w.Header().Set("X-DevDomain-Page", "missing")
			if !strings.HasPrefix(r.Host, "missing-all") {
				w.Header().Set("X-DevDomain-Detail", "https://auto.localhost:8443 https://api.auto.localhost:8443")
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if page, _, found := strings.Cut(r.Host, "-page"); found { // 例如 nofile-page.localhost
			w.Header().Set("X-DevDomain-Page", page)
			w.Header().Set("X-DevDomain-Detail", "docs/a<b>.txt 不存在")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasPrefix(r.Host, "away") {
			w.Header().Set("X-DevDomain-Page", "away")
			w.Header().Set("X-DevDomain-Detail", "找不到 test.example.com <b>")
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(echoed{Server: "host", Method: r.Method, Host: r.Host, Path: r.URL.RequestURI(), Header: r.Header})
	}))
	t.Cleanup(srv.Close)
	return srv, func(e *Env) { e.HostPort = portOf(t, srv.URL) }
}

func portOf(t *testing.T, address string) int {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func manualSite(domain string) config.Site {
	s := config.NewSite()
	s.ID, s.Domains, s.Type, s.Body = "id-"+domain, []string{domain}, config.TypeRespond, "手動的"
	return s
}

func TestAutoRule(t *testing.T) {
	t.Parallel()
	srv, on := hostProgram(t)
	s := startCaddy(t, newConfig(t, manualSite("shop.localhost")), nil, on)
	html := []string{"Accept", "text/html"}

	if r := s.get(t, s.https("shop.localhost", "/")); r.body != "手動的" {
		t.Errorf("自己新增的網域要優先，得到 %q", r.body)
	}
	r := s.get(t, s.https("api.other.localhost", "/a?b=1"))
	if r.echo.Server != "host" || r.echo.Path != "/a?b=1" || r.echo.Host != "api.other.localhost:"+strconv.Itoa(s.env.HTTPSPort) || r.echo.Header.Get("X-Forwarded-Proto") != "https" {
		t.Errorf("沒有設定過的網域要交給 devdomain-host：%+v", r.echo)
	}
	if r := s.get(t, s.https("localhost", "/")); r.echo.Server != "host" {
		t.Errorf("https://localhost 也要交給 devdomain-host：%+v", r)
	}
	if r := s.get(t, s.http("other.localhost", "/x?y=1")); r.status != 308 || r.header.Get("Location") != s.https("other.localhost", "/x?y=1") {
		t.Errorf("http 要轉到 https：%d %s", r.status, r.header.Get("Location"))
	}
	for _, domain := range []string{"evil.test", "a.b.c.localhost"} {
		if res, err := s.client.Get(s.https(domain, "/")); err == nil {
			res.Body.Close()
			t.Errorf("不能替 %s 簽憑證", domain)
		}
	}

	r = s.get(t, s.https("stopped-x.localhost", "/"), html...)
	if r.status != 502 || r.header.Get("X-DevDomain-Page") != "stopped" || !strings.Contains(r.body, "<h1>stopped-x.localhost 沒有在跑</h1>") {
		t.Errorf("要換成提示頁：%d %v %s", r.status, r.header, r.body)
	}
	if r := s.get(t, s.https("stopped-x.localhost", "/"), "Accept", "application/json"); r.status != 502 || strings.Contains(r.body, "<") {
		t.Errorf("程式呼叫時不要給網頁：%d %s", r.status, r.body)
	}
	r = s.get(t, s.https("starting-x.localhost", "/"), html...)
	if r.status != 503 || !strings.Contains(r.body, "<h1>starting-x.localhost 正在啟動</h1>") {
		t.Errorf("正在啟動的提示頁不對：%d %s", r.status, r.body)
	}
	r = s.get(t, s.https("away-x.localhost", "/"), html...)
	if r.status != 502 || r.header.Get("X-DevDomain-Page") != "away" || !strings.Contains(r.body, "找不到 test.example.com &lt;b&gt;") {
		t.Errorf("別台主機連不到時要說明原因：%d %s", r.status, r.body)
	}
	srv.Close()
	r = s.get(t, s.https("other.localhost", "/"), html...)
	if r.status != 502 || r.header.Get("X-DevDomain-Page") != "nohost" || !strings.Contains(r.body, "devdomain up") {
		t.Errorf("devdomain-host 沒開時要說明：%d %v %s", r.status, r.header, r.body)
	}
}

// 打開不存在的網域時，要列出目前有哪些：自動接上的由 devdomain-host 說，自己新增的從設定來。
func TestMissingPageListsDomains(t *testing.T) {
	t.Parallel()
	_, on := hostProgram(t)
	plain, paused := manualSite("plain.localhost"), manualSite("paused.localhost")
	plain.Options.HTTPS, paused.Paused = config.HTTPSOff, true
	s := startCaddy(t, newConfig(t, manualSite("shop.localhost"), plain, paused, manualSite("*.wild.localhost")), nil, on)

	r := s.get(t, s.https("missing-x.localhost", "/"), "Accept", "text/html")
	if r.status != 404 || !strings.Contains(r.body, "<h1>沒有 missing-x.localhost 這個網域</h1>") {
		t.Errorf("得到 %d %s", r.status, r.body)
	}
	for _, link := range []string{
		`<a href="https://auto.localhost:8443/">auto.localhost:8443</a>`,
		`<a href="https://api.auto.localhost:8443/">`,
		`<a href="` + s.https("shop.localhost", "/") + `">`,
		`<a href="` + s.http("plain.localhost", "/") + `">`,
	} {
		if !strings.Contains(r.body, link) {
			t.Errorf("少了 %s：\n%s", link, r.body)
		}
	}
	if own, auto := strings.Index(r.body, ">shop.localhost"), strings.Index(r.body, ">auto.localhost"); own > auto {
		t.Error("自己新增的要排在前面，跟管理畫面一樣")
	}
	for _, no := range []string{"paused.localhost", "wild.localhost"} {
		if strings.Contains(r.body, no) {
			t.Errorf("%s 打不開，不用列", no)
		}
	}

	// 一個網域都沒有的時候，不要留下空的清單
	empty := startCaddy(t, newConfig(t), nil, on)
	if r := empty.get(t, empty.https("missing-all.localhost", "/"), "Accept", "text/html"); r.status != 404 || strings.Contains(r.body, "<ul>") || strings.Contains(r.body, "目前有") {
		t.Errorf("得到 %d %s", r.status, r.body)
	}
}

func TestAutoRulePaused(t *testing.T) {
	t.Parallel()
	_, on := hostProgram(t)
	c := newConfig(t)
	c.Paused = true
	s := startCaddy(t, c, nil, on)
	if r := s.get(t, s.https("other.localhost", "/"), "Accept", "text/html"); r.status != 503 || !strings.Contains(r.body, "暫停中") {
		t.Errorf("全部暫停時，自動的網域也要暫停：%d %s", r.status, r.body)
	}
}
