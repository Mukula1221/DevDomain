package bench

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func way(s *httptest.Server, path string) Way {
	return Way{Address: s.Listener.Addr().String(), URL: "http://shop.localhost" + path, Timeout: 5 * time.Second, Header: http.Header{"X-Mark": {"yes"}}}
}

// fine 是每一個都算正常。
func fine(Answer) (lost, away bool) { return false, false }

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func about(t *testing.T, what string, got, want, off float64) {
	t.Helper()
	if math.Abs(got-want) > want*off {
		t.Errorf("%s 是 %.2f，要在 %.2f 上下 %.0f%% 以內", what, got, want, off*100)
	}
}

// 伺服器固定花 20 毫秒。電腦忙的時候會更久，所以比的是量出來的數字之間對不對得上。
func TestNumbersAddUp(t *testing.T) {
	var together, most atomic.Int64
	var hosts atomic.Value
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		now := together.Add(1)
		defer together.Add(-1)
		for old := most.Load(); now > old && !most.CompareAndSwap(old, now); old = most.Load() {
		}
		hosts.Store(r.Method + " " + r.Host + r.URL.String() + " " + r.Header.Get("X-Mark") + " " + r.Proto)
		time.Sleep(20 * time.Millisecond)
		fmt.Fprint(w, "0123456789")
	})
	live := &Live{}
	r := way(s, "/a?b=1").Run(t.Context(), Plan{Method: "GET", Clients: 4, Seconds: 1}, live, fine)
	if got := hosts.Load(); got != "GET shop.localhost/a?b=1 yes HTTP/1.1" {
		t.Errorf("伺服器收到 %v", got)
	}
	if most.Load() != 4 || r.Ended != "" || r.Failed() != 0 || r.Codes[200] != r.Sent || r.Bytes != 10*r.Sent {
		t.Errorf("同時 %d 個，結果 %+v", most.Load(), r)
	}
	if r.Fastest < 20 || r.Slowest < r.Average || r.Average < r.Fastest || *r.P50 < r.Fastest || *r.P50 > *r.P95 || *r.P95 > *r.P99 || *r.P99 > r.Slowest {
		t.Errorf("快慢的順序不對：%+v", r)
	}
	about(t, "每秒請求數", r.PerSecond, float64(r.Sent)/r.Took, 0.01)
	about(t, "平均", r.Average, 4*r.Took*1000/float64(r.Sent), 0.2) // 四個人一直在等，等的時間加起來就是全部的時間
	if r.Took < 0.9 || r.Took > 1.6 {
		t.Errorf("量了 %.2f 秒", r.Took)
	}
	total := int64(0)
	for _, b := range r.Buckets {
		total += b.Count
	}
	if total != r.Sent || r.Buckets[0].Over < 15 {
		t.Errorf("分布是 %+v", r.Buckets)
	}
	if p := live.Progress(); p.Sent != r.Sent || p.Failed != 0 || p.Seconds < 0.9 {
		t.Errorf("進度是 %+v", p)
	}
}

// 伺服器中間卡住 400 毫秒。收到才送下一次的量法看不太出來，固定速度送的要看得出來。
func TestStallsAreSeen(t *testing.T) {
	var from atomic.Int64
	s := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		if at := time.Since(time.Unix(0, from.Load())); at > 200*time.Millisecond && at < 600*time.Millisecond {
			time.Sleep(600*time.Millisecond - at)
		}
	})
	run := func(rate int) Result {
		from.Store(time.Now().UnixNano())
		return way(s, "/").Run(t.Context(), Plan{Method: "GET", Clients: 2, Seconds: 1, Rate: rate}, &Live{}, fine)
	}
	if r := run(0); *r.P95 > 100 {
		t.Errorf("收到才送的，慢的只有兩次：%+v", r)
	}
	r := run(100)
	if *r.P95 < 200 || r.Slowest < 300 {
		t.Errorf("固定速度送的，卡住的時候應該送的也要算：%+v", r)
	}
	if r.Sent > 100 || r.Sent+r.Late != 100 {
		t.Errorf("一秒 100 次，送了 %d 次，來不及的 %d 次", r.Sent, r.Late)
	}
}

func TestTooSlowForTheRate(t *testing.T) {
	s := serve(t, func(http.ResponseWriter, *http.Request) { time.Sleep(100 * time.Millisecond) })
	r := way(s, "/").Run(t.Context(), Plan{Method: "GET", Clients: 1, Seconds: 0.5, Rate: 100}, &Live{}, fine)
	if r.Sent > 6 || r.Sent+r.Late != 50 {
		t.Errorf("送了 %d 次，來不及的 %d 次", r.Sent, r.Late)
	}
}

func TestNoTimeLimit(t *testing.T) {
	s := serve(t, func(http.ResponseWriter, *http.Request) {})
	if r := way(s, "/").Run(t.Context(), Plan{Method: "GET", Clients: 2, Count: 300}, &Live{}, fine); r.Sent != 300 || r.Ended != "" {
		t.Errorf("只寫幾次的，送完就停：送了 %d 次 %q", r.Sent, r.Ended)
	}
	if r := way(s, "/").Run(t.Context(), Plan{Method: "GET", Clients: 1, Count: 5, Rate: 50}, &Live{}, fine); r.Sent != 5 || r.Late != 0 {
		t.Errorf("送了 %d 次，%d 次沒送出", r.Sent, r.Late)
	}
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	if r := way(s, "/").Run(ctx, Plan{Method: "GET", Clients: 2}, &Live{}, fine); r.Ended != "" || r.Took < 0.2 || r.Sent < 10 {
		t.Errorf("要一直送到有人停止：%+v", r)
	}
}

func TestStopsEarly(t *testing.T) {
	var got atomic.Int64
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch n := got.Add(1); {
		case r.URL.Path == "/slow":
			time.Sleep(100 * time.Millisecond)
		case r.URL.Path == "/mixed" && n%2 == 0:
			w.WriteHeader(http.StatusInternalServerError)
		case r.URL.Path == "/cut":
			panic(http.ErrAbortHandler)
		}
	})
	run := func(ctx context.Context, path string, p Plan, judge func(Answer) (bool, bool)) Result {
		got.Store(0)
		w := way(s, path)
		w.Timeout = 50 * time.Millisecond
		if path != "/slow" {
			w.Timeout = 5 * time.Second
		}
		p.Method, p.Clients = "GET", 2
		r := w.Run(ctx, p, &Live{}, judge)
		if r.Sent > got.Load() {
			t.Errorf("%s 說送了 %d 次，伺服器只收到 %d 次", path, r.Sent, got.Load())
		}
		return r
	}
	if r := run(t.Context(), "/mixed", Plan{Seconds: 10, Count: 7}, fine); r.Sent != 7 || r.Codes[200] != 4 || r.Codes[500] != 3 || r.Failed() != 3 || r.Ended != "" || r.Took > 5 {
		t.Errorf("送完 7 次就停：%+v", r)
	}
	if r := run(t.Context(), "/slow", Plan{Seconds: 0.2}, fine); r.Errors[timedOut] != r.Sent || r.Sent == 0 || r.P50 != nil || r.Average != 0 {
		t.Errorf("等太久：%+v", r)
	}
	if r := run(t.Context(), "/cut", Plan{Seconds: 10}, fine); r.Ended != Silent || r.Errors[cut] != r.Sent || r.Sent < patience || r.Sent > patience+2 {
		t.Errorf("一直斷線要停：%+v", r)
	}
	if r := run(t.Context(), "/ok", Plan{Seconds: 10}, func(Answer) (bool, bool) { return true, false }); r.Ended != Silent || r.Sent > patience+2 {
		t.Errorf("一直是提示頁要停：%+v", r)
	}
	if r := run(t.Context(), "/ok", Plan{Seconds: 10}, func(Answer) (bool, bool) { return false, true }); r.Ended != Away || r.Sent > 2 {
		t.Errorf("會送到別人的網站要馬上停：%+v", r)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if r := run(ctx, "/ok", Plan{Seconds: 10, Rate: 50}, fine); r.Ended != Stopped || r.Sent == 0 || r.Failed() != 0 || r.Late != 0 || r.Took > 2 {
		t.Errorf("使用者停的：%+v", r)
	}
}

func TestBody(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if n := r.ContentLength; r.Method != "POST" || n != 5 {
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	w := way(s, "/")
	w.Body = "hello"
	if a := w.Try(t.Context(), "POST"); a.Status != 200 {
		t.Errorf("得到 %+v", a)
	}
	if r := w.Run(t.Context(), Plan{Method: "POST", Clients: 1, Seconds: 5, Count: 3}, &Live{}, fine); r.Codes[200] != 3 {
		t.Errorf("每次都要送內容：%+v", r)
	}
	s.Close()
	if a := w.Try(t.Context(), "POST"); a.Status != 0 || a.Why == nil {
		t.Errorf("連不到得到 %+v", a)
	}
}

func TestBook(t *testing.T) {
	b := Book{filepath.Join(t.TempDir(), "bench.json")}
	names := func() string {
		list, err := b.List()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range list {
			out = append(out, fmt.Sprintf("%s%d", r.Host, r.Sent))
		}
		return strings.Join(out, " ")
	}
	if got := names(); got != "" {
		t.Errorf("還沒量過得到 %q", got)
	}
	var second Result
	for i, host := range []string{"a", "a", "b", "a", "a"} {
		r, err := b.Add(Result{Plan: Plan{Host: host}, Sent: int64(i), At: time.Unix(int64(i), 0)}, 2)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			second = r
		}
	}
	if got := names(); got != "a4 a3 b2" {
		t.Errorf("每個網域留兩次，得到 %q", got)
	}
	for range 5 {
		if _, err := b.Add(Result{Plan: Plan{Host: "c"}}, 0); err != nil {
			t.Fatal(err)
		}
	}
	if got := names(); got != "c0 c0 c0 c0 c0 a4 a3 b2" {
		t.Errorf("不刪除時得到 %q", got)
	}
	if _, err := b.Add(Result{Plan: Plan{Host: "c"}}, 1); err != nil || names() != "c0 a4 a3 b2" {
		t.Errorf("改回數字之後得到 %q，%v", names(), err)
	}
	if found, err := b.Remove(second.ID); !found || err != nil {
		t.Errorf("刪掉得到 %v %v", found, err)
	}
	if found, err := b.Remove("gone"); found || err != nil {
		t.Errorf("沒有的得到 %v %v", found, err)
	}
	if got := names(); got != "c0 a4 a3" {
		t.Errorf("刪掉之後是 %q", got)
	}
}
