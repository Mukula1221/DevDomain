package gate

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/host/registry"
)

// known 是認得 shop、但是伺服器沒有在跑。start 之後才有。
func known(t *testing.T, change func(*registry.Project)) (k *kit, start func()) {
	t.Helper()
	server := app(t, "127.0.0.1", nil)
	web := running("", "web", portOf(server.URL), 1, "127.0.0.1", 5173)
	k = open(t, 443, web)
	p := k.r.State().Projects[0].Project
	change(&p)
	if err := k.r.Save(p); err != nil { // 使用者改過的才會一直記住
		t.Fatal(err)
	}
	set := func(list ...registry.Running) {
		if err := k.r.Set(list, nil); err != nil {
			t.Error(err)
		}
	}
	set()
	return k, func() { set(web) }
}

var visit = []string{"Sec-Fetch-Dest", "document"}

func TestWake(t *testing.T) {
	k, start := known(t, func(p *registry.Project) { p.Wake = true })
	var pages, others atomic.Int32
	var waking atomic.Bool
	k.g.Wake = func(at registry.At, page bool) bool {
		if at.Project != k.id() || at.Copy != "" || at.Server != "web" {
			t.Errorf("問的是 %+v", at)
		}
		if page {
			pages.Add(1)
			waking.Store(true)
		} else {
			others.Add(1)
		}
		return waking.Load()
	}
	page := func(headers ...string) (int, string) {
		res, _ := send(t, "GET", k.data.URL, "shop.localhost", headers...)
		return res.StatusCode, res.Header.Get(PageHeader)
	}
	for name, headers := range map[string][]string{
		"網頁裡的程式在抓資料":     {"Sec-Fetch-Dest", "empty"},
		"WebSocket 重新連線": {"Sec-Fetch-Dest", "websocket", "Connection", "Upgrade", "Upgrade", "websocket"},
		"打字打到一半先載入":      {"Sec-Fetch-Dest", "document", "Sec-Purpose", "prefetch;prerender"},
		"curl":           nil,
	} {
		if code, at := page(headers...); code != http.StatusBadGateway || at != "stopped" {
			t.Errorf("%s不能啟動，得到 %d %s", name, code, at)
		}
	}
	if pages.Load() != 0 || others.Load() != 4 {
		t.Errorf("打開網頁 %d 次，其他 %d 次", pages.Load(), others.Load())
	}
	if code, at := page(visit...); code != http.StatusServiceUnavailable || at != "starting" || pages.Load() != 1 {
		t.Errorf("打開網頁要啟動，得到 %d %s", code, at)
	}

	// 還沒好的時候，提示頁來看要馬上回答，網頁裡的程式抓資料要等到好
	if code, at := page("Sec-Fetch-Dest", "empty", CheckHeader, "1"); code != http.StatusServiceUnavailable || at != "starting" {
		t.Errorf("提示頁來看，得到 %d %s", code, at)
	}
	time.AfterFunc(300*time.Millisecond, start)
	began := time.Now()
	res, text := send(t, "GET", k.data.URL+"/api", "shop.localhost", "Sec-Fetch-Dest", "empty")
	if res.StatusCode != 200 || !strings.HasPrefix(text, "GET /api ") || time.Since(began) < 200*time.Millisecond {
		t.Errorf("抓資料要等到伺服器好，得到 %d %s", res.StatusCode, text)
	}
}

func TestWakeWaitEnds(t *testing.T) {
	k, _ := known(t, func(p *registry.Project) { p.Wake = true })
	s := registry.DefaultSettings()
	s.WakeWait = "200ms"
	if err := k.r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	var waking atomic.Bool
	waking.Store(true)
	k.g.Wake = func(registry.At, bool) bool { return waking.Load() }
	if res, _ := send(t, "GET", k.data.URL, "shop.localhost"); res.Header.Get(PageHeader) != "starting" {
		t.Errorf("等太久要先回答，得到 %s", res.Header.Get(PageHeader))
	}
	s.WakeWait = "1m"
	if err := k.r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, func() {
		k.r.SetJobs([]registry.Job{{Project: k.id(), Server: "web", Failed: true, Lines: []string{"Error: 找不到 vite", "at main.js:1"}}})
		waking.Store(false)
	})
	res, text := send(t, "GET", k.data.URL, "shop.localhost") // 沒有啟動成功就不用等了
	if res.StatusCode != http.StatusBadGateway || res.Header.Get(PageHeader) != "failed" || res.Header.Get(DetailHeader) != "Error: 找不到 vite⏎at main.js:1" || !strings.Contains(text, "沒有啟動成功") {
		t.Errorf("得到 %d %v %s", res.StatusCode, res.Header, text)
	}
}

func TestUsed(t *testing.T) {
	server := app(t, "127.0.0.1", make(chan error, 1))
	k := open(t, 443, running("", "web", portOf(server.URL), 1, "127.0.0.1", 5173))
	at := registry.At{Project: k.id()}
	if last, busy := k.g.Used(at); !last.IsZero() || busy {
		t.Errorf("還沒有人用過，得到 %v %v", last, busy)
	}
	send(t, "GET", k.data.URL, "shop.localhost")
	once, busy := k.g.Used(at)
	if time.Since(once) > 5*time.Second || busy {
		t.Errorf("用完了，得到 %v %v", once, busy)
	}
	c := upgrade(t, k.data.Listener.Addr().String(), "shop.localhost")
	if _, busy := k.g.Used(at); !busy {
		t.Error("WebSocket 開著，就是還有人在用")
	}
	c.Close()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if last, busy := k.g.Used(at); !busy && last.After(once) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("關掉之後就沒有人用了")
		}
	}
	end := k.g.Using(portOf(server.URL)) // 直接連那個 port 的也算
	if _, busy := k.g.Used(at); !busy {
		t.Error("有人直接連那個 port")
	}
	end()
}

func TestConsole(t *testing.T) {
	server := app(t, "127.0.0.1", nil)
	k := open(t, 443, running("", "web", portOf(server.URL), 1, "127.0.0.1", 5173))
	var mu sync.Mutex
	var got []Said
	k.g.Console = func(at registry.At, said []Said) {
		if at != (registry.At{Project: k.id(), Server: "web"}) {
			t.Errorf("是 %+v 的", at)
		}
		mu.Lock()
		defer mu.Unlock()
		got = append(got, said...)
	}
	post := func(from, body string) int {
		req, _ := http.NewRequest("POST", k.data.URL+ConsolePath, strings.NewReader(body))
		req.Host = "shop.localhost"
		req.Header.Set("Sec-Fetch-Site", from)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	const one = `[{"kind":"error","text":"TypeError: x\n    at Cart (/src/Cart.tsx:12:18)","times":1}]`
	if code := post("same-origin", one); code != http.StatusForbidden {
		t.Errorf("沒有打開就不收，得到 %d", code)
	}
	p := k.r.State().Projects[0].Project
	p.Console = true
	if err := k.r.Save(p); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"cross-site", "same-site", "none", ""} {
		if code := post(from, one); code != http.StatusForbidden {
			t.Errorf("從 %q 來的不能收，得到 %d", from, code)
		}
	}
	if code := post("same-origin", "不是 JSON"); code != http.StatusBadRequest {
		t.Errorf("得到 %d", code)
	}
	if len(got) != 0 {
		t.Fatalf("這些都不能收：%v", got)
	}
	if code := post("same-origin", one); code != http.StatusNoContent || len(got) != 1 || got[0] != (Said{Uncaught, "TypeError: x\n    at Cart (/src/Cart.tsx:12:18)", 1}) {
		t.Errorf("得到 %d %+v", code, got)
	}
	got = nil
	long := strings.Repeat("字", longestSaid)
	list := `{"kind":"load","text":"/logo.png","times":3},{"kind":"別的","text":"x"},{"kind":"console","text":"  "},{"kind":"console","text":"` + long + `","times":1}`
	post("same-origin", "["+list+strings.Repeat(`,{"kind":"error","text":"a","times":1}`, 2*mostSaid)+"]")
	if len(got) != mostSaid-2 || got[0] != (Said{Load, "/logo.png", 3}) || len(got[1].Text) > longestSaid+len("…") || !strings.HasSuffix(got[1].Text, "字…") {
		t.Errorf("收到 %d 則：%.200v", len(got), got)
	}
}

func TestScriptForProject(t *testing.T) {
	server := app(t, "127.0.0.1", nil)
	k := open(t, 443, running("fix-cart", "web", portOf(server.URL), 1, "127.0.0.1", 5173))
	script := func() string {
		_, text := send(t, "GET", k.data.URL+ConnectPath, "shop.localhost")
		if strings.Contains(text, "__") {
			t.Errorf("還有沒換掉的：%s", text[strings.Index(text, "__"):][:40])
		}
		return text
	}
	if text := script(); strings.Contains(text, ConsolePath) || strings.Contains(text, "devdomain-badge") {
		t.Error("沒有打開就不要加")
	}
	p := k.r.State().Projects[0].Project
	p.Console, p.Badge = true, true
	if err := k.r.Save(p); err != nil {
		t.Fatal(err)
	}
	if text := script(); !strings.Contains(text, "'"+ConsolePath+"'") || !strings.Contains(text, `button.textContent = "fix-cart"`) {
		t.Error("打開了要加上去")
	}
	if a, b := colorOf("fix-cart"), colorOf("new-api"); a == b || colorOf("") != "#3d4457" || a != colorOf("fix-cart") {
		t.Errorf("每個分支的顏色要固定，而且不一樣：%s %s", a, b)
	}
}
