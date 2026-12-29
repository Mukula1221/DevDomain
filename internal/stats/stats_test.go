package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/testkit/caddylog"
)

// noon 是測試裡的「現在」。
var noon = time.Date(2026, 12, 29, 12, 30, 20, 0, time.Local)

type kit struct {
	*Stats
	t   *testing.T
	dir string
	at  time.Time
	o   Options
}

func open(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, dir: t.TempDir(), at: noon, o: Options{Days: 30, Paths: 10}}
	k.reopen()
	return k
}

// reopen 跟重開 container 一樣，只剩下存起來的。
func (k *kit) reopen() {
	k.Stats = Open(filepath.Join(k.dir, "stats.json.gz"), filepath.Join(k.dir, "access.log"), func() Options { return k.o })
	k.Stats.now = func() time.Time { return k.at }
}

func (k *kit) log() string { return filepath.Join(k.dir, "access.log") }

// visit 是 ago 之前有人打開 host 的 uri。
func (k *kit) visit(ago time.Duration, host, uri string, status int, millis float64) {
	k.t.Helper()
	caddylog.Append(k.t, k.log(), caddylog.Line(k.at.Add(-ago), host, uri, status, millis, nil))
}

func (k *kit) report(span string, hosts ...string) Report {
	k.t.Helper()
	w, ok := Span(span, k.at)
	if !ok {
		k.t.Fatalf("沒有 %s", span)
	}
	r, err := k.Report(w, hosts)
	if err != nil {
		k.t.Fatal(err)
	}
	return r
}

func (k *kit) want(span string, count int64, hosts ...string) Report {
	k.t.Helper()
	r := k.report(span, hosts...)
	var cells int64
	for _, c := range r.Cells {
		cells += c.Count
	}
	if r.Total.Count != count || cells != count {
		k.t.Errorf("%s %v 是 %d 次，每一格加起來 %d 次，要的是 %d", span, hosts, r.Total.Count, cells, count)
	}
	return r
}

func TestNotCountedTwice(t *testing.T) {
	k := open(t)
	k.want("1h", 0)
	k.visit(2*time.Minute, "shop.localhost", "/a", 200, 5)
	k.visit(time.Minute, "shop.localhost", "/b", 500, 5)
	k.want("1h", 2)
	k.want("1h", 2)
	if err := k.Save(); err != nil {
		t.Fatal(err)
	}
	k.visit(0, "shop.localhost", "/c", 200, 5) // 關掉的時候 Caddy 還在寫
	k.reopen()
	k.want("1h", 3)

	// 存過之後才讀到的，還沒存就當掉。從記錄檔重新算，一樣不多不少
	k.reopen()
	k.want("1h", 3)

	old := strings.TrimSuffix(k.log(), ".log") + k.at.UTC().Format("-2006-01-02T15-04-05.000") + "-size.log"
	k.visit(0, "shop.localhost", "/d", 200, 5)
	if err := os.Rename(k.log(), old); err != nil {
		t.Fatal(err)
	}
	k.visit(0, "shop.localhost", "/e", 200, 5)
	k.want("1h", 5)

	if err := accesslog.Clear(k.log()); err != nil {
		t.Fatal(err)
	}
	k.want("1h", 5) // 清掉記錄，統計還在
	k.at = k.at.Add(time.Second)
	k.visit(0, "shop.localhost", "/f", 200, 5)
	r := k.want("1h", 6)
	if r.Total.Failed != 1 || r.Hosts[0].Host != "shop.localhost" || r.Hosts[0].Count != 6 {
		t.Errorf("得到 %+v", r)
	}
}

func TestCells(t *testing.T) {
	k := open(t)
	k.visit(0, "a.localhost", "/", 200, 5)
	k.visit(59*time.Minute, "a.localhost", "/", 200, 5)
	k.visit(61*time.Minute, "a.localhost", "/", 200, 5)
	k.visit(23*time.Hour, "a.localhost", "/", 200, 5)
	k.visit(25*time.Hour, "a.localhost", "/", 200, 5)
	k.visit(6*24*time.Hour, "a.localhost", "/", 200, 5)
	k.visit(8*24*time.Hour, "a.localhost", "/", 200, 5)
	k.visit(29*24*time.Hour, "a.localhost", "/", 200, 5)
	for _, c := range []struct {
		span  string
		count int64
		cells int
		first string // 第一格的開始
		last  string
		now   int64 // 最後一格有幾次
	}{
		{"1h", 2, 60, "12/29 11:31", "12/29 12:30", 1}, {"24h", 4, 95, "12/28 13:00", "12/29 12:30", 1}, {"7d", 6, 53, "12/23 00:00", "12/29 12:00", 1}, {"30d", 8, 30, "11/30 00:00", "12/29 00:00", 3},
	} {
		r := k.want(c.span, c.count)
		if len(r.Cells) != c.cells || r.Cells[0].At.Format("01/02 15:04") != c.first {
			t.Errorf("%s 有 %d 格，從 %s 開始；要的是 %d 格，從 %s 開始", c.span, len(r.Cells), r.Cells[0].At.Format("01/02 15:04"), c.cells, c.first)
		}
		if last := r.Cells[len(r.Cells)-1]; last.At.Format("01/02 15:04") != c.last || last.Count != c.now {
			t.Errorf("%s 的最後一格要是現在，還沒到的不用列：%+v", c.span, last)
		}
	}
	if since := k.report("30d").Since; since == nil || !since.Before(k.at.AddDate(0, 0, -28)) {
		t.Errorf("要說從什麼時候開始有：%v", since)
	}
	if _, ok := Span("5m", k.at); ok {
		t.Error("沒有這個範圍")
	}
	for since, want := range map[time.Duration]string{20 * time.Minute: "12/29 12:10", 3 * time.Hour: "12/29 09:00", 24 * time.Hour: "12/28 12:00", 48 * time.Hour: "12/27 00:00"} {
		if got := Since(since, k.at).Starts[0].Format("01/02 15:04"); got != want {
			t.Errorf("%v 之前從 %s 開始，要的是 %s", since, got, want)
		}
	}
}

func TestKeepsOnlyRecent(t *testing.T) {
	k := open(t)
	k.o.Days = 2
	k.visit(0, "a.localhost", "/", 200, 5)
	k.want("30d", 1)
	k.at = k.at.Add(26 * time.Hour)
	k.want("24h", 0)
	k.want("30d", 1)
	if n := len(k.data.Minutes); n != 0 {
		t.Errorf("每分鐘的只留一天，還剩 %d 格", n)
	}
	k.at = k.at.Add(48 * time.Hour)
	k.want("30d", 0)
	for name, n := range map[string]int{"每小時": len(k.data.Hours), "路徑每分鐘": len(k.data.Paths.Minutes), "路徑每小時": len(k.data.Paths.Hours), "路徑每天": len(k.data.Paths.Days)} {
		if n != 0 {
			t.Errorf("%s的還剩 %d 格", name, n)
		}
	}
}

func TestHosts(t *testing.T) {
	k := open(t)
	for range 3 {
		k.visit(0, "shop.localhost", "/", 200, 5)
	}
	k.visit(0, "api.shop.localhost", "/orders", 500, 5)
	k.visit(0, "blog.localhost", "/", 200, 5)
	k.visit(0, "blog.localhost", "/", 200, 5)
	r := k.want("1h", 6)
	var order []string
	for _, h := range r.Hosts {
		order = append(order, h.Host)
	}
	if got := strings.Join(order, " "); got != "shop.localhost blog.localhost api.shop.localhost" {
		t.Errorf("要照次數排：%s", got)
	}
	k.want("1h", 3, "shop.localhost")
	k.want("1h", 4, "*.shop.localhost", "shop.localhost")
	r = k.want("1h", 1, "*.shop.localhost")
	if len(r.Hosts) != 1 || len(r.Most) != 1 || r.Most[0].Path != "/orders" || r.Most[0].Host != "api.shop.localhost" {
		t.Errorf("排行也只看這個網域：%+v", r)
	}
	k.want("1h", 0, "nope.localhost")
}

func TestTopPaths(t *testing.T) {
	k := open(t)
	for i := range 30 {
		k.visit(0, "shop.localhost", fmt.Sprintf("/orders/%d", i), 200, 10)
	}
	for range 20 {
		k.visit(0, "shop.localhost", "/", 200, 5)
	}
	k.visit(0, "shop.localhost", "/report", 200, 4000)
	k.visit(0, "shop.localhost", "/broken", 500, 5)
	k.visit(0, "shop.localhost", "/broken", 404, 5)
	for _, span := range []string{"1h", "24h", "7d", "30d"} {
		r := k.report(span)
		if r.Most[0].Path != "/orders/{id}" || r.Most[0].Count != 30 || r.Slow[0].Path != "/report" || len(r.Failed) != 1 || r.Failed[0].Path != "/broken" || r.Failed[0].Failed != 2 {
			t.Errorf("%s 得到\n最常打開 %+v\n最慢 %+v\n最常出錯 %+v", span, r.Most, r.Slow, r.Failed)
		}
	}
}

func TestTargets(t *testing.T) {
	k := open(t)
	to := func(ago time.Duration, host, target string, status int, millis float64) {
		caddylog.Append(t, k.log(), caddylog.Line(k.at.Add(-ago), host, "/", status, millis, map[string]any{"dd_up": target}))
	}
	for range 3 {
		to(time.Minute, "shop.localhost", "127.0.0.1:5173", 200, 10)
	}
	to(0, "shop.localhost", "127.0.0.1:5174", 502, 2)
	to(0, "shop.localhost", "/run/devdomain/to/ab12.5174.sock", 200, 800)
	to(0, "blog.localhost", "nas.local:80", 200, 5)
	to(2*time.Hour, "shop.localhost", "127.0.0.1:5173", 200, 10)
	k.visit(0, "shop.localhost", "/", 200, 5) // 不知道接到哪裡的不列
	said := func(rows []Row) string {
		var out []string
		for _, r := range rows {
			out = append(out, fmt.Sprintf("%s→%s %d/%d", r.Host, r.Target, r.Failed, r.Count))
		}
		return strings.Join(out, " ")
	}
	if got := said(k.report("1h", "shop.localhost").Targets); got != "shop.localhost→localhost:5173 0/3 shop.localhost→localhost:5174 1/2" {
		t.Errorf("最近一小時是 %s", got)
	}
	for _, span := range []string{"24h", "7d", "30d"} {
		if got := said(k.report(span).Targets); got != "shop.localhost→localhost:5173 0/4 shop.localhost→localhost:5174 1/2 blog.localhost→nas.local:80 0/1" {
			t.Errorf("%s 是 %s", span, got)
		}
	}
	if p50 := k.report("1h", "shop.localhost").Targets[1].P50; p50 == nil || *p50 > 800 {
		t.Errorf("要算得出一般多快：%v", p50)
	}
	if err := k.Save(); err != nil {
		t.Fatal(err)
	}
	k.reopen()
	if got := said(k.report("1h", "blog.localhost").Targets); got != "blog.localhost→nas.local:80 0/1" {
		t.Errorf("重開之後是 %s", got)
	}
}

// 路徑一直換時不能一直長大，但是最常打開、最慢、最常出錯的要留著。
func TestPathsDoNotGrow(t *testing.T) {
	k := open(t)
	var lines []string
	add := func(uri string, status int, millis float64) {
		lines = append(lines, caddylog.Line(k.at, "shop.localhost", uri, status, millis, nil))
	}
	for i := range 50 {
		add("/home", 200, 5)
		add("/slow", 200, 9000)
		add("/broken", 500, 5)
		for j := range 40 {
			add(fmt.Sprintf("/x-%d-%d.js", i, j), 200, 5)
		}
	}
	caddylog.Append(t, k.log(), lines...)
	r := k.want("1h", int64(len(lines))) // 忘掉的路徑還是算在網域裡
	for name, cells := range map[string]insideCells{"分鐘": k.data.Paths.Minutes, "小時": k.data.Paths.Hours, "天": k.data.Paths.Days} {
		for _, hosts := range cells {
			if n := len(hosts["shop.localhost"]); n > 2*k.o.Paths {
				t.Errorf("每%s記了 %d 個路徑", name, n)
			}
		}
	}
	if r.Most[0].Path != "/home" && r.Most[0].Path != "/slow" && r.Most[0].Path != "/broken" || r.Slow[0].Path != "/slow" || r.Slow[0].Count != 50 || r.Failed[0].Count != 50 {
		t.Errorf("得到 %+v", r)
	}
}

func TestTooManyHosts(t *testing.T) {
	k := open(t)
	var lines []string
	for i := range maxHosts + 50 {
		lines = append(lines, caddylog.Line(k.at, fmt.Sprintf("a%d.localhost", i), "/", 200, 5, nil))
	}
	caddylog.Append(t, k.log(), lines...)
	r := k.want("1h", int64(len(lines)))
	if len(r.Hosts) > maxHosts+1 || !slices.ContainsFunc(r.Hosts, func(h Row) bool { return h.Host == other && h.Count == 50 }) {
		t.Errorf("後面的要合在一起，得到 %d 個", len(r.Hosts))
	}
}

func TestBrokenFile(t *testing.T) {
	k := open(t)
	k.visit(0, "shop.localhost", "/", 200, 5)
	if err := os.WriteFile(filepath.Join(k.dir, "stats.json.gz"), []byte("壞掉了"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.Read(); err == nil {
		t.Error("要說檔案壞了")
	}
	k.want("1h", 1) // 從還留著的記錄重新算
	if err := k.Save(); err != nil {
		t.Fatal(err)
	}
	k.reopen()
	if err := k.Read(); err != nil {
		t.Errorf("存過就好了：%v", err)
	}
	k.want("1h", 1)
}

func TestClear(t *testing.T) {
	k := open(t)
	k.visit(0, "shop.localhost", "/", 200, 5)
	k.want("1h", 1)
	k.visit(0, "shop.localhost", "/", 200, 5) // 還沒讀到的也要清掉
	if err := k.Clear(); err != nil {
		t.Fatal(err)
	}
	k.want("1h", 0)
	k.reopen()
	r := k.want("30d", 0)
	if r.Since != nil {
		t.Errorf("清掉之後不知道從什麼時候開始：%v", r.Since)
	}
	k.visit(0, "shop.localhost", "/", 200, 5)
	k.want("1h", 1)
}

func TestRunSavesAtTheEnd(t *testing.T) {
	k := open(t)
	k.visit(0, "shop.localhost", "/", 200, 5)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.Run(ctx, func(err error) { t.Error(err) })
		close(done)
	}()
	cancel()
	<-done
	if _, err := os.Stat(filepath.Join(k.dir, "stats.json.gz")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(k.log()); err != nil {
		t.Fatal(err)
	}
	k.reopen()
	k.want("1h", 1)
}

// 畫面拿到的名稱不能變，沒有的要是 null。
func TestReportJSON(t *testing.T) {
	k := open(t)
	b, err := json.Marshal(k.report("1h").Total)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"count":0,"failed":0,"codes":[0,0,0,0,0],"out":0,"in":0,"p50":null,"p95":null,"p99":null}`; string(b) != want {
		t.Errorf("得到 %s", b)
	}
}
