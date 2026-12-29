package filter_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/filter"
	"devdomain/internal/testkit"
	"devdomain/internal/testkit/freeport"
)

// copies 收下複製的請求，記住收到什麼。
type copies struct {
	mu  sync.Mutex
	got []string
	do  func(w http.ResponseWriter, r *http.Request)
}

func (c *copies) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.got = append(c.got, fmt.Sprintf("%s %s %s %s %s", r.Method, r.URL.RequestURI(), r.Host, r.Header.Get("Cookie"), b))
	do := c.do
	c.mu.Unlock()
	if do != nil {
		do(w, r)
	}
}

func (c *copies) list() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.got...)
}

// mirrored 等複製的那一份有結果。
func (b *bench) mirrored() filter.MirrorUse {
	b.t.Helper()
	for range 400 {
		if m := b.newest().Mirror; m != nil && m.Done {
			return *m
		}
		time.Sleep(5 * time.Millisecond)
	}
	b.t.Fatalf("沒有結果：%+v", b.newest().Mirror)
	return filter.MirrorUse{}
}

func TestMirror(t *testing.T) {
	other := &copies{do: func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		io.WriteString(w, "ignored")
	}}
	srv := httptest.NewServer(other)
	defer srv.Close()
	target := fmt.Sprintf("localhost:%d", testkit.PortOf(t, srv.URL))
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "main %s", got)
	}, func(o *config.Options) {
		o.Mirror, o.MirrorTarget, o.MirrorPaths = true, target, []string{"/api"}
		o.Mocks = []config.Mock{{Path: "/api/mock", Body: "mock"}}
	})
	if a := b.ask("POST /api/cart?a=1", "apple", "Cookie", "sid=1"); a.status != 200 || a.body != "main apple" {
		t.Errorf("使用者看到的不能變：%+v", a)
	}
	if m := b.mirrored(); m.Status != http.StatusTeapot || m.Size != 7 || m.Millis <= 0 || m.Target != target || m.Error != "" {
		t.Errorf("得到 %+v", m)
	}
	if got := other.list(); len(got) != 1 || got[0] != "POST /api/cart?a=1 shop.localhost sid=1 apple" {
		t.Errorf("要跟原本的一樣：%q", got)
	}
	b.ask("POST /api/mock", "pear")
	b.mirrored()
	if got := other.list(); len(got) != 2 || !strings.HasSuffix(got[1], " pear") {
		t.Errorf("用假回應答的也要複製：%q", got)
	}
	b.ask("/other", "")
	b.ask("/api/x", "", "X-DevDomain-Mirrored", "1")
	b.ask("/api/x", "", "X-DevDomain-Check", "1")
	time.Sleep(50 * time.Millisecond)
	if got := other.list(); len(got) != 2 {
		t.Errorf("沒列到的路徑、繞回來的、提示頁的檢查都不用複製：%q", got)
	}
}

// 另一邊很慢、沒開、內容太大，都不能影響使用者。
func TestMirrorNeverGetsInTheWay(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer slow.Close()
	defer close(release)
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { io.Copy(io.Discard, r.Body) }, func(o *config.Options) {
		o.Mirror, o.MirrorTarget, o.MirrorTimeout = true, fmt.Sprintf("localhost:%d", testkit.PortOf(t, slow.URL)), "300ms"
	})
	b.set(func(c *config.Config) { c.Settings.HoldSize = "128KB" })
	b.ask("POST /", "x")
	if d := b.newest(); d.Mirror == nil || d.Mirror.Done {
		t.Errorf("使用者已經收到了，另一邊還在等：%+v", d.Mirror)
	}
	if m := b.mirrored(); m.Error != filter.MirrorTimeout {
		t.Errorf("得到 %+v", m)
	}
	b.ask("POST /", strings.Repeat("a", 200_000))
	if m := b.mirrored(); m.Error != filter.MirrorTooBig || m.Status != 0 {
		t.Errorf("得到 %+v", m)
	}
	for range 3 { // 每個至少算 64 KB，第三個放不下
		b.ask("/", "")
	}
	if m := b.mirrored(); m.Error != filter.MirrorBusy {
		t.Errorf("得到 %+v", m)
	}
	time.Sleep(400 * time.Millisecond) // 前面的都放掉了
	b.options(func(o *config.Options) { o.MirrorTarget = fmt.Sprintf("localhost:%d", freeport.Pick(t)) })
	b.ask("/", "")
	if m := b.mirrored(); m.Error != filter.MirrorNoAnswer {
		t.Errorf("得到 %+v", m)
	}
}

// 目標在這台電腦上時先請 devdomain-host 連，跟 Caddy 一樣。沒開時才直接連。
func TestMirrorThroughHostProgram(t *testing.T) {
	var saw http.Header
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saw = r.Header.Clone()
		if r.URL.Path == "/closed" {
			w.Header().Set("X-DevDomain-Page", "unreachable")
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	direct := &copies{}
	srv := httptest.NewServer(direct)
	defer srv.Close()
	port := testkit.PortOf(t, srv.URL)
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {}, func(o *config.Options) { o.Mirror, o.MirrorTarget = true, fmt.Sprint(port) })
	b.e.HostToken, b.e.HostPort = "secret", testkit.PortOf(t, host.URL)
	b.ask("/a", "", "X-DevDomain-To", "port/22")
	if m := b.mirrored(); m.Status != 200 || saw.Get("X-DevDomain-To") != fmt.Sprintf("port/%d", port) || saw.Get("X-DevDomain-Token") != "secret" {
		t.Errorf("得到 %+v %v", m, saw)
	}
	if d := b.newest(); strings.Contains(fmt.Sprint(d.RequestHeaders), "secret") {
		t.Errorf("token 不能出現在記下的內容：%v", d.RequestHeaders)
	}
	b.ask("/closed", "")
	if m := b.mirrored(); m.Error != filter.MirrorNoAnswer {
		t.Errorf("devdomain-host 說那個 port 沒有開：%+v", m)
	}
	host.Close()
	b.ask("/b", "")
	if m := b.mirrored(); m.Status != 200 || len(direct.list()) != 1 {
		t.Errorf("devdomain-host 沒開時直接連：%+v %q", m, direct.list())
	}
}
