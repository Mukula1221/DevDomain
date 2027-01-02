package caddyfile

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/relay"
	"devdomain/internal/testkit/freeport"
)

// among 是有好幾個目標的網域。
func among(domain string, targets []string, edit func(*config.Site)) config.Site {
	s := proxySite(domain, "")
	s.Targets = targets
	if edit != nil {
		edit(&s)
	}
	return s
}

// tally 送 n 次，數每個目標各收到幾次。
func tally(t *testing.T, s *caddyServer, url string, n int, headers ...string) string {
	t.Helper()
	seen := map[string]int{}
	for range n {
		seen[s.get(t, url, headers...).echo.Server]++
	}
	return fmt.Sprint(seen)
}

// failing 是一直回某個狀態碼的伺服器。
func failing(t *testing.T, name string, status int) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		fmt.Fprintf(w, "%s 說壞掉了", name)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestBalancing(t *testing.T) {
	var sick atomic.Bool
	a := httptest.NewServer(echo("a"))
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" && sick.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		echo("b").ServeHTTP(w, r)
	}))
	t.Cleanup(func() { a.Close(); b.Close() })
	bad, another, worse := failing(t, "bad", 503), failing(t, "another", 503), failing(t, "worse", 500)
	both := []string{addrOf(a), addrOf(b)}
	closed := fmt.Sprintf("127.0.0.1:%d", freeport.Pick(t))
	late := freeport.Pick(t)

	c := config.Default()
	c.Sites = []config.Site{
		among("weights", both, func(s *config.Site) {
			s.Options.Balance, s.Shares = "round_robin", map[string]config.Share{addrOf(a): {Weight: 3}}
		}),
		among("off", both, func(s *config.Site) { s.Shares = map[string]config.Share{addrOf(a): {Off: true}} }),
		among("failover", []string{closed, addrOf(a)}, nil),
		among("status", []string{addrOf(bad), addrOf(a)}, func(s *config.Site) { s.Options.FailStatus = "502 503" }),
		among("status-post", []string{addrOf(another), addrOf(a)}, func(s *config.Site) { s.Options.FailStatus = "502 503" }),
		among("all-bad", []string{addrOf(bad), addrOf(worse)}, func(s *config.Site) { s.Options.FailStatus = "5xx" }),
		among("health", both, func(s *config.Site) {
			s.Options.Balance, s.Options.HealthPath, s.Options.HealthEvery = "round_robin", "/healthz", "100ms"
		}),
		among("wait", []string{fmt.Sprintf("127.0.0.1:%d", late)}, func(s *config.Site) { s.Options.WaitFor = "8s" }),
		among("wait-any", []string{closed, addrOf(a)}, func(s *config.Site) { s.Options.WaitFor = "8s" }),
		among("by-header", both, func(s *config.Site) { s.Options.Balance, s.Options.BalanceKey = "header", "X-User" }),
		among("by-query", both, func(s *config.Site) { s.Options.Balance, s.Options.BalanceKey = "query", "user" }),
		among("by-cookie", both, func(s *config.Site) { s.Options.Balance, s.Options.BalanceKey = "cookie", "who" }),
	}
	s := startCaddy(t, c, nil)

	if got := tally(t, s, s.https("weights.localhost", "/"), 8); got != "map[a:6 b:2]" {
		t.Errorf("比重 3 比 1，得到 %s", got)
	}
	if got := tally(t, s, s.https("off.localhost", "/"), 4); got != "map[b:4]" {
		t.Errorf("先不用的不能收到請求，得到 %s", got)
	}
	at := time.Now()
	if got := s.do(t, http.MethodPost, s.https("failover.localhost", "/"), "order"); got.echo.Server != "a" || got.echo.Length != 5 || time.Since(at) > time.Second {
		t.Errorf("第一個連不到要馬上換下一個，POST 也要，得到 %+v，花了 %v", got, time.Since(at))
	}
	if got := s.get(t, s.https("wait-any.localhost", "/")); got.echo.Server != "a" {
		t.Errorf("設了先等，也要換到開著的那一個，得到 %+v", got)
	}

	if got := s.get(t, s.https("status.localhost", "/")); got.echo.Server != "a" {
		t.Errorf("回 503 時 GET 要換下一個，得到 %d %s", got.status, got.body)
	}
	if got := s.do(t, http.MethodPost, s.https("status-post.localhost", "/"), "order"); got.status != 503 || !strings.Contains(got.body, "another 說壞掉了") {
		t.Errorf("POST 不能重送，得到 %d %s", got.status, got.body)
	}
	if got := s.do(t, http.MethodPost, s.https("status-post.localhost", "/"), "order"); got.echo.Server != "a" {
		t.Errorf("壞掉的要先跳過，得到 %d %s", got.status, got.body)
	}
	if got := s.get(t, s.https("all-bad.localhost", "/"), "Accept", "text/html", "Accept-Language", "zh-TW"); got.status != 500 || !strings.Contains(got.body, "所有目標都無法使用") || !strings.Contains(got.body, `<a href="http://`+strings.Replace(addrOf(bad), "127.0.0.1", "localhost", 1)+`/">`) {
		t.Errorf("每個都壞的時候，要說明並列出每個目標，得到 %d %s", got.status, got.body)
	}
	if got := s.get(t, s.https("all-bad.localhost", "/")); !strings.Contains(got.body, "或傳回錯誤的狀態碼") {
		t.Errorf("給程式看的也要說明，得到 %d %s", got.status, got.body)
	}

	if got := tally(t, s, s.https("health.localhost", "/"), 4); got != "map[a:2 b:2]" {
		t.Errorf("都正常時輪流，得到 %s", got)
	}
	sick.Store(true)
	for end := time.Now().Add(5 * time.Second); tally(t, s, s.https("health.localhost", "/"), 4) != "map[a:4]"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("檢查沒過的目標要跳過")
		}
	}

	go func() {
		time.Sleep(700 * time.Millisecond)
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", late))
		if err != nil {
			t.Error(err)
			return
		}
		http.Serve(l, echo("late"))
	}()
	if got := s.get(t, s.https("wait.localhost", "/")); got.echo.Server != "late" {
		t.Errorf("要等伺服器開好，得到 %d %s", got.status, got.body)
	}

	servers := map[string]bool{}
	for _, user := range []string{"ann", "bob", "cat", "dan", "eve", "fay", "gus", "hal"} {
		byHeader, byQuery := tally(t, s, s.https("by-header.localhost", "/"), 3, "X-User", user), tally(t, s, s.https("by-query.localhost", "/?user="+user), 3)
		if !strings.Contains(byHeader, ":3") || !strings.Contains(byQuery, ":3") {
			t.Errorf("%s 要固定在同一個，得到 %s %s", user, byHeader, byQuery)
		}
		servers[byHeader] = true
	}
	if len(servers) != 2 {
		t.Errorf("八個人不能全部擠在同一個，得到 %v", servers)
	}
	first := s.get(t, s.https("by-cookie.localhost", "/"))
	cookie, _, _ := strings.Cut(first.header.Get("Set-Cookie"), ";")
	if !strings.HasPrefix(cookie, "who=") {
		t.Fatalf("要用指定的 cookie 名稱，得到 %s", first.header.Get("Set-Cookie"))
	}
	if got := tally(t, s, s.https("by-cookie.localhost", "/"), 4, "Cookie", cookie); got != fmt.Sprintf("map[%s:4]", first.echo.Server) {
		t.Errorf("帶著 cookie 要固定在 %s，得到 %s", first.echo.Server, got)
	}
}

// 這台電腦上的目標透過管理程式開的 socket。socket 不在的，等於伺服器沒開。
func TestLocalTargetsUseSockets(t *testing.T) {
	dir := t.TempDir()
	listen := func(site string, port int, start func(*httptest.Server), name string) {
		l, err := net.Listen("unix", relay.Socket(dir, site, port))
		if err != nil {
			t.Fatal(err)
		}
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if name == "sick" && r.URL.Path == "/healthz" {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			echo(name).ServeHTTP(w, r)
		}))
		s.Listener.Close()
		s.Listener = l
		s.Config.Protocols = new(http.Protocols)
		s.Config.Protocols.SetHTTP1(true)
		s.Config.Protocols.SetUnencryptedHTTP2(true)
		start(s)
		t.Cleanup(s.Close)
	}
	remote := httptest.NewServer(echo("remote"))
	t.Cleanup(remote.Close)
	plain := (*httptest.Server).Start
	for _, site := range []string{"id-shop", "id-target", "id-h2c"} {
		listen(site, 5173, plain, "a")
		listen(site, 5174, plain, "b")
	}
	for _, site := range []string{"id-health", "id-health-h2c"} {
		listen(site, 5173, plain, "a")
		listen(site, 5174, plain, "sick")
	}
	listen("id-tls", 5173, (*httptest.Server).StartTLS, "a")
	listen("id-tls", 5174, (*httptest.Server).StartTLS, "b")

	turns := func(s *config.Site) { s.Options.Balance = "round_robin" }
	health := func(s *config.Site) { turns(s); s.Options.HealthPath, s.Options.HealthEvery = "/healthz", "100ms" }
	c := config.Default()
	c.Sites = []config.Site{
		among("shop", []string{"5173", "5174", "5175"}, turns),
		among("target", []string{"5173", "5174"}, func(s *config.Site) { turns(s); s.Options.HostHeader = config.HostTarget }),
		among("tls", []string{"https://localhost:5173", "https://localhost:5174"}, turns),
		among("h2c", []string{"h2c://localhost:5173", "h2c://localhost:5174"}, turns),
		among("health", []string{"5173", "5174"}, health),
		among("health-h2c", []string{"h2c://localhost:5173", "h2c://localhost:5174"}, health),
	}
	s := startCaddy(t, c, nil, func(e *Env) { e.RelayDir = dir })
	if got := tally(t, s, s.https("shop.localhost", "/"), 6); !strings.Contains(got, "a:") || !strings.Contains(got, "b:") || strings.Contains(got, "map[:") {
		t.Errorf("沒有 socket 的要跳過，得到 %s", got)
	}
	if got := s.do(t, http.MethodPost, s.https("shop.localhost", "/"), "x"); got.status != 200 || got.echo.Host != strings.TrimPrefix(s.https("shop.localhost", ""), "https://") {
		t.Errorf("Host 要是網域，得到 %+v", got)
	}
	if got := s.get(t, s.https("target.localhost", "/")).echo; got.Host != map[string]string{"a": "localhost:5173", "b": "localhost:5174"}[got.Server] {
		t.Errorf("改成目標位址時，要是那個目標的，得到 %+v", got)
	}
	for _, domain := range []string{"tls.localhost", "h2c.localhost"} {
		if got := tally(t, s, s.https(domain, "/"), 4); got != "map[a:2 b:2]" {
			t.Errorf("%s 得到 %s", domain, got)
		}
	}
	time.Sleep(time.Second)
	for range 10 { // 定時檢查要各問各的，不能問到另一個去
		time.Sleep(150 * time.Millisecond)
		if got := tally(t, s, s.https("health.localhost", "/"), 4); got != "map[a:4]" {
			t.Fatalf("檢查沒過的要跳過，得到 %s", got)
		}
		if got := tally(t, s, s.https("health-h2c.localhost", "/"), 4); got != "map[a:2 sick:2]" {
			t.Fatalf("h2c 的檢查問不準，不能用，得到 %s", got)
		}
	}
}

// 要檢查憑證，又混著別台主機時，沒辦法各用各的憑證名稱，就照舊直接連。
func TestSocketsAreNotMixedWithCheckedCertificates(t *testing.T) {
	env := testEnv
	env.RelayDir = "/run/devdomain/to"
	render := func(targets ...string) string {
		return RenderSite(newConfig(t, among("shop", targets, nil)).Sites[0], false, env)
	}
	if got := render("https://localhost:5173", "https://api.example.com"); strings.Contains(got, "unix/") || !strings.Contains(got, "https://192.168.127.254:5173 https://api.example.com:443") {
		t.Errorf("得到\n%s", got)
	}
	got := render("localhost:5173", "http://api.example.com")
	if !strings.Contains(got, "reverse_proxy unix//run/devdomain/to/id-shop.5173.sock api.example.com:80 {") {
		t.Errorf("得到\n%s", got)
	}
	adapt(t, Render(newConfig(t, among("shop", []string{"localhost:5173", "http://api.example.com"}, nil)), env).Text)
}

func TestRuleConditions(t *testing.T) {
	servers := map[string]string{}
	to := func(name string, r config.Rule) config.Rule {
		if servers[name] == "" {
			s := httptest.NewServer(echo(name))
			t.Cleanup(s.Close)
			servers[name] = addrOf(s)
		}
		r.Action = config.NewAction()
		r.Targets = []string{servers[name]}
		return r
	}
	when := func(kind, name, op, value string) config.Condition {
		return config.Condition{Kind: kind, Name: name, Op: op, Value: value}
	}
	site := proxySite("shop", "")
	site.Action = to("rest", config.Rule{}).Action
	site.Rules = []config.Rule{
		to("api", config.Rule{Path: "/api"}),
		to("v2", config.Rule{Path: "/api", When: []config.Condition{when("header", "X-Version", "is", "2")}, Rewrite: "/v2"}),
		to("v2-beta", config.Rule{Path: "/api", When: []config.Condition{when("header", "X-Version", "is", "2"), when("cookie", "beta", "exists", "")}, StripPrefix: true}),
		to("write", config.Rule{Path: "/orders", When: []config.Condition{when("method", "", "is", "POST PUT")}}),
		to("search", config.Rule{Path: "/orders", When: []config.Condition{when("query", "q", "has", "a.b"), when("query", "page", "missing", "")}}),
		to("match", config.Rule{Path: "/orders", When: []config.Condition{when("query", "id", "match", `^\d+$`), when("query", "id", "not", "0")}}),
		to("only", config.Rule{Path: "/only", Exact: true, Rewrite: "/one $1"}),
		to("home", config.Rule{Path: "/", Exact: true}),
		to("debug", config.Rule{Path: "/", When: []config.Condition{when("header", "X-Debug", "exists", "")}, Rewrite: "/debug"}),
	}
	site.Rules[6].Rewrite = "/one"
	c := config.Default()
	c.Sites = []config.Site{site}
	s := startCaddy(t, c, nil)
	for _, x := range []struct {
		method, path string
		headers      []string
		want, sent   string
	}{
		{"GET", "/api/users?x=%20", nil, "api", "/api/users?x=%20"},
		{"GET", "/api/users?x=1", []string{"X-Version", "2"}, "v2", "/v2/users?x=1"},
		{"GET", "/api", []string{"X-Version", "2"}, "v2", "/v2"},
		{"GET", "/api/a%2Fb", []string{"X-Version", "2"}, "v2", "/v2/a%2Fb"},
		{"GET", "/api/x", []string{"X-Version", "22"}, "api", "/api/x"},
		{"GET", "/api/x", []string{"X-Version", "2", "Cookie", "a=1; beta="}, "v2-beta", "/x"},
		{"GET", "/api/x", []string{"X-Version", "2", "Cookie", "notbeta=1"}, "v2", "/v2/x"},
		{"PUT", "/orders/1", nil, "write", "/orders/1"},
		{"GET", "/orders/1", nil, "rest", "/orders/1"},
		{"GET", "/orders?q=xa.by", nil, "search", "/orders?q=xa.by"},
		{"GET", "/orders?q=xaxby", nil, "rest", "/orders?q=xaxby"},
		{"GET", "/orders?q=a.b&page=2", nil, "rest", "/orders?q=a.b&page=2"},
		{"GET", "/orders?id=12", nil, "match", "/orders?id=12"},
		{"GET", "/orders?id=0", nil, "rest", "/orders?id=0"},
		{"GET", "/orders?id=1x", nil, "rest", "/orders?id=1x"},
		{"GET", "/only?a=1", nil, "only", "/one?a=1"},
		{"GET", "/only/x", nil, "rest", "/only/x"},
		{"GET", "/", nil, "home", "/"},
		{"GET", "/about", []string{"X-Debug", "1"}, "debug", "/debug/about"},
		{"GET", "/about", nil, "rest", "/about"},
	} {
		if got := s.do(t, x.method, s.https("shop.localhost", x.path), "", x.headers...).echo; got.Server != x.want || got.Path != x.sent {
			t.Errorf("%s %s %v 要給 %s 收到 %s，得到 %s %s", x.method, x.path, x.headers, x.want, x.sent, got.Server, got.Path)
		}
	}
	if text := Render(newConfig(t, site), testEnv).Text; !strings.Contains(text, "@dd_rule1") || filepath.Base(testEnv.AdminSocket) == "" {
		t.Errorf("得到\n%s", text)
	}
}
