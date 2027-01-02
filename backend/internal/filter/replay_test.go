package filter_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/filter"
)

// done 等某一筆結束。
func (b *bench) done(id string) filter.Detail {
	b.t.Helper()
	for range 400 {
		if d, ok := b.f.Detail(id); ok && !d.Ended.IsZero() && (d.Origin == nil || d.Origin.Same != nil) {
			return d
		}
		time.Sleep(5 * time.Millisecond)
	}
	b.t.Fatalf("%s 沒有結束", id)
	return filter.Detail{}
}

func (b *bench) replay(id string, change *filter.Change) filter.Detail {
	b.t.Helper()
	next, err := b.f.Replay(id, change)
	if err != nil {
		b.t.Fatal(err)
	}
	return b.done(next)
}

func TestReplay(t *testing.T) {
	n := 0
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		n++
		w.Header().Set("Content-Type", "text/plain")
		if r.URL.Query().Has("fail") {
			w.WriteHeader(500)
		}
		if r.URL.Query().Has("count") {
			fmt.Fprint(w, n)
		}
		fmt.Fprintf(w, "%s %s %s cookie=%s a=%v from=%s proto=%s %s", r.Method, r.URL.RequestURI(), r.Host, r.Header.Get("Cookie"), r.Header["X-A"], r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Forwarded-Proto"), got)
	}, nil)
	b.ask("POST /cart?a=1", "apple", "Cookie", "sid=1", "X-A", "1", "X-DevDomain-Mirrored", "1")
	first := b.newest()
	const want = "POST /cart?a=1 shop.localhost cookie=sid=1 a=[1] from=10.0.0.1 proto=https apple"
	again := b.replay(first.UUID, nil)
	body := func(d filter.Detail) string { c, _ := b.f.Content(d.UUID, filter.Reply); return string(c.Data) }
	if body(first) != want || body(again) != want || !again.Replay || again.Origin.UUID != first.UUID || again.Origin.Edited || !*again.Origin.Same || again.Origin.Status != 200 || again.Of != first.Of {
		t.Errorf("照原樣送一次：%q %+v %+v", body(again), again.Summary, again.Origin)
	}

	edited := b.replay(first.UUID, &filter.Change{Method: "put", URI: "/cart?fail", Headers: []config.Header{{Name: "X-A", Value: "2"}, {Name: "X-A", Value: "3"}, {Name: "Host", Value: "evil.test"}, {Name: "Content-Length", Value: "999"}}, Body: new("pear")})
	if got := body(edited); got != "PUT /cart?fail shop.localhost cookie= a=[2 3] from=10.0.0.1 proto=https pear" || edited.Status != 500 || !edited.Origin.Edited || *edited.Origin.Same {
		t.Errorf("改過再送，網域不能變：%q %+v", got, edited.Origin)
	}
	if kept := b.replay(first.UUID, &filter.Change{Method: "POST", URI: "/cart?a=1"}); !strings.HasSuffix(body(kept), " apple") {
		t.Errorf("沒有改內容就用原本的：%q", body(kept))
	}
	b.ask("/x?count", "")
	if d := b.replay(b.newest().UUID, nil); *d.Origin.Same {
		t.Error("內容不一樣要看得出來")
	}

	for name, change := range map[string]*filter.Change{
		"別的網站": {Method: "GET", URI: "https://evil.test/"}, "沒有路徑": {Method: "GET", URI: ""}, "方法不對": {Method: "GE T", URI: "/"},
		"標頭名稱不對": {Method: "GET", URI: "/", Headers: []config.Header{{Name: "X A", Value: "1"}}}, "標頭換行": {Method: "GET", URI: "/", Headers: []config.Header{{Name: "X-A", Value: "1\r\nX-B: 2"}}},
	} {
		if _, err := b.f.Replay(first.UUID, change); err == nil {
			t.Errorf("%s要擋下來", name)
		}
	}
	if _, err := b.f.Replay("nope", nil); err == nil {
		t.Error("沒有這一筆")
	}
}

func TestReplayRefuses(t *testing.T) {
	release := make(chan struct{})
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-release
		}
		io.Copy(io.Discard, r.Body)
	}, nil)
	b.set(func(c *config.Config) { c.Settings.InspectBody = "1KB" })
	b.ask("POST /big", strings.Repeat("a", 5000))
	big := b.newest()
	if _, err := b.f.Replay(big.UUID, nil); err == nil {
		t.Error("內容沒有全部記下來，不能照原樣送")
	}
	if d := b.replay(big.UUID, &filter.Change{Method: "POST", URI: "/big", Body: new("short")}); d.Status != 200 {
		t.Errorf("換掉內容就可以：%+v", d)
	}
	b.ask("/hmr", "", "Upgrade", "websocket", "Connection", "Upgrade")
	if _, err := b.f.Replay(b.newest().UUID, nil); err == nil {
		t.Error("WebSocket 不能再送一次")
	}
	finished := make(chan struct{})
	go func() { b.try("/slow", ""); close(finished) }()
	for len(b.f.List()) == 0 || b.f.List()[0].URI != "/slow" {
		time.Sleep(time.Millisecond)
	}
	if _, err := b.f.Replay(b.f.List()[0].UUID, nil); err == nil {
		t.Error("還沒結束的不知道內容完不完整")
	}
	close(release)
	<-finished
	b.unwatch()
	if _, err := b.f.Replay(big.UUID, &filter.Change{Method: "GET", URI: "/"}); err == nil {
		t.Error("沒有在記的時候送了也看不到結果")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 重送不是從瀏覽器來的，沒有 http.Server 幫忙接住沒料到的錯誤。管理程式不能跟著停掉。
func TestReplaySurvivesPanic(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }, nil)
	b.ask("/a", "")
	first := b.newest()
	b.f.Through(roundTrip(func(*http.Request) (*http.Response, error) { panic("沒料到的錯誤") }))
	if d := b.replay(first.UUID, nil); d.Broken != filter.Broken || *d.Origin.Same {
		t.Errorf("要標成中斷，得到 %+v %+v", d.Summary, d.Origin)
	}
	b.f.Through(roundTrip(func(*http.Request) (*http.Response, error) { panic(http.ErrAbortHandler) })) // 送到一半斷掉的，本來就會這樣
	if d := b.replay(first.UUID, nil); d.Broken == "" {
		t.Errorf("要標成中斷，得到 %+v", d.Summary)
	}
}
