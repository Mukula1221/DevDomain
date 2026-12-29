package cli

import (
	"strings"
	"testing"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/testkit/caddylog"
	"devdomain/lang"
)

// visited 寫幾筆假的連線記錄。
func (s *shell) visited(lines ...string) {
	s.t.Helper()
	caddylog.Append(s.t, s.app.Engine.AccessLog(), lines...)
}

func TestLogsCutHalfway(t *testing.T) {
	s := open(t, nil)
	s.visited(caddylog.Line(time.Now(), "blog.localhost", "/cut", 200, 0, nil), caddylog.Line(time.Now(), "blog.localhost", "/fine", 200, 5, nil))
	if got := s.ok("logs"); !strings.Contains(got, "blog.localhost/cut  -") || !strings.Contains(got, "blog.localhost/fine  5 ms") {
		t.Errorf("傳到一半斷線的不知道花了多久，不能寫 0 ms：%s", got)
	}
}

func TestExportLogs(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "type=respond", "body=hi")
	now := time.Now()
	s.visited(
		caddylog.Line(now.Add(-3*time.Hour), "shop.localhost", "/old", 200, 5, nil), caddylog.Line(now, "shop.localhost", "/a?token=abcdef123456", 200, 5, nil),
		caddylog.Line(now, "shop.localhost", "/bad", 500, 5, nil), caddylog.Line(now, "blog.localhost", "/b", 200, 5, nil), caddylog.Line(now, "api.blog.localhost", "/c", 200, 5, nil),
	)
	count := func(text string) int { return strings.Count(text, "\n") }
	all := s.ok("logs", "export")
	if count(all) != 5 || !strings.Contains(all, `"GET /a?token=<redacted:secret> HTTP/2.0" 200 100 "-" "-"`) || strings.Contains(all, "\x1b[") {
		t.Errorf("沒寫格式就用 combined，而且要遮：%s", all)
	}
	if got := s.ok("logs", "export", "shop", "--since", "1h", "--raw"); count(got) != 2 || !strings.Contains(got, "abcdef123456") {
		t.Errorf("只要 shop 最近一小時的，不遮：%s", got)
	}
	if got := s.ok("logs", "export", "blog", "--format", "jsonl"); count(got) != 1 || !strings.Contains(got, `"uri":"/b"`) {
		t.Errorf("自動接上的網域沒有存過，記錄裡有就可以：%s", got)
	}
	if got := s.ok("logs", "export", "api.blog"); count(got) != 1 || !strings.Contains(got, "/c") {
		t.Errorf("後面的 .localhost 可以不寫：%s", got)
	}
	if got := s.ok("logs", "export", "--status", "5xx"); count(got) != 1 || !strings.Contains(got, "/bad") {
		t.Errorf("只要 5xx：%s", got)
	}
	if got := s.ok("logs", "export", "--search", "OLD", "--until", "1h", "--format", "csv"); strings.Count(got, "\r\n") != 2 || !strings.HasPrefix(got, "\ufeff") {
		t.Errorf("CSV 要有 BOM：%q", got)
	}
	if got := s.ok("logs", "export", "--caddy", "--format", "syslog"); !strings.Contains(got, " - caddy - ") {
		t.Errorf("Caddy 訊息：%.200s", got)
	}
	s.fails(1, "combined、", "logs", "export", "--format", "xml")
	s.fails(1, "昨天", "logs", "export", "--since", "昨天")
	s.fails(1, "abc", "logs", "export", "--status", "abc")
	s.fails(1, "目前有：shop.localhost", "logs", "export", "nope")
	s.fails(2, "用法：devdomain logs export", "logs", "export", "--format")
	s.fails(2, "用法：devdomain logs export", "logs", "export", "a", "b")
	s.fails(2, "--caddy 不能跟網域一起用", "logs", "export", "shop", "--caddy")
	s.fails(2, "container 裡面", "logs", "export", "-o", "x.log")
	if got := s.ok("logs", "blog"); !strings.Contains(got, "blog.localhost/b") {
		t.Errorf("看記錄也可以用自動接上的網域：%s", got)
	}
}

func TestEventsCommand(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "type=respond", "body=hi")
	s.app.Engine.Note(t.Context(), events.Event{Kind: events.Crashed, Bad: true, By: events.AI("claude-code"), Say: lang.T("修改 {name}", "blog")})
	got := s.ok("events")
	contains(t, got, "Caddy", "新增 shop.localhost（指令）", "修改 blog（claude-code）")
	if last := s.ok("events", "-n", "1"); strings.Count(last, "\n") != 1 || !strings.Contains(last, "修改 blog") {
		t.Errorf("只要最後一筆：%s", last)
	}
	contains(t, s.ok("events", "export"), "time,kind,event,by,problem,project,site\r\n", ",add,新增 shop.localhost,指令,,,")
	contains(t, s.ok("events", "export", "--format", "syslog"), "<131>1 ")
	s.fails(1, "syslog", "events", "export", "--format", "har")
	s.fails(2, "用法：devdomain events", "events", "what")
	s.fails(2, "筆數", "events", "-n", "0")
}

func TestStatsCommand(t *testing.T) {
	s := open(t, nil)
	contains(t, s.ok("stats"), "沒有連線")
	now := time.Now()
	var lines []string
	for range 1234 {
		lines = append(lines, caddylog.Line(now, "shop.localhost", "/orders/1", 200, 5, nil))
	}
	s.visited(append(lines, caddylog.Line(now, "shop.localhost", "/bad", 500, 5, nil), caddylog.Line(now, "blog.localhost", "/slow", 200, 2500, nil), caddylog.Line(now.Add(-50*time.Hour), "blog.localhost", "/old", 200, 5, nil))...)
	got := s.ok("stats")
	contains(t, got, "1,236", "0.1%", "shop.localhost", "/orders/{id}", "blog.localhost/slow", "/bad", "5 ms")
	if strings.Contains(got, "/old") {
		t.Errorf("沒寫就是最近 24 小時：%s", got)
	}
	contains(t, s.ok("stats", "blog", "--since", "7d"), "blog.localhost/old")
	if one := s.ok("stats", "blog", "--since", "7d"); strings.Contains(one, "shop.localhost") {
		t.Errorf("只看 blog：%s", one)
	}
	contains(t, s.ok("stats", "export", "--since", "1h"), "time,host,requests,", ",shop.localhost,1235,1234,0,0,1,0,")
	s.fails(1, "1h", "stats", "--since", "昨天")
	s.fails(2, "用法：devdomain stats", "stats", "a", "b")
}
