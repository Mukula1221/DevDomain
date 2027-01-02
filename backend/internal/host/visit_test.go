package host

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/testkit/freeport"
)

// open 用瀏覽器打開網頁，回傳是哪一種提示頁和內容。真的網頁沒有提示頁。
func (k *kit) open(host string, headers ...string) (page, text string) {
	k.t.Helper()
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(k.o.Port)+"/", nil)
	req.Host = host
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	b := make([]byte, 256)
	n, _ := res.Body.Read(b)
	return res.Header.Get(gate.PageHeader), strings.TrimSpace(string(b[:n]))
}

var visiting = []string{"Sec-Fetch-Dest", "document"}

func TestVisitStarts(t *testing.T) {
	k, _, _ := remembered(t)
	if page, _ := k.open("shop.localhost", visiting...); page != "stopped" {
		t.Errorf("沒有打開這個功能時照舊，得到 %q", page)
	}
	k.edit(func(p *registry.Project) { p.Wake = true })
	if page, _ := k.open("shop.localhost", "Sec-Fetch-Dest", "empty"); page != "stopped" {
		t.Errorf("在背景抓資料不能啟動，得到 %q", page)
	}
	if page, _ := k.open("shop.localhost", visiting...); page != "starting" {
		t.Fatalf("打開網頁要啟動，得到 %q", page)
	}
	if page, text := k.open("api.shop.localhost", "Sec-Fetch-Dest", "empty"); page != "" || text != "api /" { // 網頁好了、後端還沒好時要等
		t.Errorf("後端也要一起開，而且等到好，得到 %q %q", page, text)
	}
	k.until("兩個都開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })

	k.send("POST", "stop", map[string]any{"project": k.shop().ID, "copy": "main"})
	if page, _ := k.open("shop.localhost", "Sec-Fetch-Dest", "empty"); page != "stopped" || len(k.shop().Copies) != 0 {
		t.Errorf("停掉之後，舊的網頁在背景抓資料不能又打開，得到 %q", page)
	}
	if page, _ := k.open("shop-fix-cart.localhost", visiting...); page != "starting" { // 分支自己的網址
		t.Errorf("得到 %q", page)
	}
	k.until("分支開好", 10*time.Second, func() bool { return strings.Contains(k.states(), "fix-cart/web=running*") })
	if page, _ := k.open("shop-nope.localhost", visiting...); page != "starting" && page != "failed" {
		t.Errorf("沒有的分支，得到 %q", page)
	}
	k.until("說沒有這個分支", 5*time.Second, func() bool { page, _ := k.open("shop-nope.localhost", visiting...); return page == "failed" })
}

func TestVisitTriesOnce(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) {
		p.Wake = true
		p.Servers[0].Command, p.Servers[1].Command = "echo cannot find vite&& exit 3", "echo cannot compile&& exit 3"
	})
	k.open("shop.localhost", visiting...)
	k.until("說明失敗", 10*time.Second, func() bool { page, _ := k.open("shop.localhost", visiting...); return page == "failed" })
	k.until("兩個都失敗", 10*time.Second, func() bool { return len(k.shop().Failures) == 2 })
	runs := func() int {
		var log control.Log
		if err := control.Local(k.o).Call(t.Context(), "GET", "log?project="+k.shop().ID+"&server=web&copy=main", nil, &log); err != nil {
			t.Fatal(err)
		}
		return len(log.Runs)
	}
	before := runs()
	for range 5 {
		if page, _ := k.open("shop.localhost", visiting...); page != "failed" {
			t.Fatalf("失敗之後不能一直重試，得到 %q", page)
		}
	}
	if after := runs(); before != 1 || after != before {
		t.Errorf("啟動了 %d 次，再打開之後是 %d 次", before, after)
	}
}

// TestRest 直接呼叫檢查的那一段，不用真的等一分鐘。
func TestRest(t *testing.T) {
	root, main, _ := shop(t)
	o := control.Options{Dir: t.TempDir(), Only: root}
	r, err := registry.Open(o.Path("projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := registry.DefaultSettings()
	s.AskAfter = "0s"
	if err := r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Add(registry.Addition{Folder: filepath.Join(main, "web"), Command: self("web"), Port: freeport.Pick(t)}); err != nil {
		t.Fatal(err)
	}
	p := r.State().Projects[0].Project
	for _, bad := range []string{"30s", "25h", "久一點"} {
		p.Idle = bad
		if err := r.Save(p); err == nil {
			t.Errorf("%q 不能用", bad)
		}
	}
	p.Idle = "1m"
	if err := r.Save(p); err != nil {
		t.Fatal(err)
	}
	g := gate.New(r, httpsPort)
	defer g.Close()
	a := newAgent(t.Context(), o, r, g)
	defer a.runner.Close()
	if err := a.openEdge(); err != nil {
		t.Fatal(err)
	}
	defer a.edge.Close()
	list, err := r.Plan(p.ID, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	a.launch(list, chosen{}, false)
	jobs := func() []runner.Job { return a.runner.Jobs() }
	port := jobs()[0].Port
	for end := time.Now().Add(10 * time.Second); r.OnPort(port).Project == ""; time.Sleep(50 * time.Millisecond) {
		if err := a.refresh(); err != nil || time.Now().After(end) {
			t.Fatalf("認不出伺服器：%v", err)
		}
	}
	later := time.Now().Add(2 * time.Minute)
	a.rest(time.Now().Add(30 * time.Second))
	end := g.Using(port)
	a.rest(later)
	time.Sleep(200 * time.Millisecond)
	if n := len(jobs()); n != 1 {
		t.Fatalf("時間還沒到，或還有人在用，都不能停，剩 %d 個", n)
	}
	log := jobs()[0].Log
	end()
	a.rest(later)
	for end := time.Now().Add(10 * time.Second); len(jobs()) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("太久沒有人用要停掉")
		}
	}
	if left := a.memory.data.Servers; len(left) != 0 {
		t.Errorf("閒置停掉的下次不用恢復，得到 %+v", left)
	}
	run := runner.Runs(log)[0]
	if c, err := a.runner.Read(log, run.ID, 0, 64<<10); err != nil || !strings.Contains(c.Text, "閒置 1 分鐘，已自動停止") {
		t.Errorf("log 要說是為什麼停的：%s %v", c.Text, err)
	}
}

func TestConsoleGoesToLog(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Console = true })
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "copy": "main"})
	k.until("開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	body := `[{"kind":"error","text":"TypeError: x\u001b[31m\n    at Cart (/src/Cart.tsx:12:18)","times":1},{"kind":"load","text":"/logo.png","times":3}]`
	req, _ := http.NewRequest("POST", "http://127.0.0.1:"+strconv.Itoa(k.o.Port)+gate.ConsolePath, strings.NewReader(body))
	req.Host = "shop.localhost"
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusNoContent {
		t.Fatalf("%v %v", res, err)
	}
	read := func(server string) string {
		var log control.Log
		if err := control.Local(k.o).Call(t.Context(), "GET", "log?project="+k.shop().ID+"&server="+server+"&copy=main", nil, &log); err != nil {
			t.Fatal(err)
		}
		return log.Text
	}
	if got := read("web"); !strings.Contains(got, "[瀏覽器] TypeError: x\n    at Cart (/src/Cart.tsx:12:18)\n[瀏覽器] 載入失敗：/logo.png（重複 3 次）\n") {
		t.Errorf("log 是：%s", got)
	}
	if strings.Contains(read("api"), "瀏覽器") {
		t.Error("只寫進那個網頁的伺服器")
	}
}

// 打開還在等前一步的網域，要看得出在等誰。
func TestVisitWhileWaiting(t *testing.T) {
	k, ids := site(t)
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = "echo cannot connect&& exit 3" })
	g := k.group("網站", steps(ids["auth"], map[string]int{".": 1}), steps(ids["shop"], map[string]int{"api": 2, "web": 3}))
	k.change("shop", func(p *registry.Project) { p.Wake, p.Group = true, g })
	detail := func() (page, text string) {
		req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(k.o.Port)+"/", nil)
		req.Host = "shop.localhost"
		req.Header.Set("Sec-Fetch-Dest", "document")
		req.Header.Set("Accept-Language", "zh-TW")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Header.Get(gate.PageHeader), res.Header.Get(gate.DetailHeader)
	}
	if page, _ := detail(); page != "starting" {
		t.Fatalf("打開網址會照順序啟動，得到 %q", page)
	}
	k.until("說 auth 失敗", 10*time.Second, func() bool {
		page, text := detail()
		return page == "starting" && text == "auth 啟動失敗，等待重試"
	})
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = gated("auth", filepath.Join(t.TempDir(), "never")) })
	k.send("POST", "start", map[string]any{"project": ids["auth"], "servers": []string{"."}})
	k.until("說在等誰", 10*time.Second, func() bool { _, text := detail(); return text == "等待 auth、api 就緒" })
}
