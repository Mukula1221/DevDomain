package filter_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/relay"
	"devdomain/internal/testkit"
	"devdomain/internal/testkit/freeport"
)

// named 是會說自己是誰、收到什麼路徑的伺服器。status 是一律回這個狀態碼，0 是 200。
func named(t *testing.T, name string, status int) (target string) {
	t.Helper()
	s := httptest.NewServer(saying(name, status))
	t.Cleanup(s.Close)
	return "localhost:" + strconv.Itoa(testkit.PortOf(t, s.URL))
}

func saying(name string, status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if status != 0 {
			w.WriteHeader(status)
		}
		fmt.Fprintf(w, "%s %s %s", name, r.RequestURI, b)
	})
}

// twice 新增兩個一樣的網域，後面那個經過中間層。
func (w *world) twice(kind string, change func(*config.Site)) (one, two config.Site) {
	w.t.Helper()
	one, two = w.add(kind+"-one", change), w.add(kind+"-two", change)
	w.watch(two)
	return one, two
}

// lines 是某個網域的連線記錄，舊的在前面。
func (w *world) lines(domain string, n int) (out []accesslog.Request) {
	w.t.Helper()
	for range 200 {
		all, err := accesslog.Requests(w.e.AccessLog(), w.e.Here(), "", accesslog.Filter{}, 0)
		if err != nil {
			w.t.Fatal(err)
		}
		if out = slices.DeleteFunc(all.Entries, func(r accesslog.Request) bool { return r.Host != domain+".localhost" }); len(out) >= n {
			return out
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.t.Fatalf("%s 要有 %d 筆連線記錄，得到 %+v", domain, n, out)
	return nil
}

// sameLog 連線記錄寫的要一樣，有沒有經過中間層都看得到接到哪裡。
func (w *world) sameLog(kind string, n int, want ...string) {
	w.t.Helper()
	for _, which := range []string{"one", "two"} {
		var got []string
		for _, r := range w.lines(kind+"-"+which, n) {
			got = append(got, strings.TrimSpace(fmt.Sprintf("%d %s %s %s", r.Status, r.Target, r.Branch, r.Page)))
		}
		if !slices.Equal(got, want) {
			w.t.Errorf("%s-%s 的連線記錄是\n%q\n要的是\n%q", kind, which, got, want)
		}
	}
}

// 規則的條件、比重、換下一個、等伺服器重開，經過中間層也要有效。
func TestBalancingThroughTheFilter(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	a, b, c, bad := named(t, "a", 0), named(t, "b", 0), named(t, "c", 0), named(t, "bad", 503)
	closed, late := "localhost:"+strconv.Itoa(freeport.Pick(t)), freeport.Pick(t)
	rule := func(target string, r config.Rule) config.Rule {
		r.Action = config.NewAction()
		r.Targets = []string{target}
		return r
	}
	w.twice("rules", func(s *config.Site) {
		s.Targets = []string{a}
		s.Rules = []config.Rule{
			rule(b, config.Rule{Path: "/api", When: []config.Condition{{Kind: config.KindHeader, Name: "X-Version", Op: config.OpIs, Value: "2"}}, Rewrite: "/v2"}),
			rule(c, config.Rule{Path: "/", When: []config.Condition{{Kind: config.KindCookie, Name: "beta", Op: config.OpExists}}}),
			rule(b, config.Rule{Path: "/only", Exact: true}),
		}
	})
	w.twice("weights", func(s *config.Site) {
		s.Targets, s.Options.Balance, s.Shares = []string{a, b}, "round_robin", map[string]config.Share{a: {Weight: 3}}
	})
	w.twice("failover", func(s *config.Site) { s.Targets = []string{closed, a} })
	w.twice("status", func(s *config.Site) {
		s.Targets, s.Options.FailStatus, s.Options.RetryAfter = []string{bad, a}, "502 503", "100ms"
	})
	w.twice("down", func(s *config.Site) { s.Targets = []string{closed} })
	w.twice("wait", func(s *config.Site) {
		s.Targets, s.Options.WaitFor = []string{"localhost:" + strconv.Itoa(late)}, "10s"
	})

	both := func(kind, method, path, body, want string, headers ...string) {
		t.Helper()
		for _, which := range []string{"one", "two"} {
			res, got := w.send(w.h2, method, kind+"-"+which, path, strings.NewReader(body), headers...)
			if text := fmt.Sprintf("%d %s", res.StatusCode, got); text != want {
				t.Errorf("%s-%s %s %s %v 得到 %q，要的是 %q", kind, which, method, path, headers, text, want)
			}
		}
	}
	both("rules", "GET", "/api/x?q=1", "", "200 a /api/x?q=1 ")
	both("rules", "GET", "/api/x?q=1", "", "200 b /v2/x?q=1 ", "X-Version", "2")
	both("rules", "GET", "/about", "", "200 c /about ", "Cookie", "sid=1; beta=on")
	both("rules", "GET", "/only", "", "200 b /only ")
	both("rules", "GET", "/only/x", "", "200 a /only/x ")
	w.sameLog("rules", 5, "200 "+a, "200 "+b, "200 "+c, "200 "+b, "200 "+a)

	for _, which := range []string{"one", "two"} {
		seen := map[string]int{}
		for range 8 {
			_, got := w.send(w.h2, "GET", "weights-"+which, "/", nil)
			seen[string(got[:1])]++
		}
		if fmt.Sprint(seen) != "map[a:6 b:2]" {
			t.Errorf("weights-%s 比重 3 比 1，得到 %v", which, seen)
		}
	}

	began := time.Now()
	both("failover", "POST", "/order", "apple", "200 a /order apple")
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("要馬上換下一個，花了 %v", took)
	}
	w.sameLog("failover", 1, "200 "+a)
	both("status", "GET", "/", "", "200 a / ")
	for _, which := range []string{"one", "two"} { // 兩個網域用同一個目標，壞掉的次數 Caddy 是一起記的
		time.Sleep(300 * time.Millisecond)
		if res, got := w.send(w.h2, "POST", "status-"+which, "/order", strings.NewReader("pear")); res.StatusCode != 503 || string(got) != "bad /order pear" {
			t.Errorf("status-%s 的 POST 不能重送，得到 %d %s", which, res.StatusCode, got)
		}
	}
	w.sameLog("status", 2, "200 "+a, "503 "+bad)
	both("down", "GET", "/", "", "502 DevDomain: "+closed+" 沒有回應")
	w.sameLog("down", 1, "502 "+closed+"  unreachable") // 沒有回應的是哪一個也要說

	go func() {
		time.Sleep(500 * time.Millisecond)
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", late))
		if err != nil {
			t.Error(err)
			return
		}
		http.Serve(l, saying("late", 0))
	}()
	both("wait", "POST", "/", "plum", "200 late / plum")
}

// 這台電腦上的好幾個目標各有一個 socket，要說得出是哪個 port。WebSocket 也是。
func TestSocketsThroughTheFilter(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	w.e.HostToken, w.e.HostPort = "secret", freeport.Pick(t)
	if err := os.MkdirAll(w.e.RelayDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	one, two := w.twice("pair", func(s *config.Site) { s.Targets, s.Options.Balance = []string{"5173", "5174"}, "round_robin" })
	for _, s := range []config.Site{one, two} {
		for _, port := range []int{5173, 5174} {
			l, err := net.Listen("unix", relay.Socket(w.e.RelayDir(), s.ID, port))
			if err != nil {
				t.Fatal(err)
			}
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Upgrade") == "" {
					fmt.Fprint(w, port)
					return
				}
				c, rw, err := w.(http.Hijacker).Hijack()
				if err != nil {
					return
				}
				defer c.Close()
				fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nX-Port: %d\r\n\r\nbye", port)
				rw.Flush()
			})}
			go srv.Serve(l)
			t.Cleanup(func() { srv.Close() })
		}
	}
	for _, which := range []string{"one", "two"} {
		var want []string
		for range 4 {
			_, got := w.send(w.h2, "GET", "pair-"+which, "/", nil)
			want = append(want, "localhost:"+string(got))
		}
		res, _ := w.send(w.h1, "GET", "pair-"+which, "/hmr", nil, "Connection", "Upgrade", "Upgrade", "websocket")
		want = append(want, "localhost:"+res.Header.Get("X-Port"))
		var got []string
		for _, r := range w.lines("pair-"+which, 5) {
			got = append(got, r.Target)
		}
		if !slices.Equal(got, want) || res.StatusCode != 101 || !slices.Contains(want, "localhost:5173") || !slices.Contains(want, "localhost:5174") {
			t.Errorf("pair-%s 的連線記錄是 %v，真正接到 %v，WebSocket 得到 %d", which, got, want, res.StatusCode)
		}
	}
	if d := w.last("/hmr"); d.Status != 101 || !strings.HasPrefix(d.Target, "localhost:517") {
		t.Errorf("記下的是 %+v", d.Summary)
	}
}

// 經過 devdomain-host 的：分支、說明頁和「先等」都要跟沒有中間層時一樣。
func TestHostProgramThroughTheFilter(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served := control.Served{Target: "localhost:53211", Branch: "fix/購物車"}
		if r.URL.Path == "/stopped" {
			w.Header().Set("X-DevDomain-Page", "stopped")
			w.Header().Set(control.ServedHeader, control.Served{}.String())
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set(control.ServedHeader, served.String())
		fmt.Fprintf(w, "to=%s token=%s wait=%s", r.Header.Get(control.ToHeader), r.Header.Get(control.TokenHeader), r.Header.Get(control.WaitHeader))
	}))
	defer host.Close()
	w := open(t, http.HandlerFunc(echo))
	w.e.HostToken, w.e.HostPort = "secret", testkit.PortOf(t, host.URL)
	w.twice("project", func(s *config.Site) {
		s.Type, s.Project, s.Server, s.Options.WaitFor = config.TypeProject, "p1", "web", "8s"
	})
	w.twice("port", func(s *config.Site) { s.Options.WaitFor = "8s" })
	for _, which := range []string{"one", "two"} {
		for _, kind := range []string{"project", "port"} {
			res, body := w.send(w.h2, "GET", kind+"-"+which, "/", nil)
			if got := string(body); !strings.HasPrefix(got, "to="+kind) || !strings.HasSuffix(got, "wait=8s") || res.Header.Get(control.ServedHeader) != "localhost:53211; branch=fix%2F%E8%B3%BC%E7%89%A9%E8%BB%8A" {
				t.Errorf("%s-%s 得到 %q %v", kind, which, got, res.Header)
			}
			for _, accept := range []string{"text/html", "*/*"} {
				if res, _ := w.send(w.h2, "GET", kind+"-"+which, "/stopped", nil, "Accept", accept); res.StatusCode != 502 || res.Header.Get(control.ServedHeader) != "devdomain" {
					t.Errorf("%s-%s 的說明頁得到 %d %v", kind, which, res.StatusCode, res.Header)
				}
			}
		}
	}
	for _, kind := range []string{"project", "port"} {
		w.sameLog(kind, 3, "200 localhost:53211 fix/購物車", "502   stopped", "502   stopped")
	}
	host.Close()
	time.Sleep(1100 * time.Millisecond) // 壞掉的記一秒
	for _, which := range []string{"one", "two"} {
		if res, _ := w.send(w.h2, "GET", "port-"+which, "/direct", nil); res.StatusCode != 200 {
			t.Errorf("devdomain-host 沒開時要直接接，得到 %d", res.StatusCode)
		}
		if got := w.lines("port-"+which, 4)[3]; got.Target != w.target || got.Branch != "" {
			t.Errorf("port-%s 得到 %+v", which, got)
		}
	}
}
