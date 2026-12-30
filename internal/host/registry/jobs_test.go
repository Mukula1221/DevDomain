package registry

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/project"
	"devdomain/internal/reply"
)

// disk 建一個真的有檔案的專案：主資料夾有前端和後端，fix-cart 只有前端。
func disk(t *testing.T) (main string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		"shop/.git/HEAD":                           "ref: refs/heads/develop\n",
		"shop/web/package.json":                    `{"scripts":{"dev":"vite"},"devDependencies":{"vite":"8"}}`,
		"shop/api/Shop.Api.csproj":                 "",
		"shop/.git/worktrees/fix-cart/HEAD":        "ref: refs/heads/fix/cart\n",
		"shop/.git/worktrees/fix-cart/gitdir":      filepath.ToSlash(root) + "/shop.worktrees/fix-cart/.git\n",
		"shop.worktrees/fix-cart/.git":             "gitdir: " + filepath.ToSlash(root) + "/shop/.git/worktrees/fix-cart\n",
		"shop.worktrees/fix-cart/web/package.json": `{"scripts":{"dev":"vite"}}`,
	} {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "shop")
}

// started 是從 DevDomain 啟動、已經打得開的 server。
func started(job string, r Running) Running {
	r.Job, r.Given = job, true
	return r
}

func (s State) project(t *testing.T, name string) ProjectState {
	t.Helper()
	for _, p := range s.Projects {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("沒有 %s 這個專案", name)
	return ProjectState{}
}

func paths(list []Start) string {
	var out []string
	for _, s := range list {
		out = append(out, s.Copy+"/"+s.Server+":"+s.Command)
	}
	return strings.Join(out, " ")
}

func TestPlan(t *testing.T) {
	main := disk(t)
	r := open(t)
	web, api := server(main, "", "web", 3000, 1), server(main, "", "api", 5000, 2)
	set(t, r, web, api)
	shop := id(t, r, "shop")
	want := func(step, plan, failure string, copy string, servers ...string) []Start {
		t.Helper()
		list, err := r.Plan(shop, copy, servers)
		if got := paths(list); got != plan {
			t.Errorf("%s：得到 %q，要的是 %q", step, got, plan)
		}
		if (failure == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), failure)) {
			t.Errorf("%s：錯誤是 %v，要說明 %q", step, err, failure)
		}
		return list
	}
	want("都在跑", "", "都已在執行", "main")
	set(t, r, api)
	list := want("後端用 Visual Studio 開著", "/web:npm run dev", "", "main")
	if s := list[0]; s.Folder != filepath.Join(main, "web") || s.Root != main || s.Usual != 3000 || s.Project != shop || s.Log == "" {
		t.Errorf("啟動需要的資料不對：%+v", s)
	}
	want("指定已經在跑的", "", "已在執行：api", "main", "api")
	set(t, r)
	want("都沒開", "/web:npm run dev /api:dotnet run", "", "main")
	want("只開一個", "/api:dotnet run", "", "main", "api")
	list = want("分支沒有後端的資料夾", "fix-cart/web:npm run dev", "", "fix-cart")
	if !strings.HasSuffix(filepath.ToSlash(list[0].Folder), "shop.worktrees/fix-cart/web") {
		t.Errorf("要在分支的資料夾執行：%s", list[0].Folder)
	}
	want("指定分支沒有的", "", "沒有資料夾 api", "fix-cart", "api")
	want("沒有這個分支", "", "找不到 nope", "nope")

	change := func(edits func(p *Project)) {
		t.Helper()
		if err := edit(t, r, "shop", edits); err != nil {
			t.Fatal(err)
		}
	}
	change(func(p *Project) { p.Servers[1].Skip, p.Servers[0].Command = true, " npm run dev:fast " })
	want("後端不一起啟動，前端自己填指令", "/web:npm run dev:fast", "", "main")
	want("指定了就開", "/api:dotnet run", "", "main", "api")
	change(func(p *Project) {
		p.Servers[1].Skip, p.Servers[1].Away, p.Servers[1].Remote = false, true, "https://test.example.com"
	})
	want("改用其他主機的不用開", "/web:npm run dev:fast", "", "main")
	change(func(p *Project) { p.Servers[0].Skip = true })
	want("沒有要一起啟動的", "", "沒有要一起啟動的", "main")
	change(func(p *Project) { p.Servers[0].Skip, p.Servers[1].Away = false, false })
	r.SetJobs([]Job{{ID: "a", Project: shop, Server: "web"}})
	want("正在啟動的不重複開", "/api:dotnet run", "", "main")
	r.SetJobs([]Job{{ID: "a", Project: shop, Server: "web", Failed: true}})
	want("失敗的可以再開", "/web:npm run dev:fast /api:dotnet run", "", "main")
	os.Remove(filepath.Join(main, "api", "Shop.Api.csproj"))
	want("猜不出來的先跳過", "/web:npm run dev:fast", "", "main")
	want("指定猜不出來的", "", "尚未設定 api 的啟動指令", "main", "api")
	var e *reply.Error
	if _, err := r.Plan(shop, "main", []string{"api"}); !errors.As(err, &e) || e.Code != NoCommand || e.Project != shop {
		t.Errorf("要說是哪個專案、哪一種原因，網頁才知道要帶使用者去哪裡：%+v", e)
	}
	change(func(p *Project) { p.Off = true })
	want("暫停的專案", "", "shop 已暫停", "main")
	if _, err := r.Plan("nope", "main", nil); err == nil {
		t.Error("沒有這個專案要說明")
	}
}

func TestStarting(t *testing.T) {
	main := disk(t)
	r := open(t)
	clock := time.Now()
	r.now = func() time.Time { return clock }
	web, api := server(main, "", "web", 3000, 1), server(main, "", "api", 5000, 2)
	set(t, r, web, api)
	shop := id(t, r, "shop")
	job := Job{ID: "a", Project: shop, Copy: "fix-cart", Server: "web"}
	r.SetJobs([]Job{job})
	if err := r.Use(shop, "fix-cart"); err != nil {
		t.Fatalf("正在啟動的也能選：%v", err)
	}
	p := r.State().project(t, "shop")
	if p.Now != "fix-cart" || !p.Picked || reach(r, "shop.localhost") != "127.0.0.1:3000" {
		t.Errorf("還沒開好之前，網址先維持原本的：%s %s", p.Now, reach(r, "shop.localhost"))
	}
	if c := p.Copies[1]; c.Key != "fix-cart" || c.Branch != "fix/cart" || c.Domain != "shop-fix-cart.localhost" || len(c.Servers) != 1 || c.Servers[0].State != "starting" || !c.Servers[0].Ours || len(c.Servers[0].Ports) != 0 {
		t.Errorf("看不出正在啟動：%+v", c)
	}
	if got := reach(r, "shop-fix-cart.localhost"); got != "starting" {
		t.Errorf("分支的網址接到 %s", got)
	}
	clock = clock.Add(5 * time.Minute) // 第一次編譯很久
	set(t, r, web, api)
	branch := started("a", server(main, "fix-cart", "web", 51234, 3))
	set(t, r, web, api, branch)
	if got := reach(r, "shop.localhost"); got != "127.0.0.1:51234" {
		t.Errorf("開好之後要切過去，現在接到 %s", got)
	}
	if s := r.State().project(t, "shop").Copies[1].Servers[0]; s.State != "running" || !s.Ours {
		t.Errorf("開好之後的狀態：%+v", s)
	}
	job.Stopping = true
	r.SetJobs([]Job{job})
	if s := r.State().project(t, "shop").Copies[1].Servers[0]; s.State != "stopping" {
		t.Errorf("停止中的狀態：%+v", s)
	}

	r.SetJobs([]Job{{ID: "b", Project: shop, Server: "web"}})
	set(t, r)
	clock = clock.Add(time.Minute)
	set(t, r)
	if got := reach(r, "shop.localhost") + " " + reach(r, "api.shop.localhost") + " " + reach(r, "shop-fix-cart.localhost"); got != "starting stopped stopped" {
		t.Errorf("只有主資料夾的前端在啟動時，三個網址接到 %s", got)
	}
	r.SetJobs([]Job{{ID: "c", Project: shop, Copy: "fix-cart", Server: "web"}})
	if p := r.State().project(t, "shop"); p.Now != "fix-cart" || p.Picked || len(p.Copies) != 1 {
		t.Errorf("只有分支在啟動時，畫面要看得到它：%+v", p)
	}
	r.SetJobs([]Job{{ID: "d", Project: shop, Copy: "fix-cart", Server: "web", Failed: true, Ready: true, Code: 3, Lines: []string{"boom"}}})
	p = r.State().project(t, "shop")
	if len(p.Copies) != 0 || len(p.Failures) != 1 {
		t.Fatalf("失敗的不能算在跑：%+v", p)
	}
	if f := p.Failures[0]; f.Job != "d" || f.Copy != "fix-cart" || f.Title != "fix-cart" || f.Path != "web" || !f.Ran || f.Code != 3 || !slices.Equal(f.Lines, []string{"boom"}) {
		t.Errorf("失敗的說明不對：%+v", f)
	}
	var folders []string
	for _, f := range p.Folders {
		folders = append(folders, f.Key+"="+f.Title+"="+f.Branch)
	}
	if got := strings.Join(folders, " "); got != "main=主資料夾=develop fix-cart=fix-cart=fix/cart" {
		t.Errorf("可以啟動的有 %s", got)
	}
	if p.Guesses["web"] != "npm run dev" || p.Guesses["api"] != "dotnet run" {
		t.Errorf("猜的指令不對：%v", p.Guesses)
	}
}

func TestGivenPorts(t *testing.T) {
	main := disk(t)
	r := open(t)
	set(t, r, server(main, "", "web", 3000, 1), server(main, "", "api", 5000, 2))
	shop := id(t, r, "shop")
	numbers := func() (out []int) {
		for _, p := range r.Ports() {
			out = append(out, p.Number)
		}
		return out
	}
	shown := func(copy string) (out []int) {
		for _, c := range r.State().project(t, "shop").Copies {
			for _, s := range c.Servers {
				if c.Key == copy {
					out = append(out, s.Ports...)
				}
			}
		}
		return out
	}
	set(t, r, started("a", server(main, "", "web", 51234, 3)), server(main, "", "api", 5000, 2))
	if got := numbers(); !slices.Equal(got, []int{3000}) || r.Ports()[0].Target.Addrs[0] != "127.0.0.1:51234" {
		t.Errorf("從 DevDomain 啟動的主資料夾，要幫它拿著平常的 port：%v", got)
	}
	if got := shown("main"); !slices.Equal(got, []int{3000, 5000}) {
		t.Errorf("畫面要顯示平常的 port，得到 %v", got)
	}
	r.SetBlocked(map[int]bool{3000: true})
	if got := shown("main"); !slices.Equal(got, []int{51234, 5000}) {
		t.Errorf("接不過來時顯示真正的 port，得到 %v", got)
	}
	r.SetBlocked(nil)

	branch := started("b", server(main, "fix-cart", "web", 51300, 4))
	set(t, r, branch)
	if got := numbers(); got != nil {
		t.Errorf("分支沒選過，不能佔住平常的 port：%v", got)
	}
	if got := shown("fix-cart"); !slices.Equal(got, []int{51300}) {
		t.Errorf("沒有接過來時顯示真正的 port，得到 %v", got)
	}
	if err := r.Use(shop, "fix-cart"); err != nil {
		t.Fatal(err)
	}
	if got := numbers(); !slices.Equal(got, []int{3000}) || !slices.Equal(shown("fix-cart"), []int{3000}) {
		t.Errorf("選了分支就要接過來：%v %v", got, shown("fix-cart"))
	}

	// 沒看過的 server 用臨時的 port 開，不能把臨時的當成平常的
	fresh := open(t)
	os.WriteFile(filepath.Join(main, "web", "package.json"), []byte(`{"scripts":{"dev":"next dev"},"dependencies":{"next":"15"}}`), 0o644)
	set(t, fresh, started("c", server(main, "", "web", 51234, 1)))
	if s := fresh.State().Projects[0].Servers[0]; s.Port != 3000 || s.Sure {
		t.Errorf("要用這種工具預設的 port，得到 %+v", s)
	}
}

func TestGivenIsRemembered(t *testing.T) {
	main := disk(t)
	r := open(t)
	r.data.Settings.RememberAfter = "10s"
	set(t, r, started("", server(main, "", "web", 51234, 1)), server(main, "", "api", 5000, 2))
	set(t, r)
	p := r.State().project(t, "shop")
	if len(p.Servers) != 1 || p.Servers[0].Path != "web" {
		t.Errorf("使用者自己用 devdomain run 開的要馬上記住，短暫開的不用：%+v", p.Servers)
	}
}

func TestDescribe(t *testing.T) {
	main := disk(t)
	r := open(t)
	at := func(copy, server string) string {
		usual, address := r.Describe(project.Place{Main: main, Copy: copy, Root: main, Server: server})
		return address + " " + strconv.Itoa(usual)
	}
	for _, c := range []struct{ copy, server, want string }{
		{"", "web", "shop.localhost 0"}, {"", "api", "api.shop.localhost 0"}, {"fix-cart", "web", "shop-fix-cart.localhost 0"},
	} {
		if got := at(c.copy, c.server); got != c.want {
			t.Errorf("還沒看過的 %s %s 得到 %s，要的是 %s", c.copy, c.server, got, c.want)
		}
	}
	set(t, r, server(main, "", "web", 3000, 1), server(main, "fix-cart", "web", 3006, 2))
	if err := edit(t, r, "shop", func(p *Project) { p.Name = "store" }); err != nil {
		t.Fatal(err)
	}
	if got := at("", "web") + " " + at("fix-cart", "web") + " " + at("", "api"); got != "store.localhost 3000 store-fix-cart.localhost 3000 api.store.localhost 0" {
		t.Errorf("得到 %s", got)
	}
	if err := r.Use(id(t, r, "store"), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	if got := at("", "web") + " " + at("fix-cart", "web"); got != "store-main.localhost 3000 store.localhost 3000" {
		t.Errorf("切換之後得到 %s", got)
	}
}

// AI 只知道自己在哪個資料夾，不知道 DevDomain 把那裡叫什麼。
func TestFind(t *testing.T) {
	main := disk(t)
	root := filepath.Dir(main)
	r := open(t)
	set(t, r, server(main, "", "web", 3000, 1))
	branch := filepath.Join(root, "shop.worktrees", "fix-cart")
	deep := filepath.Join(branch, "web", "src", "cart")
	other := filepath.Join(root, "other")
	for _, dir := range []string{deep, filepath.Join(other, ".git")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(other, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]string{
		main: "main", main + string(filepath.Separator): "main", filepath.Join(main, "api"): "main", branch: "fix-cart", deep: "fix-cart",
	} {
		if project, copy, err := r.Find(folder); err != nil || project != id(t, r, "shop") || copy != want {
			t.Errorf("%s 得到 %s %s %v，要的是 %s", folder, project, copy, err, want)
		}
	}
	wrong := map[string]string{"": "完整路徑", "web": "完整路徑", `\\server\share`: "完整路徑", root: "不在 git 專案中", other: "other 不在清單中"}
	if runtime.GOOS == "windows" { // 這幾種都會連到別台主機
		for _, folder := range []string{`//server/share`, `/\server\share`, `\/server/share`, `\??\UNC\server\share`, `\\?\UNC\server\share`, `\work\shop`} {
			wrong[folder] = "完整路徑"
		}
	}
	for folder, want := range wrong {
		if _, _, err := r.Find(folder); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q 得到 %v，要說「%s」", folder, err, want)
		}
	}
}

func TestAway(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	away := func(on bool) {
		t.Helper()
		if err := edit(t, r, "shop", func(p *Project) {
			p.Servers[1].Remote, p.Servers[1].Away, p.Servers[1].AnyCert = "https://test.example.com/shop", on, true
		}); err != nil {
			t.Fatal(err)
		}
	}
	away(true)
	remote := func(host string) string {
		if to := r.Route(host).Target; to.Remote != nil && to.AnyCert {
			return to.Remote.String()
		}
		return reach(r, host)
	}
	for host, want := range map[string]string{
		"api.shop.localhost":          "https://test.example.com/shop",
		"api.shop-main.localhost":     "https://test.example.com/shop",
		"api.shop-fix-cart.localhost": "127.0.0.1:5006", // 分支自己有開
		"shop.localhost":              "127.0.0.1:3000",
	} {
		if got := remote(host); got != want {
			t.Errorf("%s 接到 %s，要的是 %s", host, got, want)
		}
	}
	at := func() string {
		for _, p := range r.Ports() {
			if p.Number == 5000 && p.Target.Remote != nil {
				return p.Target.Remote.String()
			}
		}
		return ""
	}
	if at() != "https://test.example.com/shop" {
		t.Errorf("平常的 port 沒有轉過去：%+v", r.Ports())
	}
	r.SetBlocked(map[int]bool{5000: true})
	if c := r.State().project(t, "shop").Conflicts; len(c) != 1 || c[0].By != "主資料夾" {
		t.Errorf("本機還開著同一個 port 時要說明：%+v", c)
	}
	set(t, r)
	if remote("api.shop.localhost") != "https://test.example.com/shop" || at() == "" {
		t.Error("本機什麼都沒開也要能用")
	}
	if got := reach(r, "shop.localhost"); got != "stopped" {
		t.Errorf("前端沒開，接到 %s", got)
	}
	away(false)
	if got := remote("api.shop.localhost"); got != "stopped" || at() != "" {
		t.Errorf("關掉之後還是接到 %s", got)
	}
}

func TestRemoteAddress(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	for _, bad := range []string{"test.example.com", "ftp://test.example.com", "http://", "http://localhost:5000", "http://127.0.0.1:5000/x", "https://api.shop.localhost", "https://me:secret@test.example.com", "https://test.example.com/?a=1", ""} {
		err := edit(t, r, "shop", func(p *Project) { p.Servers[1].Remote, p.Servers[1].Away = bad, true })
		var problems config.Problems
		if !errors.As(err, &problems) || problems[0].Field != "servers[1].remote" || problems[0].Message == "" {
			t.Errorf("%q 沒有擋下來：%v", bad, err)
		}
	}
	for _, good := range []string{" https://test.example.com ", "http://10.1.2.3:5000/api", "http://localhost:8085"} {
		if err := edit(t, r, "shop", func(p *Project) { p.Servers[1].Remote = good }); err != nil {
			t.Errorf("%q 要能存：%v", good, err)
		}
	}
	if err := edit(t, r, "shop", func(p *Project) { p.Servers[1].Remote = "" }); err != nil {
		t.Errorf("沒打開時可以清空：%v", err)
	}
}

func TestStartSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(file, []byte(`{"schema":1,"settings":{"checkEvery":"2s","keepChoice":"30s","rememberAfter":"10s"},"projects":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if wait, runs, size := r.Limits(); wait != 10*time.Second || runs != 5 || size != 5_000_000 {
		t.Errorf("舊的設定檔沒有這些，要用預設值：%v %d %d", wait, runs, size)
	}
	if size, keep := r.EventLimits(); size != 1_000_000 || keep != 3 {
		t.Errorf("事件也是：%d %d", size, keep)
	}
	for field, change := range map[string]func(*Settings){
		"host.askAfter":  func(s *Settings) { s.AskAfter = "1h" },
		"host.stopWait":  func(s *Settings) { s.StopWait = "1h" },
		"host.logRuns":   func(s *Settings) { s.LogRuns = -1 },
		"host.logSize":   func(s *Settings) { s.LogSize = "很大" },
		"host.logSize ":  func(s *Settings) { s.LogSize = "1KB" },
		"host.eventSize": func(s *Settings) { s.EventSize = "1KB" },
		"host.eventKeep": func(s *Settings) { s.EventKeep = 101 },
	} {
		s := r.State().Settings
		change(&s)
		var problems config.Problems
		if err := r.SaveSettings(s); !errors.As(err, &problems) || problems[0].Field != strings.TrimSpace(field) {
			t.Errorf("%s 沒有擋下來：%v", field, err)
		}
	}
	s := r.State().Settings
	s.StopWait, s.LogRuns, s.LogSize, s.EventSize, s.EventKeep = "0s", 2, "500 kb", "2MB", 9
	if err := r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if wait, runs, size := r.Limits(); wait != 0 || runs != 2 || size != 500_000 {
		t.Errorf("存進去的是 %v %d %d", wait, runs, size)
	}
	if size, keep := r.EventLimits(); size != 2_000_000 || keep != 9 {
		t.Errorf("事件存進去的是 %d %d", size, keep)
	}
}

// 只能手動改檔案的，寫錯時換回預設值。留著錯的話，「設定」頁會一直存不進去
func TestWrongEventSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(file, []byte(`{"schema":1,"settings":{"checkEvery":"2s","keepChoice":"30s","rememberAfter":"10s","eventSize":"很大","eventKeep":-1},"projects":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if size, keep := r.EventLimits(); size != 1_000_000 || keep != 3 {
		t.Errorf("得到 %d %d", size, keep)
	}
	if err := r.SaveSettings(r.State().Settings); err != nil {
		t.Errorf("照原樣要存得進去：%v", err)
	}
}

func TestMissing(t *testing.T) {
	web, back := Server{Path: "web", Front: true}, Server{Path: "api", Label: "api"}
	skip, away := back, back
	skip.Skip, away.Away = true, true
	on := func(key, state string, paths ...string) Copy {
		c := Copy{Key: key}
		for _, path := range paths {
			c.Servers = append(c.Servers, CopyServer{Path: path, State: state})
		}
		return c
	}
	both, folders := []Server{web, back}, []Folder{{Key: "main"}, {Key: "fix-cart"}}
	for name, c := range map[string]struct {
		p    ProjectState
		want string
	}{
		"都沒開":        {ProjectState{Project: Project{Servers: both}, Now: "main", Folders: folders}, "web api"},
		"後端自己開了":     {ProjectState{Project: Project{Servers: both}, Now: "main", Folders: folders, Copies: []Copy{on("main", "running", "api")}}, "web"},
		"前端正在啟動":     {ProjectState{Project: Project{Servers: both}, Now: "main", Folders: folders, Copies: []Copy{on("main", "starting", "web")}}, "api"},
		"後端不一起啟動":    {ProjectState{Project: Project{Servers: []Server{web, skip}}, Now: "main", Folders: folders}, "web"},
		"後端用別台主機":    {ProjectState{Project: Project{Servers: []Server{web, away}}, Now: "main", Folders: folders}, "web"},
		"分支用主資料夾的後端": {ProjectState{Project: Project{Servers: both}, Now: "fix-cart", Folders: folders, Copies: []Copy{on("main", "running", "web", "api"), on("fix-cart", "running", "web")}}, ""},
		"兩邊都沒有後端":    {ProjectState{Project: Project{Servers: both}, Now: "fix-cart", Folders: folders, Copies: []Copy{on("fix-cart", "running", "web")}}, "api"},
		"資料夾不見了":     {ProjectState{Project: Project{Servers: both}, Now: "main"}, ""},
		"開關關掉":       {ProjectState{Project: Project{Servers: both, Off: true}, Now: "main", Folders: folders}, ""},
	} {
		if got := missing(c.p); got == nil || strings.Join(got, " ") != c.want {
			t.Errorf("%s：得到 %v，要的是 %q", name, got, c.want)
		}
	}
}

func TestStateMissing(t *testing.T) {
	main := disk(t)
	r := open(t)
	web, api := server(main, "", "web", 3000, 1), server(main, "", "api", 5000, 2)
	set(t, r, web, api)
	set(t, r, api)
	if got := r.State().project(t, "shop").Missing; !slices.Equal(got, []string{"web"}) {
		t.Errorf("前端停掉了，要能再啟動，得到 %v", got)
	}
}

// 資料夾刪掉，或外接硬碟沒有插。
func TestFolderGone(t *testing.T) {
	main := disk(t)
	r := open(t)
	now := time.Now()
	r.now = func() time.Time { return now }
	set(t, r, server(main, "", "web", 3000, 1))
	set(t, r)
	if r.State().project(t, "shop").Gone {
		t.Fatal("資料夾還在")
	}
	if err := os.Rename(main, main+"-moved"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(lookAgain + time.Second)
	if p := r.State().project(t, "shop"); !p.Gone || len(p.Missing) > 0 {
		t.Errorf("要留在清單上，說找不到資料夾，也不能啟動：%+v", p)
	}
	if err := os.Rename(main+"-moved", main); err != nil {
		t.Fatal(err)
	}
	if now = now.Add(lookAgain + time.Second); r.State().project(t, "shop").Gone {
		t.Error("資料夾回來之後要恢復")
	}
}

// 讀每個專案的資料夾很花時間，畫面又一直在問，所以短時間內用上次讀到的。
func TestLookIsRemembered(t *testing.T) {
	main := disk(t)
	r := open(t)
	now := time.Now()
	r.now = func() time.Time { return now }
	set(t, r, server(main, "", "web", 3000, 1))
	folders := func() int { return len(r.State().project(t, "shop").Folders) }
	if folders() != 2 {
		t.Fatalf("剛出現的專案馬上就要看得到每一份，得到 %d", folders())
	}
	if err := os.RemoveAll(filepath.Join(main, ".git", "worktrees", "fix-cart")); err != nil {
		t.Fatal(err)
	}
	if folders() != 2 {
		t.Error("才剛讀過，不要再讀一次")
	}
	if now = now.Add(lookAgain + time.Second); folders() != 1 {
		t.Error("過一陣子要重讀，才會發現分支刪掉了")
	}
}

func TestOpenToNetwork(t *testing.T) {
	main := disk(t)
	r := open(t)
	set(t, r, server(main, "", "web", 3000, 1, any4), server(main, "", "api", 5000, 2, local4, local6))
	servers := r.State().project(t, "shop").Copies[0].Servers
	if web, api := servers[0], servers[1]; !web.Open || api.Open {
		t.Errorf("開在所有位址的才算開給整個網路：前端 %v、後端 %v", web.Open, api.Open)
	}
}

func TestTogether(t *testing.T) {
	r := open(t)
	set(t, r, server("/shop", "", "web", 3000, 1), server("/search", "", "web", 5200, 2), server("/iam", "", "web", 5276, 3), server("/blog", "", "web", 4000, 4))
	shop, search, iam, blog := id(t, r, "shop"), id(t, r, "search"), id(t, r, "iam"), id(t, r, "blog")
	with := func(name string, ids ...string) {
		t.Helper()
		if err := edit(t, r, name, func(p *Project) { p.With = ids }); err != nil {
			t.Fatal(err)
		}
	}
	with("shop", search, shop, "沒有這個", search)
	if got := r.State().project(t, "shop").With; !slices.Equal(got, []string{search}) {
		t.Errorf("自己、不存在的、重複的都不要留，得到 %v", got)
	}
	with("search", iam)
	with("iam", shop) // 繞一圈也不能卡住
	if got := r.Together(shop); !slices.Equal(got, []string{search, iam}) {
		t.Errorf("一起啟動的專案自己還有要一起啟動的，也要算進來，得到 %v", got)
	}
	if got := r.Together(blog); len(got) != 0 {
		t.Errorf("沒有設定的得到 %v", got)
	}
	set(t, r)
	if err := r.Forget(search); err != nil {
		t.Fatal(err)
	}
	if got := r.State().project(t, "shop").With; got == nil || len(got) != 0 {
		t.Errorf("專案移除之後，別人的設定也要拿掉，得到 %v", got)
	}
}

// 前端和後端不用分。只有一個就叫伺服器，有好幾個時資料夾名稱最好認。
func TestServerTitle(t *testing.T) {
	titles := func(folder string, servers ...string) string {
		p := Project{Folder: folder}
		for i, path := range servers {
			p.Servers = append(p.Servers, Server{Path: path, Front: i == 0})
		}
		var out []string
		for _, s := range p.Servers {
			out = append(out, p.ServerTitle(s).String())
		}
		return strings.Join(out, "、")
	}
	for want, got := range map[string]string{
		"伺服器":                   titles("/work/shop", "src/web"),
		"web、Shop.Api":          titles("/work/shop", "src/web", "src/server/Shop.Api"),
		"shop、api":              titles(`C:\work\shop`, ".", "api"), // container 裡的指令也看得到 Windows 的資料夾
		"a/server、b/server、web": titles("/work/shop", "a/server", "b/server", "web"),
	} {
		if got != want {
			t.Errorf("得到 %s，要的是 %s", got, want)
		}
	}
}
