package host

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
)

// self 是啟動測試用 server 的指令。server 開在 PORT 指定的 port。
func self(label string) string {
	if runtime.GOOS == "windows" {
		return `set HOST_HELPER=given&& set HOST_LABEL=` + label + `&& "` + os.Args[0] + `"`
	}
	return "HOST_HELPER=given HOST_LABEL=" + label + " '" + os.Args[0] + "'"
}

// gated 跟 self 一樣，但是有 gate 這個檔案之後才會開好。
func gated(label, gate string) string {
	if runtime.GOOS == "windows" {
		return `set HOST_GATE=` + gate + `&& ` + self(label)
	}
	return "HOST_GATE='" + gate + "' " + self(label)
}

// usualPort 挑一個當成平常的 port。避開系統臨時分配的範圍，不然會被測試自己的連線借走。
func usualPort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port := 20000 + rand.IntN(10000)
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			l.Close()
			return port
		}
	}
	t.Fatal("找不到空的 port")
	return 0
}

// remembered 讓 DevDomain 先認得 shop 這個專案，前端和後端都填好啟動指令。
func remembered(t *testing.T) (k *kit, main, branch string) {
	t.Helper()
	root, main, branch := shop(t)
	k = serve(t, root)
	k.send("PUT", "settings", map[string]string{"rememberAfter": "0s", "checkEvery": "200ms", "askAfter": "0s"})
	web, api := launch(t, "http", filepath.Join(main, "web"), "once"), launch(t, "http", filepath.Join(main, "api"), "once")
	k.until("認出兩個 server", 5*time.Second, func() bool { p := k.state().Projects; return len(p) == 1 && len(p[0].Servers) == 2 })
	web.kill()
	api.kill()
	k.until("停止", 5*time.Second, func() bool { return len(k.state().Projects[0].Copies) == 0 })
	k.edit(func(p *registry.Project) {
		p.Servers[0].Port, p.Servers[0].Command = usualPort(t), self("web")
		p.Servers[1].Port, p.Servers[1].Command = usualPort(t), self("api")
	})
	return k, main, branch
}

func (k *kit) send(method, path string, body any) {
	k.t.Helper()
	if err := control.Local(k.o).Call(k.t.Context(), method, path, body, nil); err != nil {
		k.t.Fatalf("%s %s：%v", method, path, err)
	}
}

func (k *kit) ask(method, path string, body, into any) error {
	return control.Local(k.o).Call(k.t.Context(), method, path, body, into)
}

// serverLog 是主資料夾的某個伺服器最近一次的 log。
func (k *kit) serverLog(project, server string) string {
	k.t.Helper()
	var log control.Log
	if err := k.ask("GET", "log?project="+project+"&server="+server+"&copy=main", nil, &log); err != nil {
		k.t.Fatal(err)
	}
	return log.Text
}

func (k *kit) shop() registry.ProjectState { k.t.Helper(); return k.state().Projects[0] }

func (k *kit) edit(change func(*registry.Project)) {
	k.t.Helper()
	p := k.shop().Project
	change(&p)
	k.send("PUT", "project", p)
}

// states 是目前每一份的每個 server 的狀態，例如 main/web=running。
func (k *kit) states() string {
	k.t.Helper()
	var out []string
	for _, c := range k.shop().Copies {
		for _, s := range c.Servers {
			who := ""
			if s.Ours {
				who = "*"
			}
			out = append(out, c.Key+"/"+s.Path+"="+s.State+who)
		}
	}
	return strings.Join(out, " ")
}

func (k *kit) usual(port int) string {
	res, err := (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Get("http://127.0.0.1:" + strconv.Itoa(port) + "/")
	if err != nil {
		return "連不到"
	}
	defer res.Body.Close()
	b := make([]byte, 64)
	n, _ := res.Body.Read(b)
	return strings.TrimSpace(string(b[:n]))
}

func TestLaunch(t *testing.T) {
	k, _, _ := remembered(t)
	p := k.shop()
	k.send("POST", "start", map[string]any{"project": p.ID, "copy": "main"})
	if got := k.states(); got != "main/web=starting* main/api=starting*" {
		t.Errorf("剛啟動時的狀態是 %s", got)
	}
	k.until("兩個都開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	if a, b := k.get("shop.localhost", "/"), k.get("api.shop.localhost", "/"); a != "web /" || b != "api /" {
		t.Errorf("網域接到 %q 和 %q", a, b)
	}
	if a, b := k.usual(p.Servers[0].Port), k.usual(p.Servers[1].Port); a != "web /" || b != "api /" {
		t.Errorf("平常的 port 接到 %q 和 %q", a, b)
	}
	if err := control.Local(k.o).Call(t.Context(), "POST", "start", map[string]any{"project": p.ID, "copy": "main"}, nil); err == nil {
		t.Error("都在跑了還能啟動")
	}

	var log control.Log
	if err := control.Local(k.o).Call(t.Context(), "GET", "log?project="+p.ID+"&server=web&copy=main", nil, &log); err != nil {
		t.Fatal(err)
	}
	if len(log.Runs) != 1 || !log.Runs[0].Active || log.Runs[0].Copy != "main" || log.Runs[0].Title != "主資料夾" || log.Run != log.Runs[0].ID || !strings.Contains(log.Text, "執行 ") || log.Next == 0 {
		t.Errorf("log 不對：%+v", log)
	}
	var more control.Log
	if err := control.Local(k.o).Call(t.Context(), "GET", fmt.Sprintf("log?project=%s&server=web&run=%s&after=%d", p.ID, log.Run, log.Next), nil, &more); err != nil || more.Text != "" || more.From != log.Next {
		t.Errorf("接著讀不能重複給：%+v %v", more, err)
	}

	old := k.pid("web")
	k.send("POST", "restart", map[string]any{"project": p.ID, "copy": "main", "servers": []string{"web"}})
	k.until("重新啟動", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	if now := k.pid("web"); now == old || now == 0 {
		t.Errorf("前端沒有真的重開：%d → %d", old, now)
	}

	k.send("POST", "stop", map[string]any{"project": p.ID, "copy": "main"})
	if got := k.states(); got != "" || k.usual(p.Servers[0].Port) != "連不到" {
		t.Errorf("停止之後還有 %q，平常的 port 是 %q", got, k.usual(p.Servers[0].Port))
	}
	if f := k.shop().Failures; len(f) != 0 {
		t.Errorf("自己停的不能算失敗：%+v", f)
	}
	if err := control.Local(k.o).Call(t.Context(), "POST", "restart", map[string]any{"project": p.ID, "copy": "main"}, nil); err == nil {
		t.Error("沒有在跑的不能重新啟動")
	}
	if err := control.Local(k.o).Call(t.Context(), "GET", "log?project="+p.ID+"&server=web&copy=main", nil, &log); err != nil || len(log.Runs) != 2 || log.Runs[0].Active {
		t.Errorf("停掉之後 log 還要在：%+v %v", log.Runs, err)
	}
	k.send("DELETE", "project/"+p.ID+"?server=api", nil)
	if s := k.shop().Servers; len(s) != 1 || s[0].Path != "web" {
		t.Errorf("只能移除那一個，還有 %+v", s)
	}
	if left, _ := filepath.Glob(filepath.Join(k.o.Dir, "logs", "*", "*")); len(left) != 1 || !strings.HasPrefix(filepath.Base(left[0]), "web-") {
		t.Errorf("只能刪掉那一個的 log，還有 %v", left)
	}
	k.send("DELETE", "project/"+p.ID, nil)
	if left, _ := os.ReadDir(filepath.Join(k.o.Dir, "logs")); len(left) != 0 {
		t.Errorf("移除專案時 log 要一起刪掉，還有 %v", left)
	}
}

// pid 從 server 開的 port 找出是哪個程式。
func (k *kit) pid(server string) int {
	k.t.Helper()
	sockets, err := scan.Sockets()
	if err != nil {
		k.t.Fatal(err)
	}
	label := map[string]string{"web": "shop.localhost", "api": "api.shop.localhost"}[server]
	port, _ := strconv.Atoi(k.get(label, "/port"))
	for _, s := range sockets {
		if int(s.Addr.Port()) == port {
			return s.PID
		}
	}
	return 0
}

func TestGivenPortWins(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) {
		set := "HOST_HELPER=many HOST_LABEL=real EXTRA_PORT=" + strconv.Itoa(usualPort(t)) + " '" + os.Args[0] + "'"
		if runtime.GOOS == "windows" {
			set = "set HOST_HELPER=many&& set HOST_LABEL=real&& set EXTRA_PORT=" + strconv.Itoa(usualPort(t)) + `&& "` + os.Args[0] + `"`
		}
		p.Servers[0].Command = set
	})
	p := k.shop()
	k.send("POST", "start", map[string]any{"project": p.ID, "servers": []string{"web"}})
	k.until("真正的 server", 10*time.Second, func() bool { return k.get("shop.localhost", "/") == "real /" })
	if got := k.shop().Copies[0].Servers[0].Ports; !slices.Equal(got, []int{p.Servers[0].Port}) || k.usual(p.Servers[0].Port) != "real /" {
		t.Errorf("只能算給的 port 那一個，畫面上是 %v", got)
	}
}

func TestLaunchMissing(t *testing.T) {
	k, main, _ := remembered(t)
	own := launch(t, "http", filepath.Join(main, "api"), "studio") // 像是用 Visual Studio 開的
	k.until("後端出現", 5*time.Second, func() bool { return k.states() == "main/api=running" })
	p := k.shop()
	k.send("POST", "start", map[string]any{"project": p.ID, "copy": "main"})
	k.until("前端開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running" })
	k.send("POST", "stop", map[string]any{"project": p.ID, "copy": "main", "ours": true})
	if got := k.states(); got != "main/api=running" || k.get("api.shop.localhost", "/") != "studio /" {
		t.Errorf("不能動到自己開的後端：%s", got)
	}
	if !alive(own.pid) {
		t.Error("自己開的後端被停掉了")
	}
}

func TestLaunchBranch(t *testing.T) {
	k, main, _ := remembered(t)
	launch(t, "http", filepath.Join(main, "web"), "studio")
	k.until("主資料夾出現", 5*time.Second, func() bool { return k.get("shop.localhost", "/") == "studio /" })
	p := k.shop()
	k.send("POST", "start", map[string]any{"project": p.ID, "copy": "fix-cart", "use": true})
	if now := k.shop().Now; now != "fix-cart" {
		t.Errorf("要先選起來，現在用 %s", now)
	}
	k.until("切過去", 10*time.Second, func() bool { return k.get("shop.localhost", "/") == "web /" })
	if a, b := k.get("shop-main.localhost", "/"), k.usual(p.Servers[0].Port); a != "studio /" || b != "web /" {
		t.Errorf("主資料夾的網址是 %q，平常的 port 是 %q", a, b)
	}
}

func TestLaunchFails(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Servers[1].Command = "echo cannot compile&& exit 3" })
	p := k.shop()
	k.send("POST", "start", map[string]any{"project": p.ID, "copy": "main"})
	k.until("說明失敗", 10*time.Second, func() bool { return len(k.shop().Failures) == 1 && k.states() == "main/web=running*" })
	f := k.shop().Failures[0]
	if f.Path != "api" || f.Copy != "main" || f.Code != 3 || f.Ran || !slices.Contains(f.Lines, "cannot compile") {
		t.Errorf("失敗的說明不對：%+v", f)
	}
	k.send("DELETE", "failure/"+f.Job, nil)
	if n := len(k.shop().Failures); n != 0 {
		t.Errorf("關掉之後還有 %d 個", n)
	}
}

func TestLaunchNeedsPackages(t *testing.T) {
	k, main, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Servers[0].Command = "npm run dev" })
	p := k.shop()
	k.send("POST", "start", map[string]any{"project": p.ID, "servers": []string{"web"}})
	if f := k.shop().Failures; len(f) != 1 || !strings.Contains(f[0].Lines[0], "npm install") || !strings.Contains(f[0].Lines[0], filepath.Join(main, "web")) {
		t.Errorf("要說明在哪裡執行什麼：%+v", f)
	}
}

// 專案要的版本這台電腦沒有時，直接說缺什麼。
func TestLaunchNeedsVersion(t *testing.T) {
	k, main, _ := remembered(t)
	if err := os.WriteFile(filepath.Join(main, "api", ".nvmrc"), []byte("1.2.3"), 0o644); err != nil {
		t.Fatal(err)
	}
	k.edit(func(p *registry.Project) { p.Servers[1].Command = "node server.mjs" })
	p := k.shop()
	k.send("POST", "start", map[string]any{"project": p.ID, "copy": "main"})
	k.until("另一個照樣開起來", 10*time.Second, func() bool { return k.states() == "main/web=running*" })
	if f := k.shop().Failures; len(f) != 1 || f[0].Path != "api" || f[0].Log || !strings.Contains(f[0].Lines[0], "要 Node 1.2.3（.nvmrc）") {
		t.Errorf("要說明缺什麼：%+v", f)
	}
}

func TestLaunchWithVariables(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) {
		p.Servers[0].Command = strings.Replace(self("web"), "HOST_LABEL=web", "HOST_LABEL="+map[bool]string{true: "%SHOP_NAME%", false: "$SHOP_NAME"}[runtime.GOOS == "windows"], 1)
		p.Servers[0].Env = "SHOP_NAME=mine"
	})
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "servers": []string{"web"}})
	k.until("用到自己填的環境變數", 10*time.Second, func() bool { return k.get("shop.localhost", "/") == "mine /" })
}

func TestQuitStopsServers(t *testing.T) {
	k, main, _ := remembered(t)
	own := launch(t, "http", filepath.Join(main, "api"), "studio")
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "servers": []string{"web"}})
	k.until("都開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running" })
	ours := k.pid("web")
	if err := Stop(k.o); err != nil {
		t.Fatal(err)
	}
	if alive(ours) || ours == 0 {
		t.Errorf("從 DevDomain 啟動的 %d 沒有一起停", ours)
	}
	if !alive(own.pid) {
		t.Error("自己開的不能停")
	}
}

func TestAttach(t *testing.T) {
	k, main, _ := remembered(t)
	usual := k.shop().Servers[0].Port
	attach := func(pid int, folder, as string, port int) (control.Attached, error) {
		var out control.Attached
		err := control.Local(k.o).Call(t.Context(), "POST", "attach", map[string]any{"pid": pid, "folder": folder, "project": as, "port": port}, &out)
		return out, err
	}
	got, err := attach(os.Getpid(), filepath.Join(main, "web"), "", 0)
	if err != nil || got.Port == 0 || got.Usual != usual || got.Domain != "shop.localhost" {
		t.Fatalf("接上專案得到 %+v %v", got, err)
	}
	t.Setenv("PORT", strconv.Itoa(got.Port))
	c := launch(t, "given", filepath.Join(main, "web"), "terminal") // 底下開的程式就算
	k.until("固定 port 也會通", 10*time.Second, func() bool { return k.usual(usual) == "terminal /" })
	if got := k.states(); got != "main/web=running" {
		t.Errorf("在自己終端機開的，看不到 log，狀態是 %s", got)
	}
	if again, err := attach(os.Getpid(), filepath.Join(main, "web"), "", got.Port); err != nil || again.Port != got.Port {
		t.Errorf("再接一次要用同一個 port：%+v %v", again, err)
	}
	c.kill()

	outside := t.TempDir() // 沒有在 git 裡
	if _, err := attach(os.Getpid(), outside, "", 0); err == nil || !strings.Contains(err.Error(), "--as") {
		t.Errorf("認不出專案時要說明怎麼指定：%v", err)
	}
	if _, err := attach(os.Getpid(), outside, "nope", 0); err == nil || !strings.Contains(err.Error(), "shop") {
		t.Errorf("找不到專案時要列出有哪些：%v", err)
	}
	if got, err := attach(os.Getpid(), outside, "api.shop", 0); err != nil || got.Usual != k.shop().Servers[1].Port {
		t.Errorf("指定專案的後端得到 %+v %v", got, err)
	}
}

// 存檔就自動重開的後端，每次都是新的程式。也要等的話，網域每次都會多斷幾秒。
func TestUsualPortIsAskedRightAway(t *testing.T) {
	k, main, _ := remembered(t)
	k.send("PUT", "settings", map[string]string{"rememberAfter": "0s", "checkEvery": "200ms", "askAfter": "1m"})
	t.Setenv("PORT", strconv.Itoa(k.shop().Servers[1].Port))
	launch(t, "given", filepath.Join(main, "api"), "back")
	k.until("後端出現", 5*time.Second, func() bool { return k.states() == "main/api=running" })
}

func TestLaunchedIsAskedRightAway(t *testing.T) {
	k, _, _ := remembered(t)
	k.send("PUT", "settings", map[string]string{"rememberAfter": "0s", "checkEvery": "200ms", "askAfter": "1m"})
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "servers": []string{"web"}})
	k.until("前端開好", 10*time.Second, func() bool { return k.states() == "main/web=running*" })
}

func TestAttachLate(t *testing.T) {
	k, main, _ := remembered(t)
	usual := k.shop().Servers[0].Port
	launch(t, "http", filepath.Join(main, "web"), "terminal") // devdomain run 還開著時，devdomain-host 重開過
	k.until("先看到 server", 5*time.Second, func() bool { return k.states() == "main/web=running" })
	if got := k.usual(usual); got != "連不到" {
		t.Fatalf("自己開在別的 port 的，不能佔住平常的 port：%q", got)
	}
	k.send("POST", "attach", map[string]any{"pid": os.Getpid(), "folder": filepath.Join(main, "web"), "port": 1})
	k.until("固定 port 接回來", 5*time.Second, func() bool { return k.usual(usual) == "terminal /" })
}

func TestFailRightAway(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Servers[0].Command, p.Servers[1].Command = "exit 1", "exit 1" })
	id := k.shop().ID
	for range 10 {
		k.send("POST", "start", map[string]any{"project": id})
		k.until("兩個都說明失敗", 5*time.Second, func() bool { p := k.shop(); return len(p.Failures) == 2 && len(p.Copies) == 0 })
	}
}

func TestGivenPortAvoidsUsual(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	seen := 0
	port, err := findPort(func(int) bool { seen++; return seen < 4 })
	if err != nil || port == 0 || seen != 4 {
		t.Errorf("有人要用的 port 要跳過：%d %d %v", port, seen, err)
	}
}

// 啟動 shop 時，設定好的 search 也要一起開。
func TestLaunchTogether(t *testing.T) {
	root, main, _ := shop(t)
	search := filepath.Join(root, "search")
	for file, body := range map[string]string{".git/HEAD": "ref: refs/heads/main\n", "web/package.json": "{}"} {
		path := filepath.Join(search, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	k := serve(t, root)
	k.send("PUT", "settings", map[string]string{"rememberAfter": "0s", "checkEvery": "200ms", "askAfter": "0s"})
	for _, c := range []child{launch(t, "http", filepath.Join(main, "web"), "a"), launch(t, "http", filepath.Join(search, "web"), "b")} {
		defer c.kill()
	}
	project := func(name string) registry.ProjectState {
		for _, p := range k.state().Projects {
			if p.Name == name {
				return p
			}
		}
		return registry.ProjectState{}
	}
	k.until("認出兩個專案", 5*time.Second, func() bool { return project("shop").ID != "" && project("search").ID != "" })
	for _, name := range []string{"shop", "search"} {
		k.send("POST", "stop", map[string]any{"project": project(name).ID})
	}
	k.until("都停掉", 5*time.Second, func() bool { return len(project("shop").Copies)+len(project("search").Copies) == 0 })
	set := func(name string, change func(*registry.Project)) {
		p := project(name).Project
		change(&p)
		k.send("PUT", "project", p)
	}
	set("shop", func(p *registry.Project) { p.Servers[0].Port, p.Servers[0].Command = usualPort(t), self("shop") })
	k.group("搜尋", steps(project("shop").ID, nil), steps(project("search").ID, nil))
	k.want(0, []string{"server", "edit", "shop", "group=搜尋"}, "已修改")
	k.want(1, []string{"server", "edit", "shop", "group=nope"}, "找不到「nope」這個群組")

	k.want(0, []string{"server", "start", "shop"}, "已就緒", "search 未一起啟動：尚未設定伺服器的啟動指令", "請使用 devdomain server edit search 填寫啟動指令")
	k.send("POST", "stop", map[string]any{"project": project("shop").ID})
	set("search", func(p *registry.Project) { p.Servers[0].Port, p.Servers[0].Command = usualPort(t), self("search") })
	k.want(0, []string{"server", "start", "shop"}, "也一起啟動：search")
	k.until("search 也開好", 10*time.Second, func() bool { return k.get("search.localhost", "/") == "search /" })
	k.send("POST", "stop", map[string]any{"project": project("search").ID})
	k.send("POST", "stop", map[string]any{"project": project("shop").ID})
	k.send("POST", "start", map[string]any{"project": project("shop").ID, "servers": []string{"web"}})
	if len(project("search").Copies) != 0 {
		t.Error("只指定啟動某個 server 時，不要去開別的專案")
	}
	k.send("POST", "stop", map[string]any{"project": project("shop").ID})

	// shop 自己沒開成功時要說真正的原因，不能因為 search 開成功了就去切換
	set("shop", func(p *registry.Project) { p.Servers[0].Command = "npm run dev" })
	k.send("POST", "start", map[string]any{"project": project("shop").ID, "copy": "main", "servers": []string{"web"}, "use": true, "together": true})
	if f := project("shop").Failures; len(f) != 1 || !strings.Contains(f[0].Lines[0], "尚未安裝套件") {
		t.Errorf("得到 %+v", f)
	}
}

// 第一次編譯常常要幾十秒，等的人要看得出有沒有在動。
func TestLatestLine(t *testing.T) {
	k, _, _ := remembered(t)
	slow := "echo compiling&& sleep 30"
	if runtime.GOOS == "windows" {
		slow = "echo compiling&& ping -n 30 127.0.0.1 >nul"
	}
	k.edit(func(p *registry.Project) { p.Servers[0].Command = slow })
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "copy": "main"})
	line := func(server int) string { return k.shop().Copies[0].Servers[server].Line }
	k.until("最新一行", 10*time.Second, func() bool { return line(0) == "compiling" })
	k.until("後端開好", 10*time.Second, func() bool { return strings.Contains(k.states(), "main/api=running*") })
	if got := line(1); got != "" {
		t.Errorf("開好了就不用再顯示，得到 %q", got)
	}
	k.send("POST", "stop", map[string]any{"all": true})
	if got := k.states(); got != "" {
		t.Errorf("要全部停掉，還有 %s", got)
	}
}

// 只打得開清單上的專案，位置不能由對方給。
// 沒有定時檢查的 agent，看得出是不是自己重新看過。
func TestStartRightAfterItStopped(t *testing.T) {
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
	added, err := r.Add(registry.Addition{Folder: filepath.Join(main, "web"), Command: self("web"), Port: usualPort(t)})
	if err != nil {
		t.Fatal(err)
	}
	g := gate.New(r, httpsPort)
	defer g.Close()
	a := newAgent(t.Context(), o, r, g)
	defer a.runner.Close()
	if err := a.openEdge(); err != nil { // 找空的 port 時要避開轉送用的
		t.Fatal(err)
	}
	defer a.edge.Close()
	list, err := a.plan(added.Project, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	a.launch(list, chosen{}, false)
	wait := func(what string, ok func() bool) {
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("等不到%s", what)
			}
		}
	}
	pid := 0
	wait("認出伺服器", func() bool {
		if err := a.refresh(); err != nil {
			t.Fatal(err)
		}
		for _, id := range r.PIDs(added.Project, "main", nil) {
			pid = id
		}
		return pid != 0
	})
	if err := scan.Kill(pid); err != nil {
		t.Fatal(err)
	}
	wait("伺服器停掉", func() bool { return a.runner.Jobs()[0].Failed })
	if _, err := r.Plan(added.Project, "main", nil); err == nil {
		t.Fatal("還沒重新看過，應該以為還在跑，不然這個測試沒有意義")
	}
	if list, err := a.plan(added.Project, "main", nil); err != nil || len(list) != 1 {
		t.Errorf("剛停掉就要能再啟動，得到 %v %v", list, err)
	}
}

func TestOpenFolder(t *testing.T) {
	k, _, branch := remembered(t)
	id := k.shop().ID
	open := func(project, copy string) error {
		return control.Local(k.o).Call(t.Context(), "POST", "open", map[string]string{"project": project, "copy": copy}, nil)
	}
	if err := errors.Join(open(id, "main"), open(id, "fix-cart")); err != nil {
		t.Error(err)
	}
	if err := os.RemoveAll(branch); err != nil {
		t.Fatal(err)
	}
	for project, copy := range map[string]string{id: "fix-cart", "nope": "main"} {
		if err := open(project, copy); err == nil || !strings.Contains(err.Error(), "找不到") {
			t.Errorf("%s 的 %s 得到 %v", project, copy, err)
		}
	}
}

// server 突然多了或不見了，看 log 就知道是不是 AI 做的。
func TestBy(t *testing.T) {
	k, main, branch := remembered(t)
	id := k.shop().ID
	web := map[string]any{"project": id, "copy": "main", "servers": []string{"web"}, "by": "claude-code"}
	lines := func() []string {
		k.t.Helper()
		var log control.Log
		if err := control.Local(k.o).Call(t.Context(), "GET", "log?project="+id+"&server=web&copy=main", nil, &log); err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(log.Text), "\n")
	}
	running := func() bool { return k.states() == "main/web=running*" }
	k.send("POST", "start", web)
	k.until("開好", 10*time.Second, running)
	if first := lines()[0]; !strings.HasSuffix(first, "（claude-code 啟動的）") || !strings.Contains(first, "執行 ") {
		t.Errorf("第一行是 %q", first)
	}
	k.send("POST", "restart", web)
	k.until("重新啟動", 10*time.Second, running)
	if first := lines()[0]; !strings.HasSuffix(first, "（claude-code 啟動的）") {
		t.Errorf("重新啟動的第一行是 %q", first)
	}
	k.send("POST", "stop", web)
	if all := lines(); !strings.HasSuffix(all[len(all)-1], "] claude-code 已停止") {
		t.Errorf("最後一行是 %q", all[len(all)-1])
	}
	delete(web, "by")
	k.send("POST", "start", web)
	k.until("開好", 10*time.Second, running)
	k.send("POST", "stop", web)
	if all := lines(); strings.Contains(all[0], "啟動的") || !strings.HasSuffix(all[len(all)-1], "] 已停止") {
		t.Errorf("使用者自己操作的跟原本一樣，得到 %q", all)
	}

	for folder, want := range map[string]string{filepath.Join(main, "web"): "main", branch: "fix-cart"} {
		var got struct{ Project, Copy string }
		if err := control.Local(k.o).Call(t.Context(), "POST", "locate", map[string]string{"folder": folder}, &got); err != nil || got.Project != id || got.Copy != want {
			t.Errorf("%s 得到 %+v %v", folder, got, err)
		}
	}
	if err := control.Local(k.o).Call(t.Context(), "POST", "locate", map[string]string{"folder": "web"}, nil); err == nil || !strings.Contains(err.Error(), "完整路徑") {
		t.Errorf("得到 %v", err)
	}
}

// 好幾個對話會同時請 DevDomain 啟動同一份。只能開一個，也不能留下假的失敗。
func TestStartAtOnce(t *testing.T) {
	k, _, _ := remembered(t)
	body := map[string]any{"project": k.shop().ID, "copy": "main"}
	for _, action := range []string{"start", "restart"} {
		var wait sync.WaitGroup
		var done atomic.Int32
		for range 6 {
			wait.Go(func() {
				err := control.Local(k.o).Call(t.Context(), "POST", action, body, nil)
				if err == nil {
					done.Add(1)
				} else if !strings.Contains(err.Error(), "都已在執行") {
					t.Errorf("%s：%v", action, err)
				}
			})
		}
		wait.Wait()
		k.until("開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
		if n := done.Load(); n == 0 || (action == "start" && n != 1) {
			t.Errorf("%s 有 %d 個說是自己開的", action, n)
		}
		if f := k.shop().Failures; len(f) != 0 {
			t.Errorf("%s：明明開著，卻留下失敗的記錄：%+v", action, f)
		}
	}
}

// AI 工具常用系統管理員身分在跑，那時照平常的方式開的認不出來，要給可以照著打的指令。
func TestAdvice(t *testing.T) {
	k, main, _ := remembered(t)
	id := k.shop().ID
	refused := func(action string, body map[string]any) string {
		t.Helper()
		err := control.Local(k.o).Call(t.Context(), "POST", action, body, nil)
		if err == nil {
			t.Fatalf("%s %v 應該做不到", action, body)
		}
		return err.Error()
	}
	other := filepath.Join(filepath.Dir(main), "other")
	if err := os.MkdirAll(filepath.Join(other, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	k.edit(func(p *registry.Project) { p.Servers[0].Command = "" })
	web := func(by string) map[string]any {
		return map[string]any{"project": id, "copy": "main", "servers": []string{"web"}, "by": by}
	}
	for what, got := range map[string]string{"other 不在清單中": refused("locate", map[string]any{"folder": other}), "尚未設定 web 的啟動指令": refused("start", web("claude-code"))} {
		if !strings.Contains(got, what) || !strings.Contains(got, "devdomain run npm run dev") || strings.Contains(got, "按「") {
			t.Errorf("要說「%s」，還有可以照著打的指令，得到 %s", what, got)
		}
	}
	if got := refused("start", web("")); got != "尚未設定 web 的啟動指令" {
		t.Errorf("使用者自己按的只說原因，要按哪裡由畫面說明，得到 %s", got)
	}
}
