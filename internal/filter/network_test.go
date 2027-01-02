package filter_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/filter"
)

func TestSlowNetwork(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		if n == 0 {
			w.Write([]byte(strings.Repeat("a", 30_000)))
		}
	}, func(o *config.Options) {
		o.Network, o.NetworkDelay, o.NetworkJitter, o.NetworkDownload, o.NetworkUpload, o.NetworkPaths = true, "200ms", "50ms", "100KB", "200KB", []string{"/api"}
	})
	// 只檢查最少要多久。跑測試的電腦忙的時候，多久都有可能
	least := func(what string, took, least time.Duration) {
		t.Helper()
		if took < least {
			t.Errorf("%s只花了 %s，至少要 %s", what, took, least)
		}
	}
	a := b.ask("/api/x", "")
	least("延遲加下載 30 KB", a.took, 450*time.Millisecond)
	if len(a.body) != 30_000 {
		t.Errorf("內容不能少：%d", len(a.body))
	}
	if d := b.newest(); d.Network == nil || d.Network.Delay < 150 || d.Network.Delay > 250 || d.Network.Failed || d.Millis < 450 {
		t.Errorf("詳細要寫延遲了多久：%+v %v", d.Network, d.Millis)
	}
	least("延遲加上傳 40 KB", b.ask("POST /api/x", strings.Repeat("b", 40_000)).took, 350*time.Millisecond)
	if b.ask("/other", ""); b.last("/other").Network != nil {
		t.Error("沒有列到的路徑不用模擬")
	}

	// 整個網域一起算，兩個同時下載就各分一半
	done := make(chan time.Duration)
	for range 2 {
		go func() {
			a, _ := b.try("/api/x", "")
			done <- a.took
		}()
	}
	if first, second := <-done, <-done; max(first, second) < 700*time.Millisecond {
		t.Errorf("兩個一起下載要更久，花了 %s 和 %s", first, second)
	}
	b.options(func(o *config.Options) { o.Network = false })
	if b.ask("/api/x?off", ""); b.last("/api/x?off").Network != nil {
		t.Error("關掉之後馬上恢復")
	}
}

func TestFailingNetwork(t *testing.T) {
	asked := 0
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { asked++ }, func(o *config.Options) {
		o.Network, o.NetworkFail, o.NetworkFailStatus = true, 100, 503
	})
	if a := b.ask("/", "", "Origin", "https://blog.localhost"); a.status != 503 || a.header.Get("X-DevDomain-Served") != "network" || a.header.Get("Access-Control-Allow-Origin") != "https://blog.localhost" {
		t.Errorf("得到 %+v", a)
	}
	if d := b.newest(); d.Status != 503 || !d.Network.Failed {
		t.Errorf("得到 %+v", d)
	}
	// 直接斷線由外層的 Caddy 斷，這裡只留話給它
	b.options(func(o *config.Options) { o.NetworkFailStatus = 0 })
	if a := b.ask("/", ""); a.header.Get("X-DevDomain-Drop") == "" {
		t.Errorf("得到 %+v", a)
	}
	if d := b.newest(); d.Status != 0 || d.Broken != filter.Dropped || !d.Network.Failed {
		t.Errorf("得到 %+v", d)
	}
	if a := b.ask("/", "", "X-DevDomain-Check", "1"); a.status != 200 || asked != 1 {
		t.Errorf("提示頁在問伺服器開了沒，不能讓它失敗：%+v %d", a, asked)
	}

	b.options(func(o *config.Options) { o.NetworkFail, o.NetworkFailStatus = 30, 500 })
	failed := 0
	for range 300 {
		if b.ask("/", "").status == 500 {
			failed++
		}
	}
	if failed < 50 || failed > 135 {
		t.Errorf("300 個裡面失敗 %d 個，要大約 90 個", failed)
	}
}

// 真的 Caddy：直接斷線時瀏覽器看到的是連線中斷，不是 502。
func TestDroppedConnection(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	w.add("shop", func(s *config.Site) { s.Options.Network, s.Options.NetworkFail = true, 100 })
	for name, c := range map[string]*http.Client{"HTTP/1.1": w.h1, "HTTP/2": w.h2} {
		if res, err := c.Get(w.url("shop", "/")); err == nil {
			res.Body.Close()
			t.Errorf("%s 得到 %d，要的是連線中斷", name, res.StatusCode)
		}
	}
}
