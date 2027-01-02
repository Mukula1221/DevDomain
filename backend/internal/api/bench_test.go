package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
)

func TestBench(t *testing.T) {
	c := open(t, nil)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(5 * time.Millisecond) }))
	defer server.Close()
	site := config.NewSite()
	site.Domains, site.Targets = []string{"shop"}, []string{fmt.Sprintf("localhost:%d", testkit.PortOf(t, server.URL))}
	c.want(c.send("POST", "/api/sites", map[string]any{"site": site}), 200, nil)

	view := func() (v benchView) {
		t.Helper()
		c.want(c.send("GET", "/api/bench", nil), 200, &v)
		return v
	}
	until := func(what string, ok func(benchView) bool) benchView {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			v := view()
			if ok(v) {
				return v
			}
			if time.Now().After(end) {
				t.Fatalf("等不到%s：%+v", what, v)
			}
		}
	}
	if v := view(); v.Running != nil || v.Runs == nil || len(v.Runs) != 0 {
		t.Errorf("還沒量過得到 %+v", v)
	}
	var failed reply.Error
	c.want(c.send("POST", "/api/bench", map[string]any{"host": "shop", "clients": 999}), 422, &failed)
	if len(failed.Problems) != 1 || failed.Problems[0].Field != "bench.clients" {
		t.Errorf("得到 %+v", failed)
	}
	c.want(c.send("POST", "/api/bench", map[string]any{"host": "nope.localhost"}), 409, nil)

	c.want(c.send("POST", "/api/bench", map[string]any{"host": "shop", "path": "/a", "clients": 2, "time": "30s"}), 200, nil)
	v := until("進度", func(v benchView) bool { return v.Running != nil && v.Running.Progress.Sent > 2 })
	if v.Running.Seconds != 30 || v.Running.Progress.Seconds <= 0 || v.Running.Progress.Seconds > 20 || v.Running.Clients != 2 || v.Running.Path != "/a" || len(v.Runs) != 0 {
		t.Errorf("量到一半是 %+v", v.Running)
	}
	c.want(c.send("POST", "/api/bench", map[string]any{"host": "shop"}), 409, &failed)
	if failed.Message != "另一項測試進行中，請等待完成或先停止" {
		t.Errorf("得到 %q", failed.Message)
	}
	c.want(c.send("POST", "/api/bench/stop", nil), 200, nil)
	v = until("停下來", func(v benchView) bool { return v.Running == nil })
	if len(v.Runs) != 1 || v.Runs[0].Ended != "stopped" || v.Runs[0].Sent < 3 || v.Error != "" {
		t.Fatalf("停下來之後是 %+v", v)
	}
	c.want(c.send("POST", "/api/bench/stop", nil), 200, nil) // 沒有在量也沒關係

	c.want(c.send("POST", "/api/bench", map[string]any{"host": "shop", "count": 3}), 200, nil)
	if v = until("第二次", func(v benchView) bool { return v.Running == nil && len(v.Runs) == 2 }); v.Runs[0].Sent != 3 {
		t.Errorf("第二次是 %+v", v.Runs[0])
	}
	c.want(c.send("DELETE", "/api/bench/"+v.Runs[1].ID, nil), 200, nil)
	c.want(c.send("DELETE", "/api/bench/"+v.Runs[1].ID, nil), 404, nil)
	if v = view(); len(v.Runs) != 1 || v.Runs[0].Sent != 3 {
		t.Errorf("刪掉之後是 %+v", v.Runs)
	}
}
