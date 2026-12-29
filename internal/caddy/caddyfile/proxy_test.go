package caddyfile

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
)

// throughSite 的目標在這台電腦上，會先請 devdomain-host 連。
func throughSite(domain string, change ...func(*config.Site)) config.Site {
	s := proxySite(domain, "5173")
	for _, f := range change {
		f(&s)
	}
	return s
}

func projectSite(domain string, change ...func(*config.Site)) config.Site {
	s := proxySite(domain, "5173")
	s.Type, s.Project, s.Server = config.TypeProject, "ab12cd34", "src/my web"
	for _, f := range change {
		f(&s)
	}
	return s
}

func TestThroughHostProgram(t *testing.T) {
	t.Parallel()
	srv, on := hostProgram(t)
	direct := httptest.NewServer(echo("direct"))
	defer direct.Close()
	port := strings.TrimPrefix(direct.URL, "http://127.0.0.1:")
	s := startCaddy(t, newConfig(t,
		throughSite("shop", func(s *config.Site) { s.Targets = []string{port} }),
		throughSite("target", func(s *config.Site) { s.Targets, s.Options.HostHeader = []string{port}, config.HostTarget }),
		throughSite("closed-server"),
		throughSite("two", func(s *config.Site) { s.Targets = []string{port, "5999"} }),
		projectSite("mine", func(s *config.Site) {
			s.Rules = []config.Rule{
				{Path: "/plain", Action: throughSite("x", func(s *config.Site) { s.Targets = []string{port} }).Action},
				{Path: "/api", Action: projectSite("x", func(s *config.Site) { s.Server = "api" }).Action},
			}
		}),
		projectSite("mine-target", func(s *config.Site) { s.Options.HostHeader = config.HostTarget }),
		projectSite("stopped-project"),
	), nil, on)
	at := func(domain string) string {
		return strings.TrimSuffix(strings.TrimPrefix(s.https(domain, "/"), "https://"), "/")
	}

	for domain, want := range map[string]struct{ to, host string }{
		"shop.localhost":        {"port/" + port, at("shop.localhost")},
		"target.localhost":      {"port/" + port, "localhost:" + port},
		"mine.localhost":        {"project/ab12cd34/src%2Fmy%20web", at("mine.localhost")},
		"mine-target.localhost": {"project/ab12cd34/src%2Fmy%20web", "localhost"},
	} {
		r := s.get(t, s.https(domain, "/a?b=1"))
		if r.echo.Server != "host" || r.echo.Path != "/a?b=1" || r.echo.Host != want.host || r.echo.Header.Get("X-DevDomain-To") != want.to || r.echo.Header.Get("X-DevDomain-Token") != "secret-token" {
			t.Errorf("%s 要交給 devdomain-host，得到 %+v", domain, r.echo)
		}
	}
	for path, want := range map[string]string{"/plain": "port/" + port, "/api": "rule/ab12cd34/api"} {
		if r := s.get(t, s.https("mine.localhost", path)); r.echo.Header.Get("X-DevDomain-To") != want {
			t.Errorf("路徑規則 %s 照自己的目標：%+v", path, r.echo)
		}
	}
	if r := s.get(t, s.https("two.localhost", "/")); r.echo.Server != "direct" || r.echo.Header.Get("X-DevDomain-Token") != "" {
		t.Errorf("好幾個目標時照舊直接連：%+v", r.echo)
	}
	// 使用者自己加的標頭蓋不掉
	if r := s.get(t, s.https("other.localhost", "/"), "X-DevDomain-To", "port/22"); r.echo.Header.Get("X-DevDomain-Token") != "" {
		t.Errorf("自動的網域不能帶 token，不然瀏覽器送來的標頭會被當真：%+v", r.echo)
	}

	r := s.get(t, s.https("closed-server.localhost", "/"), "Accept", "text/html")
	if r.status != 502 || r.header.Get("X-DevDomain-Page") != "unreachable" || !strings.Contains(r.body, "<h1>localhost:5173 沒有回應</h1>") || strings.Contains(r.body, "--host") {
		t.Errorf("devdomain-host 說沒有內容時要換成提示頁：%d %s", r.status, r.body)
	}
	if r := s.get(t, s.https("closed-server.localhost", "/")); r.status != 502 || r.body != "DevDomain: localhost:5173 沒有回應" {
		t.Errorf("程式得到 %d %q", r.status, r.body)
	}
	if r := s.get(t, s.https("stopped-project.localhost", "/"), "Accept", "text/html"); r.status != 502 || !strings.Contains(r.body, "<h1>stopped-project.localhost 沒有在跑</h1>") {
		t.Errorf("專案沒有在跑：%d %s", r.status, r.body)
	}

	srv.Close()
	if r := s.get(t, s.https("shop.localhost", "/a?b=1")); r.echo.Server != "direct" || r.echo.Path != "/a?b=1" || r.echo.Header.Get("X-DevDomain-Token") != "" {
		t.Errorf("devdomain-host 沒開時要直接連，而且不能把 token 交給開發 server：%+v", r)
	}
	if r := s.get(t, s.https("mine.localhost", "/"), "Accept", "text/html"); r.status != 502 || !strings.Contains(r.body, `<code>.\devdomain up</code>`) {
		t.Errorf("接到專案的，要說明怎麼讓 devdomain-host 開起來：%d %s", r.status, r.body)
	}
}

// devdomain-host 和開發 server 都沒開時，兩邊都會連失敗。之後 server 一開好就要連得到，不能還記著它壞掉。
func TestRecoverWithoutHostProgram(t *testing.T) {
	t.Parallel()
	srv, on := hostProgram(t)
	srv.Close()
	late := httptest.NewUnstartedServer(echo("late"))
	defer late.Close()
	_, port, _ := net.SplitHostPort(late.Listener.Addr().String())
	late.Listener.Close()
	s := startCaddy(t, newConfig(t, throughSite("shop", func(s *config.Site) { s.Targets = []string{port} })), nil, on)
	began := time.Now()
	for range 3 {
		r := s.get(t, s.https("shop.localhost", "/"), "Accept", "text/html")
		if r.status == http.StatusOK { // 同時在跑的別的測試剛好用到同一個
			t.Skipf("port 被別的程式拿走了：%s", r.body)
		}
		if !strings.Contains(r.body, "沒有回應") {
			t.Fatalf("還沒開的時候得到 %d %s", r.status, r.body)
		}
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("沒開的時候要馬上說，花了 %s", took)
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Skipf("port 被別的程式拿走了：%v", err)
	}
	late.Listener = l
	late.Start()
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if s.get(t, s.https("shop.localhost", "/")).echo.Server == "late" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("server 開好 3 秒了還連不到")
		}
	}
}

// 用 docker compose 直接啟動時沒有 devdomain-host。
func TestProjectWithoutHostProgram(t *testing.T) {
	t.Parallel()
	s := startCaddy(t, newConfig(t, projectSite("mine")), nil)
	if r := s.get(t, s.https("mine.localhost", "/"), "Accept", "text/html"); r.status != 502 || !strings.Contains(r.body, `<code>.\devdomain up</code>`) {
		t.Errorf("得到 %d %s", r.status, r.body)
	}
}

// 會等長連線、分段送的內容，經過 devdomain-host 也一樣。
func TestStreamThroughHostProgram(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-release
	}))
	defer slow.Close()
	defer close(release)
	s := startCaddy(t, newConfig(t, throughSite("shop")), nil, func(e *Env) { e.HostPort = portOf(t, slow.URL) })
	res, err := s.client.Get(s.https("shop.localhost", "/"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b := make([]byte, 64)
	if n, _ := res.Body.Read(b); !strings.HasPrefix(string(b[:n]), "data: first") {
		t.Errorf("先送的那一段要馬上看得到，得到 %q", b[:n])
	}
}
