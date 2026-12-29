package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/hostaddr"
	"devdomain/lang"
)

// receiver 收通知。answer 決定第幾次要回答什麼。
type receiver struct {
	mu     sync.Mutex
	got    []string
	answer func(n int) int
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	b, _ := io.ReadAll(req.Body)
	var body struct{ Text string }
	if err := json.Unmarshal(b, &body); err != nil {
		body.Text = err.Error()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, body.Text)
	if r.answer != nil {
		w.WriteHeader(r.answer(len(r.got)))
	}
}

// take 拿走收到的。
func (r *receiver) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	defer func() { r.got = nil }()
	return strings.Join(r.got, " | ")
}

func watched(t *testing.T, o Options) (*Engine, *receiver, func(change func(*config.Settings))) {
	t.Helper()
	o.DataDir, o.RunDir, o.HostOverride, o.Lang = t.TempDir(), t.TempDir(), "127.0.0.1", lang.Source
	e, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	r := &receiver{}
	s := httptest.NewServer(r)
	t.Cleanup(s.Close)
	c := config.Default()
	c.Settings.AlertTo, c.Settings.AlertURL = config.AlertJSON, fmt.Sprintf("http://localhost:%d/secret", portOf(t, s.URL))
	save := func(change func(*config.Settings)) {
		t.Helper()
		change(&c.Settings)
		if err := e.Store.Save(c, lang.T("修改設定")); err != nil {
			t.Fatal(err)
		}
	}
	save(func(*config.Settings) {})
	return e, r, save
}

func crash(text string) events.Event {
	return events.Event{Kind: events.Crashed, Bad: true, Project: "p1", Say: lang.T("{what}", text)}
}

func TestAlertsAreSent(t *testing.T) {
	var mu sync.Mutex
	var there []events.Entry // 使用者電腦上的事件
	computer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect { // 收通知的程式在使用者的電腦，要請背景程式連過去
			if r.Header.Get(control.TokenHeader) != "secret" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			tunnel(t, w, strings.Replace(r.Host, "localhost", "127.0.0.1", 1))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		after := 0
		fmt.Sscan(r.URL.Query().Get("after"), &after)
		json.NewEncoder(w).Encode(control.Events{Entries: there[min(after, len(there)):], Next: int64(len(there))})
	}))
	defer computer.Close()
	e, r, save := watched(t, Options{HostPort: portOf(t, computer.URL), HostToken: "secret"})
	computerSays := func(text string, at time.Time) {
		mu.Lock()
		defer mu.Unlock()
		there = append(there, events.Entry{At: at, Kind: events.Failed, Project: "p1", Text: text})
	}
	a := alerting{e: e}
	step := func(name string, at time.Duration, want string) {
		t.Helper()
		if err := a.look(t.Context(), time.Now().Add(at)); err != nil {
			t.Fatal(err)
		}
		if got := r.take(); got != want {
			t.Errorf("%s：收到 %q，要的是 %q", name, got, want)
		}
	}
	e.Note(t.Context(), crash("以前的"))
	step("剛打開", 0, "")
	e.Note(t.Context(), crash("web 停掉了"))
	e.Note(t.Context(), events.Event{Kind: events.Started, Project: "p1", Say: lang.T("{what}", "web 啟動")})
	e.Note(t.Context(), events.Event{Kind: events.Down, Bad: true, Say: lang.T("{what}", "目標壞掉了")})
	step("只有選的才送", 0, "web 停掉了")
	e.Note(t.Context(), crash("web 停掉了"))
	e.Note(t.Context(), crash("web 停掉了"))
	step("一樣的先等", time.Minute, "")
	computerSays("以前的", time.Now().Add(-time.Hour))
	computerSays("api 沒有啟動成功", time.Now())
	step("使用者電腦上的", time.Minute, "api 沒有啟動成功")
	step("時間到了", 6*time.Minute, "web 停掉了 ×2")
	save(func(s *config.Settings) { s.AlertOn = []string{config.AlertDown} })
	e.Note(t.Context(), crash("web 停掉了"))
	e.Note(t.Context(), events.Event{Kind: events.Down, Bad: true, Say: lang.T("{what}", "目標壞掉了")})
	step("改了要通知哪些", 7*time.Minute, "目標壞掉了")
	save(func(s *config.Settings) { s.AlertTo = "" })
	e.Note(t.Context(), events.Event{Kind: events.Down, Bad: true, Say: lang.T("{what}", "目標又壞掉了")})
	step("不通知", 8*time.Minute, "")
	save(func(s *config.Settings) { s.AlertTo = config.AlertJSON })
	step("關掉那段時間的不補送", 0, "")
}

// tunnel 把連線接到 address，跟背景程式做的一樣。
func tunnel(t *testing.T, w http.ResponseWriter, address string) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	defer conn.Close()
	up, err := net.Dial("tcp", address)
	if err != nil {
		t.Error(err)
		return
	}
	defer up.Close()
	io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
	go io.Copy(up, conn)
	io.Copy(conn, up)
}

func TestAlertRetries(t *testing.T) {
	was := alertWait
	alertWait = time.Millisecond
	defer func() { alertWait = was }()
	for name, c := range map[string]struct {
		answer func(n int) int
		tries  int
		why    string
	}{
		"第三次才好":    {func(n int) int { return map[bool]int{true: 503, false: 200}[n < 3] }, 3, ""},
		"一直不好":     {func(int) int { return 503 }, 4, "通知送不出去：對方回應 503"},
		"網址停用不用再試": {func(int) int { return 404 }, 1, "通知送不出去：對方回應 404，網址可能已經停用了"},
	} {
		e, r, save := watched(t, Options{})
		save(func(s *config.Settings) { s.AlertTries = 4 })
		r.answer = c.answer
		a := alerting{e: e}
		look := func() {
			if err := a.look(t.Context(), time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		look()
		e.Note(t.Context(), crash("web 停掉了"))
		look()
		look() // 送不出去的那件事，不能又送一次
		if n := len(r.got); n != c.tries {
			t.Errorf("%s：送了 %d 次，要的是 %d 次", name, n, c.tries)
		}
		list, _, err := e.EventsAfter(t.Context(), EventCursor{}, 100, lang.Source)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(x events.Entry) bool { return x.Kind == events.Alert })
		if (c.why == "") != (i < 0) || i >= 0 && (list[i].Text != c.why || !list[i].Bad) {
			t.Errorf("%s：事件是 %+v", name, list)
		}
	}
}

// 送不出去、還在等的時候使用者關掉了，就不要再試。
func TestAlertStopsWhenTurnedOff(t *testing.T) {
	was := alertWait
	alertWait = 50 * time.Millisecond
	defer func() { alertWait = was }()
	e, r, save := watched(t, Options{})
	r.answer = func(int) int { save(func(s *config.Settings) { s.AlertTo = "" }); return 503 }
	a := alerting{e: e}
	for range 2 {
		if err := a.look(t.Context(), time.Now()); err != nil {
			t.Fatal(err)
		}
		e.Note(t.Context(), crash("web 停掉了"))
	}
	if len(r.got) != 1 {
		t.Errorf("送了 %d 次", len(r.got))
	}
}

func TestTargetTurns(t *testing.T) {
	w := targetWatch{}
	// bad 是這次不好的，後面有 * 的是 Caddy 不送請求過去，其他的是連不到
	step := func(name, want string, bad ...string) {
		t.Helper()
		now := map[string]map[string]caddy.Target{"s1": {"localhost:1": {}, "localhost:2": {}}, "s2": {"localhost:3": {}}}
		reach := map[string]string{"localhost:1": hostaddr.Reachable, "localhost:2": hostaddr.Reachable} // localhost:3 不知道
		for _, x := range bad {
			site, target, _ := strings.Cut(x, " ")
			if at, skipped := strings.CutSuffix(target, "*"); skipped {
				now[site][at] = caddy.Target{Skipped: true}
			} else {
				reach[target] = hostaddr.Refused
			}
		}
		var got []string
		for _, x := range w.look(now, reach) {
			got = append(got, fmt.Sprintf("%s %s %v", x.site, x.target, x.up))
		}
		if text := strings.Join(got, ", "); text != want {
			t.Errorf("%s：得到 %q，要的是 %q", name, text, want)
		}
	}
	step("一開始就沒開的不算壞掉", "", "s1 localhost:1")
	step("一開始就沒開的不算壞掉", "", "s1 localhost:1")
	step("開好了也不用說", "")
	step("看到一次還不算", "", "s1 localhost:1", "s1 localhost:2")
	step("連續兩次才算", "s1 localhost:1 false", "s1 localhost:1")
	step("還是壞的", "", "s1 localhost:1")
	step("連得到了，但是 Caddy 還不送過去", "", "s1 localhost:1*")
	step("恢復了", "s1 localhost:1 true")
	step("只說一次", "")
	step("又壞掉也要連續兩次", "", "s1 localhost:1*", "s2 localhost:3*")
	step("兩個網域各說各的", "s1 localhost:1 false, s2 localhost:3 false", "s1 localhost:1", "s2 localhost:3*")
	w.look(map[string]map[string]caddy.Target{}, nil)
	step("目標拿掉過就忘記", "")
}
