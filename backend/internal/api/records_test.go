package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/testkit"
)

// shopOn 新增一個用 http 打開的 shop.localhost，接到 target。
func (c *client) shopOn(target string) config.Site {
	c.t.Helper()
	s := config.NewSite()
	s.Domains, s.Targets, s.Options.HTTPS = []string{"shop"}, []string{strings.TrimPrefix(target, "http://")}, config.HTTPSOff
	c.want(c.send("POST", "/api/sites", map[string]any{"site": s}), 200, &s)
	return s
}

// visit 真的從 Caddy 打開網域。
func (c *client) visit(host, uri string, headers ...string) {
	c.t.Helper()
	c.through("GET", host, uri, "", headers...)
}

// through 從 Caddy 送一個請求，回傳收到的內容。
func (c *client) through(method, host, uri, body string, headers ...string) string {
	c.t.Helper()
	testkit.Settled(c.t, c.s.Engine.HTTPPort)
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", c.s.Engine.HTTPPort, uri), strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Host = host
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return string(got)
}

// until 等到 ok。Caddy 送完回應才寫記錄。
func (c *client) until(what string, ok func() bool) {
	c.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	c.t.Fatalf("等不到%s", what)
}

// server 是開發 server，/bad 會出錯。
func server(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/bad") {
			w.WriteHeader(http.StatusInternalServerError)
		}
		io.WriteString(w, "hi")
	}))
	t.Cleanup(s.Close)
	return s
}

func TestLogsHaveDetails(t *testing.T) {
	c := open(t, nil)
	target := server(t)
	c.shopOn(target.URL)
	c.visit("shop.localhost", "/hello", "User-Agent", "browser/1", "Referer", "http://shop.localhost/")
	var got struct{ Entries []accesslog.Request }
	c.until("連線記錄", func() bool {
		c.want(c.send("GET", "/api/logs", nil), 200, &got)
		return len(got.Entries) == 1
	})
	r := got.Entries[0]
	if want := strings.Replace(target.URL, "http://127.0.0.1", "localhost", 1); r.Target != want || r.Wait <= 0 || r.Agent != "browser/1" || r.Referer != "http://shop.localhost/" || r.Proto != "HTTP/1.1" || r.TLS != "" || r.IP != "127.0.0.1" {
		t.Errorf("要寫成使用者填的 %s，得到 %+v", want, r)
	}
}

type statsBody struct {
	Total struct{ Count, Failed int64 }
	Cells []struct{ Count int64 }
	Hosts []struct {
		Host  string
		Count int64
	}
	Most    []struct{ Host, Path string }
	Failed  []struct{ Path string }
	Targets []struct {
		Host, Target  string
		Count, Failed int64
		P50           *float64
	}
}

func TestStats(t *testing.T) {
	c := open(t, nil)
	target := server(t).URL
	c.shopOn(target)
	c.visit("shop.localhost", "/orders/1")
	c.visit("shop.localhost", "/orders/2?page=1")
	c.visit("shop.localhost", "/bad")
	stats := func(query string) (got statsBody) {
		c.want(c.send("GET", "/api/stats?"+query, nil), 200, &got)
		return got
	}
	c.until("統計", func() bool { return stats("range=1h").Total.Count == 3 })
	got := stats("range=1h&host=shop.localhost&host=blog.localhost")
	if got.Total.Count != 3 || got.Total.Failed != 1 || len(got.Cells) != 60 || got.Hosts[0].Host != "shop.localhost" || got.Most[0].Path != "/orders/{id}" || got.Failed[0].Path != "/bad" {
		t.Errorf("得到 %+v", got)
	}
	if len(got.Targets) != 1 || got.Targets[0].Host != "shop.localhost" || got.Targets[0].Target != strings.Replace(target, "http://127.0.0.1", "localhost", 1) || got.Targets[0].Count != 3 || got.Targets[0].Failed != 1 || got.Targets[0].P50 == nil {
		t.Errorf("每個目標的是 %+v", got.Targets)
	}
	if n := stats("range=30d").Total.Count; n != 3 {
		t.Errorf("30 天是 %d 次", n)
	}
	if n := stats("range=1h&host=*.shop.localhost").Total.Count; n != 0 {
		t.Errorf("只看子網域是 %d 次", n)
	}
	c.want(c.send("GET", "/api/stats?range=5y", nil), 400, nil)

	c.want(c.send("DELETE", "/api/logs", nil), 200, nil)
	if n := stats("range=1h").Total.Count; n != 3 {
		t.Errorf("清掉連線記錄，統計要留著，剩 %d 次", n)
	}
	c.want(c.send("DELETE", "/api/stats", nil), 200, nil)
	if n := stats("range=1h").Total.Count; n != 0 {
		t.Errorf("清掉統計之後還有 %d 次", n)
	}
}

func TestMetrics(t *testing.T) {
	c := open(t, nil)
	c.shopOn(server(t).URL)
	c.visit("shop.localhost", "/")
	want := `devdomain_requests_total{host="shop.localhost",code="200"} 1`
	c.until("Prometheus 的數字", func() bool {
		return strings.Contains(c.send("GET", "/metrics", nil).Body.String(), want+"\n")
	})
	w := c.send("GET", "/metrics", nil)
	if got := w.Header().Get("Content-Type"); got != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("類型是 %q", got)
	}
	for _, line := range []string{"devdomain_caddy_up 1\n", `devdomain_build_info{version="0.0.0",caddy_version="v2`} {
		if !strings.Contains(w.Body.String(), line) {
			t.Errorf("少了 %s：%s", line, w.Body)
		}
	}
	if w := c.send("GET", "/metrics", nil, "Host", "evil.test"); w.Code != http.StatusForbidden {
		t.Errorf("別的網域不能讀：%d", w.Code)
	}
}

// 清除只清一種，畫面上看到的是哪一種就清哪一種。
func TestClearOneKind(t *testing.T) {
	c := open(t, nil)
	c.shopOn(server(t).URL)
	c.visit("shop.localhost", "/")
	count := func(path string) int {
		var got struct{ Entries []any }
		c.want(c.send("GET", path, nil), 200, &got)
		return len(got.Entries)
	}
	c.until("兩種都有記錄", func() bool { return count("/api/logs") > 0 && count("/api/messages") > 0 })
	c.want(c.send("DELETE", "/api/logs", nil), 200, nil)
	if logs, messages := count("/api/logs"), count("/api/messages"); logs != 0 || messages == 0 {
		t.Errorf("清連線之後，連線 %d 筆，訊息 %d 筆", logs, messages)
	}
	c.visit("shop.localhost", "/")
	c.until("新的連線", func() bool { return count("/api/logs") == 1 })
	c.want(c.send("DELETE", "/api/messages", nil), 200, nil)
	if logs, messages := count("/api/logs"), count("/api/messages"); logs != 1 || messages != 0 {
		t.Errorf("清訊息之後，連線 %d 筆，訊息 %d 筆", logs, messages)
	}
}

// 畫面上有幾筆，匯出就要有幾筆，清除也只清那幾筆。
func TestScreenExportAndClearAgree(t *testing.T) {
	c := open(t, nil)
	c.shopOn(server(t).URL)
	for range 3 {
		c.visit("shop.localhost", "/a")
	}
	c.visit("shop.localhost", "/bad")
	c.visit("shop.localhost", "/bad?again")
	type page struct {
		Entries []struct{ URI string }
		Matched int
		Next    string
	}
	read := func(query string) (got page) {
		c.want(c.send("GET", "/api/logs?"+query, nil), 200, &got)
		return got
	}
	c.until("五筆連線", func() bool { return read("").Matched == 5 })
	if few := read("limit=2"); len(few.Entries) != 2 || few.Matched != 5 || few.Entries[1].URI != "/bad?again" {
		t.Errorf("只列兩筆，但是要知道有五筆：%+v", few)
	}
	exported := func(query string) (rows, count int) {
		var got struct{ Count int }
		c.want(c.send("GET", "/api/logs/export?count=1&"+query, nil), 200, &got)
		w := c.send("GET", "/api/logs/export?"+query, nil)
		c.want(w, 200, nil)
		return strings.Count(w.Body.String(), "\r\n") - 1, got.Count
	}
	for _, query := range []string{"", "status=problems", "status=2xx", "method=get", "method=POST", "search=again", "since=1h&status=problems", "until=1h", "host=blog.localhost"} {
		shown := read(query).Matched
		if rows, count := exported(query); rows != shown || count != shown {
			t.Errorf("%q 畫面有 %d 筆，匯出 %d 筆，說會有 %d 筆", query, shown, rows, count)
		}
	}
	next := read("status=problems").Next
	c.visit("shop.localhost", "/a")
	c.visit("shop.localhost", "/bad?third")
	c.until("新的一筆", func() bool { return read("").Matched == 7 })
	if more := read("status=problems&after=" + next); more.Matched != 1 || more.Entries[0].URI != "/bad?third" {
		t.Errorf("接著讀也要照條件：%+v", more)
	}

	c.want(c.send("DELETE", "/api/logs?status=abc", nil), 400, nil)
	c.want(c.send("DELETE", "/api/logs?host=shop.localhost&status=problems", nil), 200, nil)
	if left := read(""); left.Matched != 4 || read("status=problems").Matched != 0 {
		t.Errorf("清掉有問題的，剩下 %+v", left)
	}
	var stats struct{ Total struct{ Count, Failed int } }
	c.want(c.send("GET", "/api/stats?range=1h", nil), 200, &stats)
	if stats.Total.Count != 7 || stats.Total.Failed != 3 {
		t.Errorf("清除記錄不影響統計：%+v", stats)
	}
	c.visit("shop.localhost", "/after")
	c.until("清掉之後的新連線", func() bool { return read("").Matched == 5 })
}

// 事件和 Caddy 訊息也是同一套條件。
func TestEventsAndMessagesFilter(t *testing.T) {
	c := open(t, nil)
	c.shopOn(server(t).URL)
	matched := func(path string) int {
		var got struct{ Matched int }
		c.want(c.send("GET", path, nil), 200, &got)
		return got.Matched
	}
	count := func(path string) int {
		var got struct{ Count int }
		c.want(c.send("GET", path, nil), 200, &got)
		return got.Count
	}
	for _, query := range []string{"", "search=SHOP", "status=problems", "site=nope", "until=1h"} {
		if shown, all := matched("/api/events?"+query), count("/api/events/export?count=1&"+query); shown != all || (query == "search=SHOP") != (shown == 1) && query != "" {
			t.Errorf("事件 %q 畫面 %d 筆，匯出 %d 筆", query, shown, all)
		}
	}
	for _, query := range []string{"", "status=problems", "search=nothing-like-this"} {
		if shown, all := matched("/api/messages?"+query), count("/api/messages/export?count=1&"+query); shown != all {
			t.Errorf("訊息 %q 畫面 %d 筆，匯出 %d 筆", query, shown, all)
		}
	}
	for _, path := range []string{"/api/logs/export", "/api/events/export", "/api/messages/export", "/api/stats/export?range=1h"} {
		w := c.send("GET", path+map[bool]string{true: "&", false: "?"}[strings.Contains(path, "?")]+"format=xlsx", nil)
		if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "PK") || !strings.HasSuffix(w.Header().Get("Content-Disposition"), `.xlsx"`) {
			t.Errorf("%s 的 Excel 檔得到 %d %v", path, w.Code, w.Header())
		}
	}
}

func TestExport(t *testing.T) {
	c := open(t, nil)
	c.shopOn(server(t).URL)
	c.visit("shop.localhost", "/a?token=abcdef123456")
	c.visit("shop.localhost", "/bad", "User-Agent", "curl/8")
	get := func(path string, status int) string {
		t.Helper()
		w := c.send("GET", path, nil)
		c.want(w, status, nil)
		return w.Body.String()
	}
	c.until("兩筆連線", func() bool { return strings.Count(get("/api/logs/export?format=combined", 200), "\n") == 2 })

	w := c.send("GET", "/api/logs/export?format=combined&status=2xx&search=TOKEN&since=1h&host=shop.localhost", nil)
	if name := w.Header().Get("Content-Disposition"); !strings.HasPrefix(name, `attachment; filename="devdomain-requests-`+time.Now().Format("20060102-")) || !strings.HasSuffix(name, `.log"`) || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("檔名和類型是 %q %q", name, w.Header().Get("Content-Type"))
	}
	if body := w.Body.String(); strings.Count(body, "\n") != 1 || !strings.Contains(body, `"GET /a?token=<redacted:secret> HTTP/1.1" 200 2 `) {
		t.Errorf("得到 %q", body)
	}
	if raw := get("/api/logs/export?format=jsonl&raw=1&status=2xx", 200); !strings.Contains(raw, "abcdef123456") {
		t.Errorf("選了不要遮：%s", raw)
	}
	if none := get("/api/logs/export?format=combined&host=blog.localhost", 200); none != "" {
		t.Errorf("別的網域沒有記錄：%q", none)
	}
	if table := get("/api/logs/export?until=1h", 200); strings.Count(table, "\r\n") != 1 { // 沒寫格式就用 CSV，只剩欄位名稱
		t.Errorf("一小時以前沒有記錄：%q", table)
	}
	for _, bad := range []string{"format=xml", "since=昨天", "until=x", "status=abc"} {
		w := c.send("GET", "/api/logs/export?"+bad, nil)
		if w.Code != 400 || w.Header().Get("Content-Disposition") != "" {
			t.Errorf("%s 得到 %d %v", bad, w.Code, w.Header())
		}
	}

	if got := get("/api/events/export?format=csv", 200); !strings.Contains(got, "新增 shop.localhost,網頁,") {
		t.Errorf("事件是 %s", got)
	}
	if got := get("/api/messages/export?format=syslog", 200); !strings.HasPrefix(got, "<13") || !strings.Contains(got, ">1 20") || !strings.Contains(got, " - caddy - ") {
		t.Errorf("Caddy 訊息是 %.300s", got)
	}
	if got := get("/api/stats/export?range=24h", 200); !strings.Contains(got, ",shop.localhost,2,1,0,0,1,0,") {
		t.Errorf("統計是 %s", got)
	}
	get("/api/stats/export?range=x", 400)
	get("/api/events/export?format=combined", 400)
	if w := c.send("GET", "/api/logs/export", nil, "Host", "evil.test"); w.Code != http.StatusForbidden {
		t.Errorf("別的網域不能下載：%d", w.Code)
	}
}
