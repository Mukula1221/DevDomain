package host

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/command"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/internal/testkit/freeport"
)

func (k *kit) want(code int, args []string, texts ...string) string {
	k.t.Helper()
	got, out, failed := k.run(args...)
	all := out + failed
	if got != code {
		k.t.Errorf("%v 的結束代碼是 %d，要的是 %d：\n%s", args, got, code, all)
	}
	for _, want := range texts {
		if !strings.Contains(all, want) {
			k.t.Errorf("%v 沒有印出 %q：\n%s", args, want, all)
		}
	}
	return all
}

func TestStartCommand(t *testing.T) {
	k, main, _ := remembered(t)
	k.want(0, []string{"server", "start", "shop", "--only", "api"}, "api 已就緒", "https://api.shop.localhost")
	if got := k.states(); got != "main/api=running*" {
		t.Errorf("只開後端，得到 %s", got)
	}
	out := k.want(0, []string{"server", "start", "shop"}, "web 已就緒", "https://shop.localhost")
	if strings.Contains(out, "api") {
		t.Errorf("後端本來就在跑，不用再提：\n%s", out)
	}
	k.want(1, []string{"server", "start", "shop"}, "都已在執行")
	k.want(0, []string{"server", "restart", "shop", "--only", "web"}, "web 已就緒")
	k.want(1, []string{"server", "start", "shop", "nope"}, "可啟動的有：主資料夾、fix-cart")
	k.want(1, []string{"server", "start", "shop", "--only", "nope"}, "web、api")
	k.want(2, []string{"server", "start", "shop", "--nope"}, "用法")

	out = k.want(0, []string{"server", "start", "shop", "fix/cart"}, "web 已就緒", "https://shop-fix-cart.localhost") // 用分支名稱也可以
	if k.shop().Now != "main" {
		t.Error("用指令啟動分支，不能自己切過去")
	}
	k.want(0, []string{"server", "stop", "shop", "fix-cart"}, "已停止")
	k.want(0, []string{"server", "start", "shop", "fix-cart", "--use"}, "web 已就緒", "https://shop.localhost")
	if k.shop().Now != "fix-cart" {
		t.Error("加了 --use 要切過去")
	}

	k.want(0, []string{"server", "stop", "shop"}, "已停止")
	k.edit(func(p *registry.Project) { p.Servers[1].Command = "echo cannot compile&& exit 3" })
	k.want(1, []string{"server", "start", "shop"}, "web 已就緒", "api 啟動失敗", "結束代碼 3", "cannot compile", "server logs shop --only api")
	k.want(0, []string{"server"}, "api 啟動失敗")
	k.edit(func(p *registry.Project) { p.Servers[1].Command = "npm run dev" })
	if err := os.WriteFile(filepath.Join(main, "api", "package.json"), []byte(`{"dependencies":{"express":"5"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	k.want(1, []string{"server", "start", "shop", "--only", "api"}, "尚未安裝套件", filepath.Join(main, "api"))
}

// 用指令操作的人看不到網頁的按鈕，要說的是可以照著打的指令。
func TestStartCommandWayOut(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Servers[0].Command = "" })
	k.want(1, []string{"server", "start", "shop", "--only", "web"}, "尚未設定 web 的啟動指令。請使用 devdomain server edit shop 填寫啟動指令")
	k.edit(func(p *registry.Project) { p.Servers[0].Skip, p.Servers[1].Skip = true, true })
	k.want(1, []string{"server", "start", "shop"}, "shop 沒有要一起啟動的伺服器。請使用 devdomain server edit shop 修改")
	k.edit(func(p *registry.Project) { p.Off = true })
	k.want(1, []string{"server", "start", "shop"}, "shop 已暫停。請使用 devdomain server edit shop auto=on 恢復")
	k.want(0, []string{"server"}, "○ 已暫停")
	k.want(0, []string{"server", "edit", "shop", "auto=on"}, "已修改")
	if k.shop().Off {
		t.Error("照著打要真的恢復")
	}
}

func TestStopCommand(t *testing.T) {
	k, main, _ := remembered(t)
	k.want(0, []string{"server", "start", "shop"})
	k.want(1, []string{"server", "rm", "shop", "--only", "api"}, "shop 的 api 執行中")
	k.want(0, []string{"server", "stop", "shop", "--only", "api"}, "已停止")
	if got := k.states(); got != "main/web=running*" {
		t.Errorf("只停後端，剩下 %s", got)
	}
	own := launch(t, "http", filepath.Join(main, "api"), "studio")
	k.until("自己開的後端出現", 5*time.Second, func() bool { return k.states() == "main/web=running* main/api=running" })
	k.want(1, []string{"server", "stop", "shop"}, "Visual Studio", "未停止") // 沒有回答就是不要
	if !alive(own.pid) {
		t.Error("沒有回答就停掉了")
	}
	k.want(0, []string{"server", "stop", "shop", "--only", "web"}, "已停止")
	k.want(0, []string{"server", "stop", "shop", "--yes"}, "已停止")
	k.want(1, []string{"server", "restart", "shop"}, "未執行")
	k.want(2, []string{"server", "rm", "shop", "api"})
	k.want(0, []string{"server", "rm", "shop", "--only", "api"}, "已移除 shop 的 api")
	if s := k.shop().Servers; len(s) != 1 || s[0].Path != "web" {
		t.Errorf("只能移除那一個，還有 %+v", s)
	}
}

func TestStopAll(t *testing.T) {
	k, main, _ := remembered(t)
	k.want(0, []string{"server", "stop", "--all"}, "沒有由 DevDomain 啟動的")
	own := launch(t, "http", filepath.Join(main, "api"), "own")
	k.until("自己開的出現", 5*time.Second, func() bool { return k.states() == "main/api=running" })
	k.want(0, []string{"server", "start", "shop"})
	k.want(0, []string{"server", "stop", "--all"}, "已停止 1 個")
	if !alive(own.pid) || k.states() != "main/api=running" {
		t.Errorf("自己開的不能停，剩下 %s", k.states())
	}
}

func TestLogsCommand(t *testing.T) {
	k, _, _ := remembered(t)
	k.want(0, []string{"server", "logs", "shop"}, "尚無 log")
	k.edit(func(p *registry.Project) {
		p.Servers[0].Command, p.Servers[1].Command = "echo web-one&& echo web-two", "echo api-one&& echo api-two"
	})
	k.run("server", "start", "shop")
	out := k.want(0, []string{"server", "logs", "shop"}, "web-one", "web | web-two", "api | api-two", "結束代碼 0")
	if strings.Contains(out, "\x1b") {
		t.Errorf("不是終端機時不能有顏色碼：%q", out)
	}
	out = k.want(0, []string{"server", "logs", "shop", "--only", "api", "-n", "2"}, "api-two")
	if strings.Contains(out, "api-one") || strings.Contains(out, "|") {
		t.Errorf("只要最後兩行，而且只有一個 server 時不用寫名稱：\n%s", out)
	}
	k.want(0, []string{"server", "logs", "shop", "fix-cart"}, "尚無 log", "主資料夾")
	k.want(2, []string{"server", "logs", "shop", "-n", "x"}, "-n 後面必須是行數")
}

func TestEditCommand(t *testing.T) {
	k, _, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Servers[0].Command = "" })
	k.want(0, []string{"server", "edit", "shop"}, "command", "啟動指令", "api.useremote", "其他主機")
	k.want(0, []string{"server", "edit", "shop", "command=npm run dev:fast", "api.start=off", "api.remote=https://test.example.com/shop", "api.useremote=on", "api.verify=off"}, "已修改")
	p := k.shop()
	if web, api := p.Servers[0], p.Servers[1]; web.Command != "npm run dev:fast" || !api.Skip || api.Remote != "https://test.example.com/shop" || !api.Away || !api.AnyCert {
		t.Errorf("設定沒有改到：%+v", p.Servers)
	}
	k.want(0, []string{"server"}, "api 使用 test.example.com")
	k.want(1, []string{"server", "edit", "shop", "api.remote=test"}, "http://")
	k.want(1, []string{"server", "edit", "shop", "api.start=maybe"}, "on 或 off")
}

func TestRunCommand(t *testing.T) {
	k, main, branch := remembered(t)
	usual := k.shop().Servers[0].Port
	t.Setenv("HOST_HELPER", "given")
	t.Setenv("HOST_LABEL", "terminal")
	t.Chdir(filepath.Join(main, "web"))
	var failed strings.Builder
	done := make(chan int, 1)
	go func() { done <- command.RunHere([]string{os.Args[0]}, k.o, &failed) }()
	k.until("接上專案", 10*time.Second, func() bool { return k.get("shop.localhost", "/") == "terminal /" && k.usual(usual) == "terminal /" })
	if err := scan.Kill(k.pid("web")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("server 停掉了，指令還沒結束")
	}
	if !strings.Contains(failed.String(), "https://shop.localhost") {
		t.Errorf("要說明打開哪個網址：%q", failed.String())
	}

	t.Setenv("HOST_HELPER", "")
	t.Chdir(filepath.Join(branch, "web"))
	run := func(args ...string) (int, string) {
		var failed strings.Builder
		return command.RunHere(args, k.o, &failed), failed.String()
	}
	if code, text := run("exit 7"); code != 7 || !strings.Contains(text, "https://shop-fix-cart.localhost") {
		t.Errorf("結束代碼要跟指令一樣，得到 %d %q", code, text)
	}
	if code, text := run("--as", "nope", "exit 0"); code != 1 || !strings.Contains(text, "目前有：shop") {
		t.Errorf("找不到專案時得到 %d %q", code, text)
	}
	if code, text := run("--as", "shop"); code != 2 || !strings.Contains(text, "用法") {
		t.Errorf("沒寫指令時得到 %d %q", code, text)
	}
	if code, text := (func() (int, string) {
		var failed strings.Builder
		return command.RunHere([]string{"exit 0"}, control.Options{Dir: t.TempDir(), Port: freeport.Pick(t)}, &failed), failed.String()
	})(); code != 1 || !strings.Contains(text, "devdomain up") {
		t.Errorf("devdomain-host 沒開時得到 %d %q", code, text)
	}
}

// 給 AI 工具和腳本讀的。
func TestListJSON(t *testing.T) {
	k, main, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Servers[1].Command = "echo cannot compile&& exit 3" })
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "copy": "fix-cart", "servers": []string{"web"}})
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "copy": "main", "servers": []string{"api"}})
	k.until("分支的前端開好，主資料夾的後端失敗", 10*time.Second, func() bool { return k.states() == "fix-cart/web=running*" && len(k.shop().Failures) == 1 })
	code, out, failed := k.run("server", "--json")
	var got []struct {
		Name, Folder, URL, Now string
		Paused                 bool
		Copies                 []struct {
			Name, Branch, URL string
			Servers           []struct {
				Name, State, URL string
				Port             int
				Ours             bool
			}
		}
		Startable []struct{ Name, Branch string }
		Failures  []struct {
			Copy, Server, Reason string
			Lines                []string
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 {
		t.Fatalf("得到 %d %v %s%s", code, err, out, failed)
	}
	if len(got) != 1 || got[0].Name != "shop" || got[0].Folder != main || got[0].URL != "https://shop.localhost" || got[0].Now != "fix-cart" || len(got[0].Copies) != 1 {
		t.Fatalf("得到 %s", out)
	}
	if c := got[0].Copies[0]; c.Name != "fix-cart" || c.Branch != "fix/cart" || c.URL != "https://shop-fix-cart.localhost" || len(c.Servers) != 1 || c.Servers[0].Name != "web" || c.Servers[0].State != "running" || c.Servers[0].Port == 0 || c.Servers[0].URL != "https://shop-fix-cart.localhost" || !c.Servers[0].Ours {
		t.Errorf("得到 %+v", c)
	}
	if s := got[0].Startable; len(s) != 2 || s[0].Name != "main" || s[1].Name != "fix-cart" || s[1].Branch != "fix/cart" {
		t.Errorf("可以啟動的得到 %+v", s)
	}
	if f := got[0].Failures; len(f) != 1 || f[0].Copy != "main" || f[0].Server != "api" || !strings.Contains(f[0].Reason, "結束代碼 3") || !strings.Contains(strings.Join(f[0].Lines, "\n"), "cannot compile") {
		t.Errorf("失敗的得到 %+v", f)
	}
	if got[0].Paused {
		t.Error("沒有關掉")
	}
	p := k.shop().Project
	p.Off = true
	k.send("PUT", "project", p)
	if _, out, _ = k.run("server", "--json"); !strings.Contains(out, `"paused": true`) {
		t.Errorf("關掉的要看得出來：%s", out)
	}
	k.want(2, []string{"server", "--nope"}, "沒有「server --nope」這個指令")
}

// container 和 compose 專案寫成 container:名稱，不會跟同名的專案弄混。
func TestGroupCommandContainers(t *testing.T) {
	root, main, _ := shop(t)
	file := filepath.Join(main, "compose.yaml")
	k, change, _ := docked(t, nil, root,
		crate{Name: "shop-db", State: "exited", File: file, Project: "shop", Service: "db"},
		crate{Name: "shop-cache", State: "exited"})
	k.addShop(main)
	k.want(0, []string{"group", "set", "網站", "container:shop, container:shop-cache", "shop"}, "container（shop）、container（shop-cache） → shop 的 web、shop 的 api")
	k.want(0, []string{"group", "start", "網站"}, "已啟動 container（shop）", "已啟動 container（shop-cache）", "shop 的 web 已就緒")
	k.want(0, []string{"group", "stop", "網站"}, "已停止群組")
	if x := k.supply("shop"); x.State != "stopped" || x.File != file || x.Name != "" {
		t.Errorf("得到 %+v", x)
	}
	change(func(all map[string]*crate) { all["shop-cache"].Broken = "port is already allocated" })
	k.want(1, []string{"group", "start", "網站"}, "container shop-cache 啟動失敗：Error response from daemon: port is already allocated", "shop 的 web 尚未啟動，container（shop-cache）啟動失敗")
	k.want(0, []string{"group", "stop", "網站"})
	k.want(0, []string{"group", "set", "只選一個", "container:shop-db"}, "container（shop-db）")
	k.want(1, []string{"group", "set", "x", "container:nope"}, "找不到 container nope")
	k.want(1, []string{"group", "set", "x", "container:shop,container:shop-db"}, "shop-db 重複")
}

func TestGroupCommand(t *testing.T) {
	k, ids := site(t)
	k.want(0, []string{"group"}, "尚無群組")
	k.want(0, []string{"group", "set", "網站", "auth", "api.shop", "shop"}, "已儲存群組", "auth → shop 的 api → shop 的 web")
	k.want(0, []string{"group"}, "網站", "auth → shop 的 api → shop 的 web", "○ 未執行")
	k.want(0, []string{"group", "start", "網站"}, "auth 已就緒", "shop 的 api 已就緒", "shop 的 web 已就緒：https://shop.localhost")
	k.want(0, []string{"group"}, "● 執行中")
	k.want(1, []string{"group", "start", "網站"}, "都已在執行")
	k.want(0, []string{"group", "set", "後台", "auth"}, "已儲存")
	k.run("group", "start", "後台")
	k.want(0, []string{"group", "stop", "網站"}, "已停止群組", "auth 仍由後台使用，未停止")
	k.want(0, []string{"group", "stop", "後台"}, "已停止群組")

	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = "echo cannot connect&& exit 3" })
	begin := time.Now()
	k.want(1, []string{"group", "start", "網站"}, "auth 啟動失敗（結束代碼 3）", "cannot connect", "shop 的 api 尚未啟動", "shop 的 web 尚未啟動")
	if took := time.Since(begin); took > 15*time.Second {
		t.Errorf("前一步失敗就不用再等，等了 %v", took)
	}
	k.want(0, []string{"group", "stop", "網站"})

	k.want(0, []string{"group", "set", "網站", "auth,shop"}, "auth、shop 的 web、shop 的 api")
	if n := len(k.state().Groups); n != 2 {
		t.Errorf("同樣的名稱是修改，現在有 %d 個", n)
	}
	k.want(0, []string{"server", "edit", "shop", "install=on", "files=/.env,/Licenses/", "group=網站"}, "已修改")
	out := k.want(0, []string{"server", "edit", "shop"}, "/.env,/Licenses/", "網站")
	if strings.Contains(out, "with") {
		t.Errorf("with 換成 group 了：\n%s", out)
	}
	for _, p := range k.state().Projects {
		if p.ID == ids["shop"] && (!p.Install || p.Files != "/.env\n/Licenses/") {
			t.Errorf("存成 %v %q", p.Install, p.Files)
		}
	}
	k.want(1, []string{"server", "edit", "shop", "files=../secret"}, "僅能指定專案裡的檔案")
	k.want(1, []string{"group", "set", "x", "nope"}, "找不到「nope」")
	k.want(1, []string{"group", "set", "x", "nope.shop"}, "web、api")
	k.want(1, []string{"group", "start", "nope"}, "找不到「nope」這個群組。目前有：網站、後台")
	k.want(2, []string{"group", "set", "x"}, "用法")
	k.want(2, []string{"group", "nope"}, "用法")
	k.want(0, []string{"group", "rm", "網站"}, "已刪除群組")
	if n := len(k.state().Groups); n != 1 {
		t.Errorf("剩 %d 個", n)
	}
}

// 選了群組的專案用 server start 時，前一步失敗也要馬上說，不能一直等。
func TestStartCommandStuck(t *testing.T) {
	k, ids := site(t)
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = "echo cannot connect&& exit 3" })
	g := k.group("網站", steps(ids["auth"], map[string]int{".": 1}), steps(ids["shop"], map[string]int{"api": 2, "web": 2}))
	k.change("shop", func(p *registry.Project) { p.Group = g })
	k.want(1, []string{"server", "start", "shop"}, "也一起啟動：auth", "web 尚未啟動，auth 啟動失敗")
}
