package host

import (
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/lang"
)

var took = regexp.MustCompile(`耗時 \d+\.\d 秒`)

// happened 是 after 之後記下來的事，一件一行：種類、是誰做的、做了什麼。
func (k *kit) happened(after int64) (lines []string, next int64) {
	k.t.Helper()
	var got control.Events
	if err := control.Local(k.o).Call(k.t.Context(), http.MethodGet, "events?after="+lang.T("{n}", after).String(), nil, &got); err != nil {
		k.t.Fatal(err)
	}
	for _, e := range got.Entries {
		if k.unseen != "" && e.By == k.unseen {
			continue
		}
		bad := ""
		if e.Bad {
			bad = "!"
		}
		lines = append(lines, bad+strings.Join(strings.Fields(e.Kind+" "+e.By+" "+took.ReplaceAllString(e.Text, "耗時 N 秒")), " "))
	}
	return lines, got.Next
}

func (k *kit) wantHappened(after int64, want ...string) (next int64) {
	k.t.Helper()
	got, next := k.happened(after)
	if !slices.Equal(got, want) {
		k.t.Errorf("記下來的是\n%s\n要的是\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	return next
}

// as 用某個身分送出請求，跟管理程式轉達的一樣。
func (k *kit) as(by, method, path string, body any) {
	k.t.Helper()
	if err := control.Local(k.o).Call(events.With(k.t.Context(), by), method, path, body, nil); err != nil {
		k.t.Fatalf("%s %s：%v", method, path, err)
	}
}

func TestServerEvents(t *testing.T) {
	k, _, _ := remembered(t)
	k.unseen = events.Outside // remembered 在外面開過又停掉的那兩個，機器忙的時候才會記到，也可能晚幾秒
	p := k.shop()
	_, at := k.happened(0)
	web := map[string]any{"project": p.ID, "copy": "main", "servers": []string{"web"}}
	running := func() bool { return k.states() == "main/web=running*" }

	k.as(events.Web, "POST", "start", web)
	k.until("開好", 10*time.Second, running)
	at = k.wantHappened(at, "start web 啟動 shop 的 web", "ready shop 的 web 已就緒，耗時 N 秒")
	k.as(events.AI("claude-code"), "POST", "restart", web)
	k.until("重新啟動", 10*time.Second, running)
	at = k.wantHappened(at, "restart ai:claude-code 重新啟動 shop 的 web", "ready shop 的 web 已就緒，耗時 N 秒")

	if err := scan.Kill(k.pid("web")); err != nil {
		t.Fatal(err)
	}
	k.until("發現它自己停掉", 10*time.Second, func() bool { return len(k.shop().Failures) == 1 })
	lines, next := k.happened(at)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "!crash shop 的 web 異常停止（結束代碼") {
		t.Errorf("得到 %v", lines)
	}
	at = next

	k.as(events.Tray, "POST", "start", web)
	k.until("再開一次", 10*time.Second, running)
	k.as(events.Command, "POST", "stop", map[string]any{"all": true})
	at = k.wantHappened(at, "start tray 啟動 shop 的 web", "ready shop 的 web 已就緒，耗時 N 秒", "stop command 停止 shop 的 web")

	k.edit(func(p *registry.Project) { p.Servers[1].Command = "echo cannot compile&& exit 3" })
	at = k.wantHappened(at, "change 修改專案 shop")
	k.as(events.Web, "POST", "start", map[string]any{"project": p.ID, "copy": "main", "servers": []string{"api"}})
	k.until("說明失敗", 10*time.Second, func() bool { return len(k.shop().Failures) == 1 })
	at = k.wantHappened(at, "start web 啟動 shop 的 api", "!fail shop 的 api 啟動失敗（結束代碼 3）")
	failed := k.lastEvent()
	if failed.Server != "api" || !strings.HasSuffix(failed.Run, "_main") {
		t.Errorf("要記是哪個伺服器的哪一次，得到 %q %q", failed.Server, failed.Run)
	}
	k.lookBack(p.ID, failed)
	k.edit(func(p *registry.Project) { p.Servers[0].Command = "npm run dev" })
	k.as(events.Web, "POST", "start", web)
	lines, _ = k.happened(at)
	if len(lines) != 2 || !strings.HasPrefix(lines[1], "!fail web shop 的 web 啟動失敗：") || !strings.Contains(lines[1], "npm install") {
		t.Errorf("還沒執行就知道會失敗的，要說原因：%v", lines)
	}
}

// lastEvent 是最後一件事。
func (k *kit) lastEvent() events.Entry {
	k.t.Helper()
	var got control.Events
	if err := control.Local(k.o).Call(k.t.Context(), http.MethodGet, "events?after=0", nil, &got); err != nil || len(got.Entries) == 0 {
		k.t.Fatal(err)
	}
	return got.Entries[len(got.Entries)-1]
}

// lookBack 從事件找得到那一次的 log，只知道時間也可以。清掉了要說。
func (k *kit) lookBack(project string, e events.Entry) {
	k.t.Helper()
	var log control.Log
	q := url.Values{"project": {project}, "server": {e.Server}, "run": {e.Run}}
	if err := k.ask("GET", "log?"+q.Encode(), nil, &log); err != nil || log.Gone || log.Run != e.Run || !strings.Contains(log.Text, "cannot compile") {
		k.t.Errorf("那一次的 log 是 %+v %v", log, err)
	}
	q.Set("run", "20200101-000000.000_main")
	if err := k.ask("GET", "log?"+q.Encode(), nil, &log); err != nil || !log.Gone || len(log.Runs) == 0 {
		k.t.Errorf("清掉的要說，也要列出其他次：%+v %v", log, err)
	}
	for at, want := range map[time.Time]string{e.At: e.Run, e.At.Add(-time.Hour): ""} {
		var got control.LogAt
		if err := k.ask("GET", "log/at?"+url.Values{"project": {project}, "at": {at.Format(time.RFC3339Nano)}}.Encode(), nil, &got); err != nil || got.Run != want {
			k.t.Errorf("%v 那時候是 %q，得到 %+v %v", at, want, got, err)
		}
	}
}

func TestProjectEvents(t *testing.T) {
	k, _, _ := remembered(t)
	p := k.shop()
	_, at := k.happened(0)
	for _, copy := range []string{"main", "fix-cart"} {
		k.send("POST", "start", map[string]any{"project": p.ID, "copy": copy, "servers": []string{"web"}})
	}
	_, at = k.happened(at)
	k.as(events.Web, "POST", "use", map[string]string{"project": p.ID, "copy": "fix-cart"})
	k.as(events.Web, "POST", "use", map[string]string{"project": p.ID, "copy": "fix-cart"}) // 本來就是，不用再記
	k.edit(func(p *registry.Project) { p.Off = true })
	k.edit(func(p *registry.Project) { p.Off = false })
	k.as(events.Web, "PUT", "settings", map[string]string{"rememberAfter": "0s", "checkEvery": "200ms", "askAfter": "0s"})
	k.as(events.Command, "POST", "stop", map[string]any{"all": true})
	lines, next := k.happened(at)
	lines = slices.DeleteFunc(lines, func(s string) bool { return strings.HasPrefix(s, "ready") }) // 什麼時候好不一定
	slices.Sort(lines[4:])
	if got, want := strings.Join(lines, "\n"), "switch web shop 改用 fix-cart\npause 暫停專案 shop\nresume 恢復專案 shop\nsettings web 修改自動偵測的設定\nstop command 停止 shop 的 web\nstop command 停止 shop 的 web（fix-cart）"; got != want {
		t.Errorf("得到\n%s\n要的是\n%s", got, want)
	}
	k.as(events.Web, "DELETE", "project/"+p.ID+"?server=api", nil)
	k.as(events.Web, "DELETE", "project/"+p.ID, nil)
	next = k.wantHappened(next, "remove web 移除 shop 的 api", "remove web 移除專案 shop")

	k.as(events.Web, "DELETE", "events", nil)
	k.wantHappened(0, "clear web 清除以前的事件")
	k.wantHappened(next, "clear web 清除以前的事件") // 正在看的人接得下去
}

// 停掉在別的地方開的，也要記是誰停的，而且只記一次。
func TestStopOutsideEvents(t *testing.T) {
	k, main, _ := remembered(t)
	p := k.shop()
	time.Sleep(6 * time.Second) // remembered 開過的要先算完停掉了
	_, at := k.happened(0)
	launch(t, "http", filepath.Join(main, "api"), "studio")
	k.until("後端出現", 5*time.Second, func() bool { return k.states() == "main/api=running" })
	k.until("記下來", 5*time.Second, func() bool { lines, _ := k.happened(at); return len(lines) == 1 })
	k.as(events.Web, "POST", "stop", map[string]any{"project": p.ID, "copy": "main"})
	time.Sleep(6 * time.Second)
	k.wantHappened(at, "start outside shop 的 api 已在其他地方啟動", "stop web 停止 shop 的 api")
}

// book 是只有比對的部分，時間自己給。
type book struct {
	*diary
	t   *testing.T
	reg *registry.Registry
	now time.Time
	at  int64
}

func openBook(t *testing.T) *book {
	t.Helper()
	o := control.Options{Dir: t.TempDir()}
	reg, err := registry.Open(o.Path("projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := &book{newDiary(o, reg), t, reg, time.Now(), 0}
	b.began = b.now
	return b
}

func server(name, copy string, pid int) registry.Running {
	return registry.Running{Process: scan.Process{PID: pid, Started: int64(pid)}, Place: project.Place{Main: filepath.Join(filepath.FromSlash("/work"), "shop"), Copy: copy, Server: name}, Port: 3000 + pid, Addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}}
}

// after 過了多久，這時候在跑的是 list。
func (b *book) after(d time.Duration, list ...registry.Running) {
	b.t.Helper()
	b.now = b.now.Add(d)
	if err := b.reg.Set(list, nil); err != nil {
		b.t.Fatal(err)
	}
	b.look(b.now)
}

func (b *book) want(want ...string) {
	b.t.Helper()
	list, err := b.log.Read(b.at, 100, false)
	if err != nil {
		b.t.Fatal(err)
	}
	var got []string
	for _, e := range list {
		got, b.at = append(got, strings.TrimSpace(e.By+" "+e.Say.String())), e.N
	}
	if !slices.Equal(got, want) {
		b.t.Errorf("記下來的是 %q，要的是 %q", got, want)
	}
}

func TestOutsideServers(t *testing.T) {
	b := openBook(t)
	s := registry.DefaultSettings()
	s.RememberAfter = "0s" // 讓專案馬上留下來，這裡只看 server
	if err := b.reg.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	api := server("api", "", 1)
	b.after(time.Second, api)
	b.after(20*time.Second, api)
	b.want() // 背景程式剛開起來時就在的

	s.RememberAfter = "10s"
	if err := b.reg.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	b.after(time.Second)
	b.after(3*time.Second, server("api", "", 2))
	b.after(20*time.Second, server("api", "", 2))
	b.want() // 存檔就自動重開
	b.after(time.Second)
	b.after(6 * time.Second)
	b.want("outside shop 已停止")

	b.after(time.Minute, server("api", "", 3))
	b.after(4*time.Second, server("api", "", 3))
	b.after(time.Second)
	b.after(10 * time.Second)
	b.want() // 只開一下的不用記

	b.after(time.Minute, server("api", "fix-cart", 4))
	b.after(11*time.Second, server("api", "fix-cart", 4))
	b.want("outside shop（fix-cart）已在其他地方啟動")
	given := server("api", "fix-cart", 5)
	given.Given = true
	b.after(time.Minute, given)
	b.after(11*time.Second, given)
	b.want("outside shop（fix-cart）已停止", "command 使用 devdomain run 啟動 shop（fix-cart）")
}

func TestProjectsFoundAndSwitchedBack(t *testing.T) {
	b := openBook(t)
	settings := func(remember, keep string) {
		t.Helper()
		s := registry.DefaultSettings()
		s.RememberAfter, s.KeepChoice = remember, keep
		if err := b.reg.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
	}
	settings("10m", "10m")
	b.after(time.Minute) // 已經開著一陣子了
	main, branch := server("web", "", 1), server("web", "fix-cart", 2)
	b.after(time.Second, main, branch)
	b.want() // 可能只是跑一下測試
	settings("0s", "10m")
	b.after(time.Second, main, branch)
	b.want("偵測到專案 shop", "outside shop 已在其他地方啟動", "outside shop（fix-cart）已在其他地方啟動")

	list, _, _ := b.reg.Glance()
	if err := b.reg.Use(list[0].ID, "fix-cart"); err != nil {
		t.Fatal(err)
	}
	b.seen(list[0].ID)
	b.after(time.Second, main, branch)
	b.after(10*time.Second, main)
	b.want("outside shop（fix-cart）已停止") // 可能馬上又會開，還記得選的是哪一份
	settings("0s", "0s")
	b.after(time.Second, main)
	b.want("shop 改用主資料夾")
}
