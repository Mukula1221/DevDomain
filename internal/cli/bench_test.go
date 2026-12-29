package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/testkit"
)

func TestBench(t *testing.T) {
	s := open(t, nil)
	var slow, broken atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if time.Sleep(5 * time.Millisecond); slow.Load() {
			time.Sleep(40 * time.Millisecond)
		}
		if broken.Load() {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	port := testkit.PortOf(t, server.URL)
	contains(t, s.ok("bench"), "還沒量過")
	s.ok("add", "shop", fmt.Sprint(port))

	text := s.ok("bench", "shop", "/orders", "-c", "2", "-n", "20")
	contains(t, text, "量 https://shop.localhost:", "/orders，2 個人、20 次", fmt.Sprintf("接到 localhost:%d。", port), "每秒幾次", "平均", "慢的時候", "以內", "█", "200")
	if strings.Contains(text, "跟上一次") || strings.Contains(text, "出錯") {
		t.Errorf("第一次沒有得比，也沒有錯：\n%s", text)
	}
	slow.Store(true)
	broken.Store(true)
	text = s.ok("bench", fmt.Sprintf("https://shop.localhost:%d/orders", s.app.Engine.HTTPSPort), "-c", "2", "-t", "300ms") // 貼整個網址，量的時間不一樣也可以比
	contains(t, text, "2 個人、0.3 秒", "出錯", "100%", "500", "跟上一次", "→")
	if _, after, _ := strings.Cut(text, "跟上一次"); !strings.Contains(after, "-") || !strings.Contains(after, "+") {
		t.Errorf("變慢了，每秒幾次要變少、平均要變多：\n%s", after)
	}
	contains(t, s.ok("bench", "shop", "/orders", "-c", "1", "-n", "3", "-r", "50", "-X", "post", "--data", "{}"), "POST https://shop", "1 個人、3 次、每秒 50 次")
	contains(t, s.ok("bench"), "怎麼量", "POST https://shop.localhost", "2 個人、20 次")

	s.fails(1, "人數要在 1 到 50 之間", "bench", "shop", "-c", "60")
	s.fails(1, "只能量自己的", "bench", "https://example.com/")
	s.fails(2, "-c 後面要寫數字", "bench", "shop", "-c", "很多")
	s.fails(2, "用法", "bench", "shop", "/a", "/b")
	server.Close()
	s.fails(1, "現在量不了：目標沒有回應", "bench", "shop")
}
