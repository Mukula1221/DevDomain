package filter_test

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
)

func TestLimit(t *testing.T) {
	asked := 0
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { asked++ }, func(o *config.Options) {
		o.Limit, o.LimitCount, o.LimitPer, o.LimitPaths = true, 2, "1h", []string{"/api"}
	})
	b.ask("/api/a", "")
	b.ask("POST /api/b", "")
	a := b.ask("/api/a", "", "Origin", "https://blog.localhost")
	seconds, _ := strconv.Atoi(a.header.Get("Retry-After"))
	if a.status != 429 || seconds < 3500 || seconds > 3600 || a.header.Get("X-DevDomain-Served") != "limit" || a.header.Get("Access-Control-Allow-Origin") == "" || a.header.Get("Access-Control-Expose-Headers") != "Retry-After" {
		t.Errorf("得到 %+v", a)
	}
	if d := b.newest(); d.Status != 429 || d.By != "limit" {
		t.Errorf("得到 %+v", d.Summary)
	}
	if a := b.ask("/other", ""); a.status != 200 {
		t.Errorf("沒有列到的路徑不用算：%d", a.status)
	}
	if a := b.ask("OPTIONS /api/a", "", "Origin", "https://blog.localhost", "Access-Control-Request-Method", "GET"); a.status == 429 {
		t.Error("瀏覽器的事前詢問不是使用者送的，不能算")
	}
	if a := b.ask("/api/a", "", "X-Forwarded-For", "10.0.0.2"); a.status != 200 {
		t.Errorf("別的來源各算各的：%d", a.status)
	}
	b.options(func(o *config.Options) { o.LimitBy = config.LimitAll })
	for range 2 {
		b.ask("/api/a", "", "X-Forwarded-For", "10.0.0.3")
	}
	if a := b.ask("/api/a", "", "X-Forwarded-For", "10.0.0.4"); a.status != 429 {
		t.Errorf("全部一起算：%d", a.status)
	}
	b.options(func(o *config.Options) { o.LimitBy, o.LimitHeader = config.LimitHeader, "X-User" })
	for range 2 {
		b.ask("/api/a", "", "X-User", "amy")
	}
	if amy, bob := b.ask("/api/a", "", "X-User", "amy"), b.ask("/api/a", "", "X-User", "bob"); amy.status != 429 || bob.status != 200 {
		t.Errorf("照標頭算：%d %d", amy.status, bob.status)
	}
	if asked != 10 {
		t.Errorf("超過的不能送到伺服器，問了 %d 次", asked)
	}
}

// counter 每問一次，內容就不一樣，看得出來是不是真的問了伺服器。
func counter(change func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	n := 0
	return func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("Content-Type", "text/plain")
		if change != nil {
			change(w, r)
		}
		fmt.Fprintf(w, "%d %s", n, r.URL.RequestURI())
	}
}

func TestCache(t *testing.T) {
	b := newBench(t, counter(func(w http.ResponseWriter, r *http.Request) {
		if v := r.URL.Query().Get("cc"); v != "" {
			w.Header().Set("Cache-Control", v)
		}
		if v := r.URL.Query().Get("vary"); v != "" {
			w.Header().Set("Vary", v)
		}
		if r.URL.Query().Has("cookie") {
			w.Header().Set("Set-Cookie", "a=1")
		}
		if code, _ := strconv.Atoi(r.URL.Query().Get("status")); code > 0 {
			w.WriteHeader(code)
		}
	}), func(o *config.Options) { o.Cache, o.CachePaths = true, []string{"/api", "*.js"} })

	first, second := b.ask("/api/a", ""), b.ask("/api/a", "")
	if first.body != "1 /api/a" || second.body != first.body || first.header.Get("Cache-Status") != "DevDomain; fwd=uri-miss; stored" || !strings.HasPrefix(second.header.Get("Cache-Status"), "DevDomain; hit; ttl=") {
		t.Errorf("第二次要從快取來：%+v %+v", first, second)
	}
	if second.header.Get("X-DevDomain-Served") != "cache" || second.header.Get("Age") == "" || second.header.Get("Content-Type") != "text/plain" {
		t.Errorf("得到 %v", second.header)
	}
	if d := b.newest(); d.Cache != "hit" || d.By != "cache" {
		t.Errorf("詳細要看得出來：%+v", d)
	}
	if a := b.ask("HEAD /api/a", ""); a.body != "" || a.header.Get("Content-Length") != "8" || a.header.Get("X-DevDomain-Served") != "cache" {
		t.Errorf("HEAD 用同一份：%+v", a)
	}
	again := func(what string, headers ...string) bool { // 連問兩次，第二次是不是從快取來
		b.ask(what, "", headers...)
		return b.ask(what, "", headers...).header.Get("X-DevDomain-Served") == "cache"
	}
	for what, want := range map[string]bool{
		"/other": false, "/x/app.js": true, "/api/a?b=1": true, "/api/none?status=404": false, "/api/moved?status=301": true, "/api/x?status=500": false,
		"/api/no?cc=no-store": false, "/api/private?cc=private": false, "/api/zero?cc=max-age=0": false, "/api/long?cc=public,max-age=60": true, "/api/shared?cc=max-age=0,s-maxage=60": true,
		"/api/cookie?cookie=1": false, "/api/any?vary=*": false, "POST /api/post": false,
	} {
		if got := again(what); got != want {
			t.Errorf("%s 第二次從快取來是 %v，要的是 %v", what, got, want)
		}
	}
	for _, login := range [][]string{{"Cookie", "sid=1"}, {"Authorization", "Bearer 1"}} {
		if again("/api/login", login...) {
			t.Errorf("有 %s 的不能存", login[0])
		}
	}
	if again("/api/part", "Range", "bytes=0-1") {
		t.Error("只要一段的不能存")
	}

	// 照 Vary 分開存
	b.ask("/api/lang?vary=Accept-Language", "", "Accept-Language", "zh")
	if a := b.ask("/api/lang?vary=Accept-Language", "", "Accept-Language", "en"); a.header.Get("X-DevDomain-Served") == "cache" {
		t.Error("另一種語言要另外問")
	}
	for _, lang := range []string{"zh", "en"} {
		if a := b.ask("/api/lang?vary=Accept-Language", "", "Accept-Language", lang); a.header.Get("X-DevDomain-Served") != "cache" {
			t.Errorf("%s 的已經存過了", lang)
		}
	}

	// Ctrl+F5 重新問，並換成新的
	fresh := b.ask("/api/a", "", "Cache-Control", "no-cache")
	if fresh.body == first.body || fresh.header.Get("Cache-Status") != "DevDomain; fwd=request; stored" || b.ask("/api/a", "").body != fresh.body {
		t.Errorf("得到 %+v", fresh)
	}

	// 改了資料，相關的都要重新問
	for what, gone := range map[string]bool{"POST /api/a": true, "PUT /api/a/1": true, "DELETE /api": true, "POST /api/ab": false, "POST /api/a?status=500": false, "PATCH /api/b": false} {
		b.ask("/api/a", "")
		b.ask(what, "")
		if got := b.ask("/api/a", "").header.Get("X-DevDomain-Served") != "cache"; got != gone {
			t.Errorf("%s 之後 /api/a 丟掉了是 %v，要的是 %v", what, got, gone)
		}
	}

	b.options(func(o *config.Options) { o.CacheObey, o.CacheLogin = false, true })
	for what, want := range map[string]bool{"/api/no?cc=no-store": true, "/api/cookie?cookie=1": true} {
		if got := again(what); got != want {
			t.Errorf("都要存的時候，%s 得到 %v", what, got)
		}
	}
	b.ask("/api/mine", "", "Cookie", "sid=amy")
	if a := b.ask("/api/mine", "", "Cookie", "sid=bob"); a.header.Get("X-DevDomain-Served") == "cache" {
		t.Error("換一個人登入，不能看到前一個人的")
	}
	if a := b.ask("/api/mine", "", "Cookie", "sid=amy"); a.header.Get("X-DevDomain-Served") != "cache" {
		t.Error("同一個人要用存過的")
	}

	if n, used := b.f.CacheUsage("shop"); n == 0 || used == 0 {
		t.Errorf("得到 %d 個 %d bytes", n, used)
	}
	b.f.ClearCache("shop")
	if n, used := b.f.CacheUsage("shop"); n != 0 || used != 0 {
		t.Errorf("清空之後還有 %d 個 %d bytes", n, used)
	}
	b.ask("/api/a", "")
	b.options(func(o *config.Options) { o.CacheFor = "1h" })
	if a := b.ask("/api/a", ""); a.header.Get("X-DevDomain-Served") == "cache" {
		t.Error("改了網域的設定，存過的都不能再用")
	}
}

// 瀏覽器已經有的就回 304，不用再送一次。
func TestCacheNotModified(t *testing.T) {
	asked := []string{}
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Header.Get("If-None-Match")+r.Header.Get("If-Modified-Since"))
		w.Header().Set("Etag", `"v1"`)
		w.Header().Set("Last-Modified", "Sat, 27 Dec 2025 08:00:00 GMT")
		http.NewResponseController(w).Flush() // 標頭先到，內容晚一點才到。內容還沒存好之前不能先回 304
		time.Sleep(50 * time.Millisecond)
		io.WriteString(w, "content")
	}, func(o *config.Options) { o.Cache = true })
	for i, headers := range [][]string{{"If-None-Match", `W/"v0", W/"v1"`}, {"If-None-Match", `"v1"`}, {"If-Modified-Since", "Sat, 27 Dec 2025 09:00:00 GMT"}} {
		if a := b.ask("/a", "", headers...); a.status != 304 || a.body != "" || a.header.Get("Etag") != `"v1"` {
			t.Errorf("第 %d 次得到 %+v", i, a)
		}

	}
	if a := b.ask("/a", "", "If-None-Match", `"v2"`); a.status != 200 || a.body != "content" {
		t.Errorf("得到 %+v", a)
	}
	if len(asked) != 1 || asked[0] != "" {
		t.Errorf("第一次要拿到完整的才存得起來，伺服器收到 %q", asked)
	}
}

func TestCacheLimits(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		if r.URL.Path == "/half" {
			w.Header().Set("Content-Length", "100")
			n = 50
		}
		if r.URL.Path == "/events" {
			w.Header().Set("Content-Type", "text/event-stream")
		}
		io.WriteString(w, strings.Repeat("a", n))
	}, func(o *config.Options) { o.Cache, o.CacheFor = true, "300ms" })
	b.set(func(c *config.Config) { c.Settings.CacheSize = "1MB" })
	cached := func(path string) bool { return b.ask(path, "").header.Get("X-DevDomain-Served") == "cache" }
	if b.ask("/big?n=150000", ""); cached("/big?n=150000") {
		t.Error("超過上限的十分之一不能存，不然其他的都會被擠掉")
	}
	for i := range 30 {
		b.ask(fmt.Sprintf("/a?n=90000&i=%d", i), "")
	}
	if n, used := b.f.CacheUsage("shop"); used > 1_000_000 || n < 5 {
		t.Errorf("得到 %d 個 %d bytes", n, used)
	}
	if !cached("/a?n=90000&i=29") || cached("/a?n=90000&i=0") {
		t.Error("放不下時先丟最久沒用到的")
	}
	before, _ := b.f.CacheUsage("shop")
	if _, err := b.try("/half", ""); err == nil {
		t.Error("伺服器少送了，瀏覽器要知道")
	}
	if after, _ := b.f.CacheUsage("shop"); after != before {
		t.Error("沒收完的不能存")
	}
	if b.ask("/events?n=10", ""); cached("/events?n=10") {
		t.Error("持續推送的不能存")
	}
	b.ask("/short?n=10", "")
	time.Sleep(350 * time.Millisecond)
	if cached("/short?n=10") {
		t.Error("時間到就要重新問")
	}
}
