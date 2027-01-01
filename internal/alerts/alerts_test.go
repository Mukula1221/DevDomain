package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/lang"
)

var noon = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func item(text string, count int) Item {
	return Item{At: noon, Kind: config.AlertCrash, Text: text, Count: count, Project: "p1"}
}

// 跟官方文件的範例一樣，連結在設計文件。
func TestFormats(t *testing.T) {
	m := New([]Item{item("shop 的 my_api 已停止 <a&b>", 1), item("blog 已停止", 12)}, noon, lang.Source)
	for to, want := range map[string]string{
		config.AlertSlack:   `{"text":"*DevDomain*\nshop 的 my_api 已停止 &lt;a&amp;b&gt;\nblog 已停止 ×12"}`,
		config.AlertDiscord: `{"allowed_mentions":{"parse":[]},"content":"**DevDomain**\nshop 的 my\\_api 已停止 <a&b>\nblog 已停止 ×12"}`,
		config.AlertTeams: `{"attachments":[{"content":{"$schema":"http://adaptivecards.io/schemas/adaptive-card.json","body":[{"text":"DevDomain","type":"TextBlock","weight":"Bolder"},` +
			`{"spacing":"Small","text":"shop 的 my_api 已停止 <a&b>","type":"TextBlock","wrap":true},{"spacing":"Small","text":"blog 已停止 ×12","type":"TextBlock","wrap":true}],"type":"AdaptiveCard","version":"1.2"},` +
			`"contentType":"application/vnd.microsoft.card.adaptive","contentUrl":null}],"type":"message"}`,
		config.AlertJSON: `{"events":[{"at":"2026-12-30T12:00:00Z","kind":"crash","text":"shop 的 my_api 已停止 <a&b>","count":1,"project":"p1"},` +
			`{"at":"2026-12-30T12:00:00Z","kind":"crash","text":"blog 已停止","count":12,"project":"p1"}],"text":"shop 的 my_api 已停止 <a&b>\nblog 已停止 ×12"}`,
	} {
		body, err := m.body(to)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(body)); got != want {
			t.Errorf("%s 得到\n%s\n要的是\n%s", to, got, want)
		}
	}
}

func TestLimits(t *testing.T) {
	list := []Item{item("無法連線到 password=hunter2 的\n資料庫", 1)}
	for i := range 14 {
		list = append(list, item(strings.Repeat("_", 400)+fmt.Sprint(i), 1))
	}
	m := New(list, noon, lang.Source)
	for _, to := range config.AlertPlaces[1:] {
		body, err := m.body(to)
		if err != nil {
			t.Fatal(err)
		}
		if text := string(body); strings.Contains(text, "hunter2") {
			t.Errorf("%s 的密碼沒有遮掉", to)
		}
		if len(body) > 28<<10 {
			t.Errorf("%s 有 %d 個 byte，太大", to, len(body))
		}
		var got struct{ Content string }
		if json.Unmarshal(body, &got); len([]rune(got.Content)) > 2000 {
			t.Errorf("Discord 最多 2000 個字，有 %d", len([]rune(got.Content)))
		}
	}
	if len(m.lines) != 11 || !strings.Contains(m.lines[0], "的 資料庫") || !strings.Contains(m.lines[10], "另有 5 件") {
		t.Errorf("得到 %q", m.lines)
	}
}

func event(kind, project, text string) events.Entry {
	return events.Entry{At: noon, Kind: kind, Project: project, Text: text}
}

func TestKinds(t *testing.T) {
	for _, c := range []struct {
		e    events.Entry
		want string
	}{
		{event(events.Crashed, "p1", ""), "crash"}, {event(events.Failed, "p1", ""), "fail"}, {event(events.Crashed, "", ""), "caddy"}, {event(events.Failed, "", ""), "caddy"},
		{event(events.Down, "", ""), "down"}, {event(events.Up, "", ""), "up"}, {event(events.Disk, "", ""), "disk"}, {event(events.Alert, "", ""), ""}, {event(events.Stopped, "p1", ""), ""}, {event(events.Started, "p1", ""), ""},
	} {
		if got := KindOf(c.e); got != c.want {
			t.Errorf("%s 得到 %q，要的是 %q", c.e.Kind, got, c.want)
		}
	}
}

func TestGather(t *testing.T) {
	var g Gather
	due := func(after time.Duration, every time.Duration) string {
		var out []string
		for _, x := range g.Due(noon.Add(after), every) {
			out = append(out, fmt.Sprintf("%s×%d", x.Text, x.Count))
		}
		return strings.Join(out, " ")
	}
	crash := func(texts ...string) {
		for _, text := range texts {
			g.Add(event(events.Crashed, "p1", text))
		}
	}
	step := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s：得到 %q，要的是 %q", name, got, want)
		}
	}
	crash("web", "api", "web")
	step("第一次馬上送，不一樣的放在同一則", due(0, 5*time.Minute), "api×1 web×2")
	crash("web", "web")
	step("時間還沒到", due(time.Minute, 5*time.Minute), "")
	crash("db", "web")
	step("別的事不用等", due(2*time.Minute, 5*time.Minute), "db×1")
	step("時間到了一起說", due(5*time.Minute, 5*time.Minute), "web×3")
	step("沒有再發生", due(20*time.Minute, 5*time.Minute), "")
	if len(g.groups) != 0 {
		t.Errorf("沒有再發生的要忘記：%v", g.groups)
	}
	crash("web")
	step("過了很久又發生", due(21*time.Minute, 0), "web×1")
	crash("web")
	step("設成 0 每次都送", due(21*time.Minute, 0), "web×1")
}

func TestSend(t *testing.T) {
	type seen struct {
		path, body string
		head       http.Header
	}
	var got seen
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = seen{r.Method + " " + r.Host + r.URL.String(), string(b), r.Header}
		if r.URL.Path == "/ok" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Retry-After", "7.5")
		w.Header().Set("Location", "/ok")
		var code int
		fmt.Sscanf(r.URL.Path, "/%d", &code)
		w.WriteHeader(code)
	})
	web, computer := httptest.NewTLSServer(handler), httptest.NewServer(handler)
	defer web.Close()
	defer computer.Close()
	asked := 0
	s := Sender{HTTP: web.Client(), Computer: func(ctx context.Context, port int) (net.Conn, error) {
		if asked = port; port == 1 {
			return nil, lang.T("{targets}沒有回應", "localhost:1")
		}
		return net.Dial("tcp", computer.Listener.Addr().String())
	}}
	m := New([]Item{item("shop 已停止", 1)}, noon, lang.Source)
	web.URL = "https://example.com" // web.Client() 會把這個網域接到測試的伺服器，不會真的連出去

	if err := s.Send(t.Context(), config.AlertSlack, web.URL+"/ok?key=1", m); err != nil || got.path != "POST "+strings.TrimPrefix(web.URL, "https://")+"/ok?key=1" || got.head.Get("Content-Type") != "application/json" || got.head.Get("ce-id") != "" {
		t.Errorf("得到 %v %+v", err, got)
	}
	if err := s.Send(t.Context(), config.AlertJSON, "http://localhost:3000/ok", m); err != nil || asked != 3000 || got.path != "POST localhost:3000/ok" || got.head.Get("ce-id") != m.id || got.head.Get("ce-type") != "devdomain.alert" || got.head.Get("ce-time") != "2026-12-30T12:00:00Z" {
		t.Errorf("這台電腦的要請 Computer 連：%v %d %+v", err, asked, got)
	}
	for address, want := range map[string]struct {
		text  string
		again bool
		after time.Duration
	}{
		web.URL + "/404/secret":     {"對方回應 404，網址可能已停用", false, 0},
		web.URL + "/400/secret":     {"對方回應 400", false, 7500 * time.Millisecond},
		web.URL + "/302/secret":     {"對方回應 302，要求轉址到其他網址", false, 0},
		web.URL + "/429/secret":     {"對方回應 429", true, 7500 * time.Millisecond},
		web.URL + "/503/secret":     {"對方回應 503", true, 7500 * time.Millisecond},
		"http://127.0.0.1:1/secret": {"localhost:1 沒有回應", true, 0},
		"http://example.com/secret": {"http 僅限 localhost，其他網址必須使用 https", false, 0},
	} {
		err := s.Send(t.Context(), config.AlertSlack, address, m)
		if err == nil || err.Error() != want.text || err.Again != want.again || err.After != want.after {
			t.Errorf("%s 得到 %+v，要的是 %+v", address, err, want)
		}
	}
	web.Close()
	if err := s.Send(t.Context(), config.AlertSlack, web.URL+"/secret", m); err == nil || !err.Again || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "https://") {
		t.Errorf("連不到要再試，說明裡不能有網址：%v", err)
	}
}
