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
	contains(t, s.ok("bench"), "尚無測試結果")
	s.ok("add", "shop", fmt.Sprint(port))

	text := s.ok("bench", "shop", "/orders", "-c", "2", "-n", "20")
	contains(t, text, "測試 https://shop.localhost:", "/orders，2 個連線、20 次", fmt.Sprintf("目標：localhost:%d。", port), "每秒請求數", "平均", "P95", "以內", "█", "200")
	if strings.Contains(text, "與上一次") || strings.Contains(text, "錯誤") {
		t.Errorf("第一次沒有得比，也沒有錯：\n%s", text)
	}
	slow.Store(true)
	broken.Store(true)
	text = s.ok("bench", fmt.Sprintf("https://shop.localhost:%d/orders", s.app.Engine.HTTPSPort), "-c", "2", "-t", "300ms") // 貼整個網址，量的時間不一樣也可以比
	contains(t, text, "2 個連線、0.3 秒", "錯誤", "100%", "500", "與上一次", "→")
	if _, after, _ := strings.Cut(text, "與上一次"); !strings.Contains(after, "-") || !strings.Contains(after, "+") {
		t.Errorf("變慢了，每秒幾次要變少、平均要變多：\n%s", after)
	}
	contains(t, s.ok("bench", "shop", "/orders", "-c", "1", "-n", "3", "-r", "50", "-X", "post", "--data", "{}"), "POST https://shop", "1 個連線、3 次、每秒 50 次")
	contains(t, s.ok("bench"), "測試方式", "POST https://shop.localhost", "2 個連線、20 次")

	s.fails(1, "連線數必須介於 1 到 50", "bench", "shop", "-c", "60")
	s.fails(1, "不是 DevDomain 的網域，無法測試", "bench", "https://example.com/")
	s.fails(2, "-c 後面必須是數字", "bench", "shop", "-c", "很多")
	s.fails(2, "用法", "bench", "shop", "/a", "/b")
	server.Close()
	s.fails(1, "目前無法測試", "bench", "shop")
}
