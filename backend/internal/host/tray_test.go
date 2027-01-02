package host

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/tray"
	"devdomain/internal/host/view"
	"devdomain/internal/testkit/freeport"
	"devdomain/lang"
)

// draw 把清單寫成文字。能按的前面有 *，下一層往右縮。
func draw(items []tray.Item) string {
	var out strings.Builder
	var add func(items []tray.Item, indent string)
	add = func(items []tray.Item, indent string) {
		for _, x := range items {
			line := x.Text
			if x.Text == "" {
				line = "---"
			}
			if x.Do != nil {
				line = "*" + line
			}
			if x.Detail != "" {
				line += " | " + x.Detail
			}
			out.WriteString(indent + line + "\n")
			add(x.More, indent+"  ")
		}
	}
	add(items, "")
	return strings.TrimSpace(out.String())
}

func find(items []tray.Item, text string) tray.Item {
	for _, x := range items {
		if x.Text == text {
			return x
		}
		if got := find(x.More, text); got.Text != "" {
			return got
		}
	}
	return tray.Item{}
}

func TestMenu(t *testing.T) {
	web, back := registry.Server{Path: "web", Front: true}, registry.Server{Path: "api", Label: "api"}
	awayWeb, awayBack := web, back
	awayWeb.Away, awayBack.Away = true, true
	project := func(name string, servers ...registry.Server) registry.ProjectState {
		return registry.ProjectState{Project: registry.Project{ID: name, Name: name, Servers: servers}, Now: "main"}
	}
	with := func(p registry.ProjectState, now, title, state string, paths ...string) registry.ProjectState {
		c := registry.Copy{Key: now, Title: title}
		for _, path := range paths {
			c.Servers = append(c.Servers, registry.CopyServer{Path: path, State: state})
		}
		p.Now, p.Copies = now, append(p.Copies, c)
		return p
	}
	lacks := func(p registry.ProjectState, paths ...string) registry.ProjectState { p.Missing = paths; return p }
	off := with(project("shop", web), "main", "主資料夾", "running", "web")
	off.Off = true

	home, quit := "*開啟 DevDomain\n---\n", "---\n*關閉 DevDomain"
	for name, c := range map[string]struct {
		projects []registry.ProjectState
		port, ui int
		want     string
		opens    string // 點 shop 會打開什麼
	}{
		"沒有專案": {nil, 443, 8900, home + "*關閉 DevDomain", ""},
		"一個執行中、一個沒有": {
			[]registry.ProjectState{with(project("shop", web, back), "fix-cart", "fix-cart", "running", "web"), lacks(project("blog", web), "web")}, 443, 8900,
			home + "執行中的專案\n*shop | fix-cart\n---\n啟動專案\n  *blog\n" + quit, "https://shop.localhost",
		},
		"還在啟動": {
			[]registry.ProjectState{with(project("shop", web), "main", "主資料夾", "starting", "web")}, 443, 8900,
			home + "執行中的專案\n*shop | 啟動中\n" + quit, "https://shop.localhost",
		},
		"正在停止": {
			[]registry.ProjectState{with(project("shop", web), "main", "主資料夾", "stopping", "web")}, 443, 8900,
			home + "執行中的專案\n*shop | 停止中\n" + quit, "https://shop.localhost",
		},
		"只有後端在跑": {
			[]registry.ProjectState{lacks(with(project("shop", web, back), "main", "主資料夾", "running", "api"), "web")}, 443, 8900,
			home + "執行中的專案\n*shop | 主資料夾\n---\n啟動專案\n  *shop | web\n" + quit, "https://api.shop.localhost",
		},
		"分支只有後端，前端用主資料夾的": {
			[]registry.ProjectState{with(with(project("shop", web, back), "main", "主資料夾", "running", "web"), "fix-cart", "fix-cart", "running", "api")}, 443, 8900,
			home + "執行中的專案\n*shop | fix-cart\n" + quit, "https://shop.localhost",
		},
		"前端用別台主機": {
			[]registry.ProjectState{project("shop", back, awayWeb)}, 443, 8900,
			home + "執行中的專案\n*shop | 其他主機\n" + quit, "https://shop.localhost",
		},
		"只有後端用別台主機": {
			[]registry.ProjectState{lacks(project("shop", web, awayBack), "web")}, 443, 8900,
			home + "執行中的專案\n*shop | 其他主機\n---\n啟動專案\n  *shop\n" + quit, "https://api.shop.localhost",
		},
		"開關關掉": {[]registry.ProjectState{off}, 443, 8900, home + "*關閉 DevDomain", ""},
		"cmd 版": {
			[]registry.ProjectState{with(project("shop", web), "main", "主資料夾", "running", "web")}, 8443, 0,
			"執行中的專案\n*shop | 主資料夾\n" + quit, "https://shop.localhost:8443",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var did []string
			items := menuOf(view.State{HTTPSPort: c.port, UIPort: c.ui, State: registry.State{Projects: c.projects}}, actions{
				home:  func() { did = append(did, "home") },
				quit:  func() { did = append(did, "quit") },
				open:  func(url string) { did = append(did, url) },
				start: func(p registry.ProjectState) { did = append(did, "start "+p.Name) },
			})
			if got := draw(items); got != c.want {
				t.Fatalf("得到\n%s\n要的\n%s", got, c.want)
			}
			if x := find(items, "shop"); c.opens != "" {
				if x.Do(); did[len(did)-1] != c.opens {
					t.Errorf("點 shop 做了 %v，要打開 %s", did, c.opens)
				}
			}
			if x := find(items, "blog"); x.Do != nil {
				if x.Do(); did[len(did)-1] != "start blog" {
					t.Errorf("點 blog 做了 %v", did)
				}
			}
			find(items, "關閉 DevDomain").Do()
			if c.ui != 0 {
				find(items, "開啟 DevDomain").Do()
			}
			if want := map[bool]string{true: "quit home", false: "quit"}[c.ui != 0]; !strings.HasSuffix(strings.Join(did, " "), want) {
				t.Errorf("得到 %v", did)
			}
		})
	}
}

// 群組：還有沒開的可以啟動，開著的可以停止。
func TestMenuOfGroups(t *testing.T) {
	member := func(ids ...string) (out []registry.Member) {
		for _, id := range ids {
			out = append(out, registry.Member{Project: id})
		}
		return out
	}
	project := func(id string, missing ...string) registry.ProjectState {
		return registry.ProjectState{Project: registry.Project{ID: id, Name: id}, Now: "main", Missing: missing}
	}
	group := func(name string, open bool, ids ...string) registry.GroupState {
		return registry.GroupState{Group: registry.Group{ID: name, Name: name, Members: member(ids...)}, Open: open}
	}
	var did []string
	items := menuOf(view.State{State: registry.State{
		Projects: []registry.ProjectState{project("shop", "web"), project("auth")},
		Groups:   []registry.GroupState{group("site", false, "auth", "shop"), group("up", true, "auth"), group("half", true, "auth", "shop")},
	}}, actions{
		quit:       func() {},
		start:      func(registry.ProjectState) {},
		startGroup: func(g registry.GroupState) { did = append(did, "start "+g.Name) },
		stopGroup:  func(g registry.GroupState) { did = append(did, "stop "+g.Name) },
	})
	if got, want := draw(items), "啟動群組\n  *site\n  *half\n停止群組\n  *up\n  *half\n啟動專案\n  *shop\n---\n*關閉 DevDomain"; got != want {
		t.Errorf("得到\n%s\n要的\n%s", got, want)
	}
	supplied := registry.GroupState{Group: registry.Group{ID: "db", Name: "db"}, Containers: []registry.SupplyState{{NeedState: registry.NeedState{State: "stopped"}}}}
	if got := draw(menuOf(view.State{State: registry.State{Groups: []registry.GroupState{supplied}}}, actions{quit: func() {}})); !strings.Contains(got, "啟動群組\n  *db") {
		t.Errorf("只有 container 的群組也能啟動，得到\n%s", got)
	}
	find(items, "site").Do()
	find(items, "up").Do()
	if got := strings.Join(did, ","); got != "start site,stop up" {
		t.Errorf("點了之後做了 %s", got)
	}
}

func TestTrayStartsGroup(t *testing.T) {
	k, ids := site(t)
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = "echo cannot connect&& exit 3" })
	id := k.group("網站", steps(ids["auth"], nil), steps(ids["shop"], map[string]int{"api": 2, "web": 2}))
	c, p, _ := onPaper(t, k)
	group := func() registry.GroupState { return k.state().Groups[0] }
	c.startGroup(group())
	if text, _ := p.last(); !strings.HasPrefix(text, "網站啟動失敗：") || !strings.Contains(text, "auth") {
		t.Errorf("通知是 %q", text)
	}
	c.stopGroup(group())
	k.until("都停了", 10*time.Second, func() bool { return !group().Open })
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = self("auth") })
	c.startGroup(group())
	if text, _ := p.last(); !strings.HasPrefix(text, "網站已就緒") {
		t.Errorf("通知是 %q", text)
	}
	_ = id
}

func TestMenuOffersTheNewVersion(t *testing.T) {
	for name, c := range map[string]struct {
		update view.Upgrade
		want   string
	}{
		"沒有新版":     {view.Upgrade{}, "*關閉 DevDomain"},
		"有新版":      {view.Upgrade{Newer: "0.18.0"}, "*更新到 0.18.0\n*關閉 DevDomain"},
		"這一份不能更新":  {view.Upgrade{Newer: "0.18.0", Cannot: "source"}, "*關閉 DevDomain"},
		"正在更新":     {view.Upgrade{Newer: "0.18.0", To: "0.18.0", Step: "pulling"}, "正在更新到 0.18.0\n*關閉 DevDomain"},
		"上次沒有更新成功": {view.Upgrade{Newer: "0.18.0", To: "0.18.0", Step: "failed"}, "*更新到 0.18.0\n*關閉 DevDomain"},
	} {
		asked := ""
		items := menuOf(view.State{Update: c.update}, actions{quit: func() {}, update: func(v string) { asked = v }})
		if got := draw(items); got != c.want {
			t.Errorf("%s：得到\n%s\n要的\n%s", name, got, c.want)
		}
		if x := find(items, "更新到 0.18.0"); x.Do != nil {
			if x.Do(); asked != "0.18.0" {
				t.Errorf("%s：點了更新到「%s」", name, asked)
			}
		}
	}
}

func TestTrayTellsHowTheUpdateWent(t *testing.T) {
	k, _, _ := remembered(t)
	c, p, opened := onPaper(t, k)
	c.o.UIPort = k.o.Port
	upgraded := make(chan view.Upgrade, 1)
	go c.watch(nil, upgraded)
	for _, x := range []struct {
		u    view.Upgrade
		want string
	}{
		{view.Upgrade{To: "0.18.0", Step: "done"}, "已更新到 0.18.0："},
		{view.Upgrade{To: "0.18.0", Step: "failed"}.Because(lang.T("port {port} 已被其他程式佔用", 443)), "更新失敗，目前仍使用 0.0.0：port 443 已被其他程式佔用"},
	} {
		upgraded <- x.u
		k.until("通知："+x.want, 3*time.Second, func() bool { text, _ := p.last(); return text == x.want })
	}
	if _, click := p.last(); click != nil {
		if click(); len(*opened) != 1 || !strings.HasSuffix((*opened)[0], "/settings/version") {
			t.Errorf("點通知要打開看版本的那一頁，打開了 %v", *opened)
		}
	}
	c.update("0.18.0")
	if len(p.asked) != 1 || !strings.Contains(p.asked[0], "要更新到 0.18.0 嗎？") {
		t.Errorf("更新前要先問，得到 %q", p.asked)
	}
	p.answer = true
	c.update("0.18.0") // 測試時的資料夾不是裝好的那一種，會說不能更新
	if text, _ := p.last(); !strings.HasPrefix(text, "更新失敗") {
		t.Errorf("不能更新時要說原因，得到 %q", text)
	}
}

// paper 代替右下角的圖示，記下跳過的通知和問過的話。
type paper struct {
	mu      sync.Mutex
	notices []string
	clicks  []func()
	asked   []string
	answer  bool
}

func (p *paper) Notify(title, text string, click func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.notices, p.clicks = append(p.notices, title+"："+text), append(p.clicks, click)
}

func (p *paper) Ask(_, text string) bool { p.asked = append(p.asked, text); return p.answer }

func (p *paper) Close() {}

func (p *paper) last() (text string, click func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.notices) == 0 {
		return "", nil
	}
	return p.notices[len(p.notices)-1], p.clicks[len(p.clicks)-1]
}

func onPaper(t *testing.T, k *kit) (*corner, *paper, *[]string) {
	p, opened := &paper{}, &[]string{}
	return &corner{ctx: t.Context(), o: k.o, client: control.Local(k.o), icon: p, browse: func(url string) error { *opened = append(*opened, url); return nil }}, p, opened
}

func TestTrayStart(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0") // 代替 Caddy，看的只是 port 有沒有開
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	httpsPort = port
	t.Cleanup(func() { httpsPort = 443 })
	k, _, _ := remembered(t)
	c, p, opened := onPaper(t, k)
	home := "https://shop.localhost:" + strconv.Itoa(port)

	c.start(k.shop())
	text, click := p.last()
	if text != "shop 已就緒：點選以開啟 "+home || k.states() != "main/web=running* main/api=running*" {
		t.Fatalf("得到 %q %s", text, k.states())
	}
	if click(); len(*opened) != 1 || (*opened)[0] != home {
		t.Errorf("點通知打開了 %v", *opened)
	}
	if got := draw(c.items()); !strings.Contains(got, "*shop | 主資料夾") || strings.Contains(got, "啟動專案") {
		t.Errorf("都在跑了，清單是\n%s", got)
	}

	k.send("POST", "stop", map[string]any{"project": k.shop().ID})
	k.edit(func(p *registry.Project) { p.Servers[0].Command, p.Servers[1].Skip = "echo oops&& exit 3", true })
	c.start(k.shop())
	if text, click = p.last(); !strings.HasPrefix(text, "shop 啟動失敗：web 啟動失敗（結束代碼 3）") || !strings.Contains(text, "點選以檢視原因") {
		t.Errorf("失敗時得到 %q", text)
	}
	c.o.UIPort = port
	page := "http://localhost:" + strconv.Itoa(port) + "/project/" + k.shop().ID
	if click(); (*opened)[len(*opened)-1] != page {
		t.Errorf("點失敗的通知要打開那個專案，首頁看到的可能是別的，打開了 %v", *opened)
	}
	k.edit(func(p *registry.Project) { p.Servers[0].Command = "" })
	c.start(k.shop())
	if text, click = p.last(); text != "shop 啟動失敗：尚未設定 web 的啟動指令。點選以填寫啟動指令。" {
		t.Errorf("得到 %q", text)
	}
	if click(); (*opened)[len(*opened)-1] != page+"/settings?edit=command" {
		t.Errorf("要直接到填啟動指令的地方，打開了 %v", *opened)
	}
	k.edit(func(p *registry.Project) { p.Servers[0].Command = "echo oops&& exit 3" })

	c.o.UIPort = 0
	if c.start(k.shop()); true {
		if text, _ = p.last(); !strings.Contains(text, "devdomain server logs shop --only web") {
			t.Errorf("cmd 版要說怎麼看 log，得到 %q", text)
		}
	}
	k.edit(func(p *registry.Project) { p.Servers[0].Skip = true })
	if c.start(k.shop()); true {
		if text, _ = p.last(); !strings.Contains(text, "沒有要一起啟動的伺服器。請使用 devdomain server edit shop 修改") {
			t.Errorf("不能啟動時要說原因，得到 %q", text)
		}
	}
}

func TestTrayReason(t *testing.T) {
	web, api := registry.Server{Path: "web", Front: true}, registry.Server{Path: "api", Label: "api"}
	shop := registry.ProjectState{Project: registry.Project{Name: "shop", Servers: []registry.Server{web, api}}}
	blog := registry.ProjectState{Project: registry.Project{Name: "blog", Servers: []registry.Server{web}}}
	crash := func(path string) registry.Failure {
		return registry.Failure{Path: path, Copy: "main", Code: 1, Lines: []string{"at a.js:1", "Error"}, Log: true}
	}
	for want, c := range map[string]struct {
		p        registry.ProjectState
		ui       int
		failures []registry.Failure
	}{
		"web 啟動失敗（結束代碼 1）、api 啟動失敗（結束代碼 1）。點選以檢視原因。":                  {shop, 8900, []registry.Failure{crash("web"), crash("api")}},
		"api 啟動失敗（結束代碼 1）。檢視原因：devdomain server logs shop --only api": {shop, 0, []registry.Failure{crash("api")}},
		"點選以檢視原因。":                         {blog, 8900, []registry.Failure{crash("web")}}, // 標題已經寫了 blog 沒有啟動成功
		"檢視原因：devdomain server logs blog":  {blog, 0, []registry.Failure{crash("web")}},
		"尚未安裝套件。在 D:\\blog 執行 npm install": {blog, 8900, []registry.Failure{{Path: "web", Copy: "main", Lines: []string{"尚未安裝套件。在 D:\\blog 執行 npm install"}}}},
	} {
		if got := (&corner{o: control.Options{UIPort: c.ui}}).reason(c.p, c.failures); got != want {
			t.Errorf("得到 %q，要的是 %q", got, want)
		}
	}
}

// 只有一行原因時，直接寫在通知上，不用再打開來看。
func TestTrayStartNeedsPackages(t *testing.T) {
	k, main, _ := remembered(t)
	k.edit(func(p *registry.Project) { p.Servers[0].Command, p.Servers[1].Skip = "npm run dev", true })
	c, p, _ := onPaper(t, k)
	c.start(k.shop())
	if text, _ := p.last(); !strings.Contains(text, "尚未安裝套件") || !strings.Contains(text, filepath.Join(main, "web")) {
		t.Errorf("得到 %q", text)
	}
}

func TestTrayPrimary(t *testing.T) {
	c, _, opened := onPaper(t, serve(t, t.TempDir()))
	page, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	c.o.UIPort = page.Addr().(*net.TCPAddr).Port
	c.primary()()
	if want := "http://localhost:" + strconv.Itoa(c.o.UIPort); len(*opened) != 1 || (*opened)[0] != want {
		t.Errorf("要打開 %s，得到 %v", want, *opened)
	}
	c.closing.Store(true)
	if c.primary() != nil {
		t.Error("正在關掉時要跳清單，才看得到說明")
	}
	c.closing.Store(false)
	c.o.UIPort = 0
	if c.primary() != nil {
		t.Error("cmd 版沒有網頁可以打開，要跳清單")
	}
}

func TestTrayOpen(t *testing.T) {
	k := serve(t, t.TempDir())
	c, p, opened := onPaper(t, k)
	c.open("https://shop.localhost:" + strconv.Itoa(freeport.Pick(t)))
	if text, _ := p.last(); !strings.HasPrefix(text, "DevDomain 的 container 未執行：請先啟動 Docker 或 Podman") || len(*opened) != 0 {
		t.Errorf("container 沒開時得到 %q，打開了 %v", text, *opened)
	}
}

func TestTrayQuit(t *testing.T) {
	k, _, _ := remembered(t)
	root := t.TempDir()
	c, p, _ := onPaper(t, k)
	c.o.Dir = filepath.Join(root, "host")
	script := func(windows, unix string) {
		t.Helper()
		body := "#!/bin/sh\n" + unix + "\n"
		if runtime.GOOS == "windows" {
			body = "@echo off\r\n" + windows + "\r\n"
		}
		if err := os.WriteFile(filepath.Join(root, "devdomain.cmd"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	k.send("POST", "start", map[string]any{"project": k.shop().ID})
	k.until("都開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	marker := filepath.Join(root, "said.txt")
	said := func() string { b, _ := os.ReadFile(marker); return strings.TrimSpace(string(b)) }

	script("echo %1>\"%~dp0said.txt\"\r\nexit /b 1", `echo "$1" >"$(dirname "$0")/said.txt"; exit 1`)
	c.quit()
	if len(p.asked) != 1 || !strings.Contains(p.asked[0], "2 個伺服器也會停止") || said() != "" {
		t.Fatalf("要先問，按取消就不做事：%q %q", p.asked, said())
	}
	p.answer = true
	c.quit()
	if text, _ := p.last(); said() != "down" || !strings.HasPrefix(text, "關閉失敗") {
		t.Errorf("執行了 %q，通知是 %q", said(), text)
	}
	if got := draw(c.items()); !strings.Contains(got, "*關閉 DevDomain") {
		t.Errorf("沒關成功，要能再按一次，清單是\n%s", got)
	}

	os.Remove(marker)
	script("echo %1>\"%~dp0said.txt\"\r\nping -n 2 127.0.0.1 >nul", `echo "$1" >"$(dirname "$0")/said.txt"; sleep 1`)
	done := make(chan struct{})
	go func() { c.quit(); close(done) }()
	k.until("執行 down", 5*time.Second, func() bool { return said() == "down" })
	if got := draw(c.items()); got != "正在關閉" {
		t.Errorf("正在關掉時，清單是\n%s", got)
	}
	<-done
}

func TestTrayCrash(t *testing.T) {
	k, _, _ := remembered(t)
	c, p, opened := onPaper(t, k)
	c.o.UIPort = k.o.Port // 代替管理畫面，看的只是 port 有沒有開
	ended := make(chan struct{}, 1)
	go c.watch(ended, nil)
	k.send("POST", "start", map[string]any{"project": k.shop().ID})
	k.until("都開好", 10*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	if err := scan.Kill(k.pid("web")); err != nil {
		t.Fatal(err)
	}
	k.until("知道已停止", 5*time.Second, func() bool { return len(k.shop().Failures) == 1 })
	ended <- struct{}{}
	k.until("通知", 3*time.Second, func() bool {
		text, _ := p.last()
		return text == "shop 的 web 異常停止：點選以檢視原因。"
	})
	_, click := p.last()
	if click(); len(*opened) != 1 || !strings.HasSuffix((*opened)[0], "/project/"+k.shop().ID) {
		t.Errorf("點通知要打開停掉的那個專案，打開了 %v", *opened)
	}
	ended <- struct{}{}
	time.Sleep(100 * time.Millisecond)
	if p.mu.Lock(); len(p.notices) != 1 {
		t.Errorf("同一次只說一次，得到 %v", p.notices)
	}
	p.mu.Unlock()
}
