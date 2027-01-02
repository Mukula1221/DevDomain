package caddyfile

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/testkit/freeport"
)

// gatekeeper 假裝是登入服務：有帶對的 cookie 才放行。
type gatekeeper struct {
	mu    sync.Mutex
	asked []*http.Request
	broke bool
}

func (g *gatekeeper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, r)
	switch {
	case g.broke:
		w.WriteHeader(http.StatusInternalServerError)
	case strings.Contains(r.Header.Get("Cookie"), "sid=amy"):
		w.Header().Set("Remote-User", "amy")
		w.Header().Set("X-Mail", "amy@shop.test")
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/plain":
		w.WriteHeader(http.StatusUnauthorized)
	default:
		http.Redirect(w, r, "https://auth.shop.test/?rd=x", http.StatusFound)
	}
}

func (g *gatekeeper) last() *http.Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.asked) == 0 {
		return nil
	}
	r := g.asked[len(g.asked)-1]
	g.asked = nil
	return r
}

func TestSignInService(t *testing.T) {
	target, keeper := httptest.NewServer(echo("app")), &gatekeeper{}
	service := httptest.NewServer(keeper)
	t.Cleanup(func() { target.Close(); service.Close() })
	guarded := func(domain, path string, edit func(*config.Site)) config.Site {
		s := proxySite(domain, addrOf(target))
		s.Options.AuthURL, s.Options.AuthHeaders = service.URL+path, []string{"Remote-User", "X-Mail>Remote-Email", "Remote-Groups"}
		if edit != nil {
			edit(&s)
		}
		return s
	}
	c := config.Default()
	c.Sites = []config.Site{
		guarded("app", "/verify?a=1", nil),
		guarded("oauth", "/plain", func(s *config.Site) {
			s.Options.AuthSkip, s.Options.AuthSignIn = []string{"/oauth2/*", "*.css"}, "/oauth2/sign_in?rd={url}"
			s.Options.CORS = true
		}),
		guarded("outside", "/plain", func(s *config.Site) { s.Options.AuthSignIn = "https://auth.shop.test/login?back={url}" }),
		guarded("custom", "/verify", func(s *config.Site) { s.Options.Custom = "respond /early \"custom\"" }),
		guarded("fixed", "/verify", func(s *config.Site) { s.Type, s.Body, s.Targets = config.TypeRespond, "secret", nil }),
		guarded("down", "/verify", func(s *config.Site) {
			s.Options.AuthURL = fmt.Sprintf("http://localhost:%d/verify", freeport.Pick(t))
		}),
		guarded("both", "/verify", func(s *config.Site) { s.Options.HTTPS = config.HTTPSBoth }),
	}
	config.Normalize(&c)
	if ps := config.Validate(c, config.Ports{}); len(ps) > 0 {
		t.Fatal(ps)
	}
	s := startCaddy(t, c, nil)
	amy := []string{"Cookie", "sid=amy", "Remote-User", "admin", "Remote-Email", "admin@shop.test", "Remote-Groups", "admins", "Remote_Groups", "admins"}

	// 沒登入的一律到不了目標，不管網址怎麼寫
	for _, path := range []string{"/", "/admin?x=1", "/early", "/.devdomain/connect.js"} {
		for _, domain := range []string{"app.localhost", "custom.localhost", "fixed.localhost"} {
			if r := s.get(t, s.https(domain, path)); r.status != http.StatusFound || r.header.Get("Location") != "https://auth.shop.test/?rd=x" || r.echo.Server != "" || strings.Contains(r.body, "secret") {
				t.Errorf("%s%s 得到 %d %s %s", domain, path, r.status, r.header.Get("Location"), r.body)
			}
		}
	}
	keeper.last()
	if r := s.do(t, "POST", s.http("both.localhost", "/x"), "hi"); r.status != http.StatusFound {
		t.Errorf("http 也要問，得到 %d", r.status)
	}

	r := s.do(t, "POST", s.https("app.localhost", "/cart?id=3&b=%2F"), "hello", amy...)
	asked := keeper.last()
	if r.status != 200 || r.echo.Method != "POST" || r.echo.Path != "/cart?id=3&b=%2F" || r.echo.Length != 5 {
		t.Errorf("登入之後要照原樣送到目標，得到 %d %+v", r.status, r.echo)
	}
	if h := r.echo.Header; h.Get("Remote-User") != "amy" || h.Get("Remote-Email") != "amy@shop.test" || h.Get("Remote-Groups") != "" || h.Get("Remote_Groups") != "" {
		t.Errorf("瀏覽器自己帶的要拿掉，只留登入服務說的：%v", h)
	}
	if h := asked.Header; asked.Method != "GET" || asked.URL.String() != "/verify?a=1" || h.Get("X-Forwarded-Method") != "POST" || h.Get("X-Forwarded-Uri") != "/cart?id=3&b=%2F" || !strings.HasPrefix(h.Get("X-Forwarded-Host"), "app.localhost") || h.Get("X-Forwarded-Proto") != "https" {
		t.Errorf("問登入服務的是 %s %s %v", asked.Method, asked.URL, h)
	}
	if r := s.get(t, s.https("custom.localhost", "/early"), amy...); r.body != "custom" {
		t.Errorf("登入之後自訂指令照舊，得到 %q", r.body)
	}

	// 登入服務有問題的時候不能放行
	if r := s.get(t, s.https("down.localhost", "/"), append(amy, "Accept", "text/html")...); r.status != http.StatusBadGateway || r.echo.Server != "" || !strings.Contains(r.body, "<h1>登入服務沒有回應</h1>") || r.header.Get("X-DevDomain-Page") != "signin" {
		t.Errorf("連不到登入服務時得到 %d %.300s", r.status, r.body)
	}
	keeper.broke = true
	if r := s.get(t, s.https("app.localhost", "/"), amy...); r.status != http.StatusInternalServerError || r.echo.Server != "" {
		t.Errorf("登入服務出錯時得到 %d %s", r.status, r.body)
	}
	keeper.broke = false

	// oauth2-proxy：登入頁就在同一個網域，不能問。沒登入時轉過去，記得原本要看哪裡
	r = s.get(t, s.https("oauth.localhost", "/a%20b?x=1&y=2"))
	at, err := url.Parse(r.header.Get("Location"))
	if err != nil || r.status != http.StatusFound || at.Path != "/oauth2/sign_in" || at.Query().Get("rd") != s.https("oauth.localhost", "/a%20b?x=1&y=2") {
		t.Errorf("得到 %d %s", r.status, r.header.Get("Location"))
	}
	if r := s.get(t, s.https("outside.localhost", "/x")); r.status != http.StatusFound || !strings.HasPrefix(r.header.Get("Location"), "https://auth.shop.test/login?back=https%3A%2F%2Foutside.localhost") {
		t.Errorf("得到 %d %s", r.status, r.header.Get("Location"))
	}
	keeper.last()
	for _, path := range []string{"/oauth2/start", "/a/site.css"} {
		r := s.get(t, s.https("oauth.localhost", path), amy...)
		if r.status != 200 || keeper.last() != nil || r.echo.Header.Get("Remote-User") != "" || r.echo.Header.Get("Remote_Groups") != "" {
			t.Errorf("%s 不用問，但是假的身分也要拿掉：%d %v", path, r.status, r.echo.Header)
		}
	}
	for _, path := range []string{"/oauth2", "/oauth2/../admin", "/oauth2/%2e%2e/admin", "/oauth2/..%2fadmin", "/x/oauth2/", "/admin?/oauth2/", "/admin?a.css"} {
		conn, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", s.env.HTTPSPort), &tls.Config{RootCAs: s.roots, ServerName: "oauth.localhost"})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: oauth.localhost\r\nConnection: close\r\n\r\n", path)
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusFound {
			t.Errorf("%s 繞過了，得到 %d", path, res.StatusCode)
		}
		conn.Close()
	}
	// 事前詢問由 Caddy 直接回答，不會到目標
	r = s.do(t, "OPTIONS", s.https("oauth.localhost", "/data"), "", "Origin", "https://shop.localhost", "Access-Control-Request-Method", "PUT")
	if r.status != http.StatusNoContent || r.echo.Server != "" {
		t.Errorf("得到 %d %s", r.status, r.body)
	}
	if r := s.do(t, "OPTIONS", s.https("app.localhost", "/data"), "", "Origin", "https://shop.localhost", "Access-Control-Request-Method", "PUT"); r.echo.Server != "" {
		t.Error("沒有打開 CORS 的，不能趁這個送到目標")
	}
}

// 換成 WebSocket 的連線也要先問。
func TestSignInServiceForWebSocket(t *testing.T) {
	keeper := &gatekeeper{}
	service, target := httptest.NewServer(keeper), httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\nhello %s", r.Header.Get("Remote-User"))
		rw.Flush()
	}))
	t.Cleanup(func() { target.Close(); service.Close() })
	c := newConfig(t, proxySite("live", addrOf(target)))
	c.Sites[0].Options.AuthURL, c.Sites[0].Options.AuthHeaders = service.URL+"/verify", []string{"Remote-User"}
	s := startCaddy(t, c, nil)
	open := func(cookie string) (int, string) {
		conn, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", s.env.HTTPSPort), &tls.Config{RootCAs: s.roots, ServerName: "live.localhost"})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "GET /hmr HTTP/1.1\r\nHost: live.localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nCookie: %s\r\n\r\n", cookie)
		r := bufio.NewReader(conn)
		res, err := http.ReadResponse(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 9)
		n, _ := r.Read(b)
		return res.StatusCode, string(b[:n])
	}
	if status, _ := open("sid=bob"); status != http.StatusFound {
		t.Errorf("得到 %d", status)
	}
	if status, text := open("sid=amy"); status != http.StatusSwitchingProtocols || text != "hello amy" {
		t.Errorf("得到 %d %q", status, text)
	}
}

// 登入服務在使用者的電腦上時，也是請 devdomain-host 連。連不到不能放行，也不能把 token 交給登入服務。
func TestSignInServiceThroughHostProgram(t *testing.T) {
	srv, on := hostProgram(t)
	keeper := &gatekeeper{}
	service := httptest.NewServer(keeper)
	defer service.Close()
	c := newConfig(t, throughSite("shop"), throughSite("closed"))
	c.Sites[0].Options.AuthURL = service.URL + "/verify"
	c.Sites[1].Options.AuthURL = "http://localhost:5173/verify" // 假的 devdomain-host 說這個 port 沒有回應
	s := startCaddy(t, c, nil, on)
	if r := s.get(t, s.https("closed.localhost", "/"), "Accept", "text/html"); r.status != http.StatusBadGateway || !strings.Contains(r.body, "<h1>登入服務沒有回應</h1>") {
		t.Errorf("得到 %d %.200s", r.status, r.body)
	}
	srv.Close()
	if r := s.get(t, s.https("shop.localhost", "/")); r.status != http.StatusFound {
		t.Errorf("devdomain-host 沒開時直接問，得到 %d %s", r.status, r.body)
	}
	if h := keeper.last().Header; h.Get("X-DevDomain-Token") != "" {
		t.Errorf("內部的 token 不能交出去：%v", h)
	}
}

// 假回應、快取這些由中間層做，也要先問過登入服務。內層只有中間層連得到，不用再問一次。
func TestSignInServiceComesBeforeFilter(t *testing.T) {
	c := newConfig(t, proxySite("shop", "5173"))
	c.Sites[0].Options.AuthURL, c.Sites[0].Options.Cache = "http://localhost:9091/verify", true
	text := Render(c, filterEnv()).Text
	block := siteBlocks(t, text, "shop.localhost")
	ask, middle := strings.Index(block, "forward_auth "), strings.Index(block, "import dd_filter ")
	if ask < 0 || middle < ask || strings.Count(block, "forward_auth ") != 1 {
		t.Errorf("要先問登入服務，再交給中間層：\n%s", block)
	}
	adapt(t, text)
}
