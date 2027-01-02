package registry

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/project"
	"devdomain/internal/host/scan"
)

const any4, any6, local4, local6 = "0.0.0.0", "::", "127.0.0.1", "::1"

// server 是一個正在跑的 server。started 也當成 PID，方便分辨。
func server(main, copy, path string, port, started int, addrs ...string) Running {
	r := Running{
		Process: scan.Process{PID: started, Started: int64(started)},
		Place:   project.Place{Main: main, Copy: copy, Root: main + copy, Branch: "b-" + copy, Server: path},
		Look:    project.Look{Front: path == "web"}, Port: port,
	}
	for _, a := range addrs {
		r.Addrs = append(r.Addrs, netip.MustParseAddr(a))
	}
	if len(addrs) == 0 {
		r.Addrs = []netip.Addr{netip.MustParseAddr(local4)}
	}
	return r
}

func open(t *testing.T) *Registry {
	t.Helper()
	r, err := Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.shares = true                      // 照 Windows 的規則測，每個系統的結果才會一樣
	r.data.Settings.RememberAfter = "0s" // 一出現就記住，跑多久才記住另外測
	return r
}

func set(t *testing.T, r *Registry, running ...Running) {
	t.Helper()
	if err := r.Set(running, nil); err != nil {
		t.Fatal(err)
	}
}

func id(t *testing.T, r *Registry, name string) string {
	t.Helper()
	for _, p := range r.State().Projects {
		if p.Name == name {
			return p.ID
		}
	}
	t.Fatalf("沒有 %s 這個專案", name)
	return ""
}

func edit(t *testing.T, r *Registry, name string, change func(*Project)) error {
	t.Helper()
	for _, p := range r.State().Projects {
		if p.Name == name {
			next := Project{ID: p.ID, Name: p.Name, Redirect: p.Redirect, Off: p.Off, Group: p.Group, Servers: slices.Clone(p.Servers)}
			change(&next)
			return r.Save(next)
		}
	}
	t.Fatalf("沒有 %s 這個專案", name)
	return nil
}

func reach(r *Registry, host string) string {
	route := r.Route(host)
	if route.Kind != Found {
		return map[Kind]string{Missing: "missing", Stopped: "stopped", Off: "off", Starting: "starting"}[route.Kind]
	}
	return route.Target.Addrs[0]
}

// 主資料夾和 fix-cart 都開了前端和後端，另外還有一個只有後端的專案。
func everything() []Running {
	return []Running{
		server("/w/shop", "", "web", 3000, 1), server("/w/shop", "", "api", 5000, 2),
		server("/w/shop", "fix-cart", "web", 3006, 3), server("/w/shop", "fix-cart", "api", 5006, 4),
		server("/w/search", "", "src", 5200, 5),
	}
}

func TestDomains(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	for host, want := range map[string]string{
		"shop.localhost":              "127.0.0.1:3000",
		"SHOP.localhost:8443":         "127.0.0.1:3000",
		"api.shop.localhost":          "127.0.0.1:5000",
		"shop-fix-cart.localhost":     "127.0.0.1:3006",
		"api.shop-fix-cart.localhost": "127.0.0.1:5006",
		"shop-main.localhost":         "127.0.0.1:3000",
		"search.localhost":            "127.0.0.1:5200",
		"shop-gone.localhost":         "stopped",
		"nope.shop.localhost":         "missing",
		"nope.localhost":              "missing",
		"a.b.shop.localhost":          "missing",
		"shop.test":                   "missing",
	} {
		if got := reach(r, host); got != want {
			t.Errorf("%s 接到 %s，要的是 %s", host, got, want)
		}
	}
	if err := r.Use(id(t, r, "shop"), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	if got := reach(r, "shop-main.localhost"); got != "127.0.0.1:3000" {
		t.Errorf("切換之後，主資料夾的網址要維持接到主資料夾，現在接到 %s", got)
	}
	if err := edit(t, r, "shop", func(p *Project) { p.Off = true }); err != nil {
		t.Fatal(err)
	}
	if got := reach(r, "api.shop.localhost"); got != "off" {
		t.Errorf("關掉的專案接到 %s", got)
	}
}

// 打開不存在的網域時，提示頁要列出目前有哪些。
func TestListDomains(t *testing.T) {
	r := open(t)
	blog := server("/w/blog", "", "web", 3001, 3)
	set(t, r, server("/w/shop", "", "web", 3000, 1), server("/w/shop", "", "api", 5000, 2), blog)
	set(t, r, blog)
	if got := strings.Join(r.Domains(), " "); got != "blog.localhost shop.localhost api.shop.localhost" {
		t.Errorf("在跑的要在前面，得到 %s", got)
	}
	if err := edit(t, r, "shop", func(p *Project) { p.Off = true }); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.Domains(), " "); got != "blog.localhost" {
		t.Errorf("關掉的不用列，得到 %s", got)
	}
}

func TestCurrent(t *testing.T) {
	r := open(t)
	all := everything()
	want := func(step, web, api string) {
		t.Helper()
		if got := reach(r, "shop.localhost"); got != web {
			t.Errorf("%s：前端接到 %s，要的是 %s", step, got, web)
		}
		if got := reach(r, "api.shop.localhost"); got != api {
			t.Errorf("%s：後端接到 %s，要的是 %s", step, got, api)
		}
	}
	set(t, r, all...)
	want("沒選過", "127.0.0.1:3000", "127.0.0.1:5000")
	if err := r.Use(id(t, r, "shop"), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	want("選了分支", "127.0.0.1:3006", "127.0.0.1:5006")
	set(t, r, all[0], all[1], all[2])
	want("分支沒開後端", "127.0.0.1:3006", "127.0.0.1:5000")
	clock := time.Now()
	r.now = func() time.Time { return clock }
	set(t, r, all[0], all[1])
	want("分支停掉", "127.0.0.1:3000", "127.0.0.1:5000")
	set(t, r, all...)
	want("分支只是重開", "127.0.0.1:3006", "127.0.0.1:5006")
	set(t, r, all[0], all[1])
	clock = clock.Add(31 * time.Second)
	set(t, r, all[0], all[1])
	set(t, r, all...)
	want("停掉超過 30 秒才重開，不會自己切過去", "127.0.0.1:3000", "127.0.0.1:5000")
	set(t, r, all[2], all[3])
	want("只剩分支", "127.0.0.1:3006", "127.0.0.1:5006")
	set(t, r)
	want("全部停掉", "stopped", "stopped")
	if err := r.Use(id(t, r, "shop"), "fix-cart"); err == nil {
		t.Error("沒有在跑的不能選")
	}

	s := r.State().Settings
	s.KeepChoice = NoLimit
	if err := r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	set(t, r, all...)
	if err := r.Use(id(t, r, "shop"), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	set(t, r, all[0], all[1])
	want("一直記得時，分支停著先用主資料夾", "127.0.0.1:3000", "127.0.0.1:5000")
	clock = clock.AddDate(0, 1, 0)
	set(t, r, all[0], all[1])
	set(t, r, all...)
	want("過了一個月再開，還是選的那一份", "127.0.0.1:3006", "127.0.0.1:5006")
}

func TestSameFolderTwice(t *testing.T) {
	r := open(t)
	usual, extra := server("/w/shop", "", "web", 3000, 9), server("/w/shop", "", "web", 3816, 1)
	set(t, r, usual)
	set(t, r, extra, usual)
	if got := reach(r, "shop.localhost"); got != "127.0.0.1:3000" {
		t.Errorf("要用開在平常 port 的那一個，現在是 %s", got)
	}
	if got := r.State().Projects[0].Copies[0].Servers[0].Ports; !slices.Equal(got, []int{3000, 3816}) {
		t.Errorf("兩個 port 都要列出來，平常的在前面：%v", got)
	}
	set(t, r, extra)
	if got := reach(r, "shop.localhost"); got != "127.0.0.1:3816" {
		t.Errorf("只剩另一個時要用另一個，現在是 %s", got)
	}
}

func TestLearnUsualPort(t *testing.T) {
	r := open(t)
	usual := func() int { return r.State().Projects[0].Servers[0].Port }
	see := func(port int) { set(t, r, server("/w/shop", "", "web", port, port)) }
	see(3816)
	if usual() != 3816 {
		t.Errorf("第一次看到的先當作平常的，得到 %d", usual())
	}
	set(t, r, server("/w/shop", "fix-cart", "web", 5173, 1))
	if usual() != 3816 {
		t.Errorf("分支開的不算，得到 %d", usual())
	}
	see(3000)
	see(3817)
	see(8080)
	if usual() != 3000 {
		t.Errorf("看到常見的 port 要改用，而且只改一次，得到 %d", usual())
	}
	if err := edit(t, r, "shop", func(p *Project) { p.Servers[0].Port = 3816 }); err != nil {
		t.Fatal(err)
	}
	see(3000)
	if usual() != 3816 {
		t.Errorf("使用者填過就不能再改，得到 %d", usual())
	}
	written := server("/w/other", "", "web", 3000, 1)
	written.Look.Port = 4100
	set(t, r, written)
	if got := r.State().Projects[0].Servers[0].Port; got != 4100 {
		t.Errorf("檔案裡寫的優先，得到 %d", got)
	}
}

func TestPorts(t *testing.T) {
	numbers := func(r *Registry) (out []int) {
		for _, p := range r.Ports() {
			out = append(out, p.Number)
		}
		return out
	}
	r := open(t)
	set(t, r, server("/w/shop", "", "web", 3000, 1, any6), server("/w/shop", "", "api", 5000, 2, local4, local6))
	if got := numbers(r); !slices.Equal(got, []int{3000}) {
		t.Errorf("只接手開在所有位址的，得到 %v", got)
	}
	if p := r.Ports()[0]; p.Target.Addrs[0] != "127.0.0.2:3000" || p.Redirect != "" {
		t.Errorf("接手之後要從 127.0.0.2 連，不然會連到自己：%+v", p)
	}
	if err := edit(t, r, "shop", func(p *Project) { p.Redirect = true }); err != nil {
		t.Fatal(err)
	}
	if got := r.Ports()[0].Redirect; got != "shop.localhost" {
		t.Errorf("自動轉址要轉到 shop.localhost，得到 %q", got)
	}

	branch := []Running{server("/w/shop", "fix-cart", "web", 3006, 3, any4), server("/w/shop", "fix-cart", "api", 5006, 4)}
	set(t, r, branch...)
	if got := numbers(r); got != nil {
		t.Errorf("只有分支在跑、也沒選過時，不能佔住平常的 port，得到 %v", got)
	}
	if err := r.Use(id(t, r, "shop"), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	if got := numbers(r); !slices.Equal(got, []int{3000, 5000}) {
		t.Errorf("選了分支之後要接手平常的 port，得到 %v", got)
	}
	if got := reach(r, "localhost:3000"); got != "127.0.0.2:3006" {
		t.Errorf("localhost:3000 要接到分支，得到 %s", got)
	}
	if err := edit(t, r, "shop", func(p *Project) { p.Off = true }); err != nil {
		t.Fatal(err)
	}
	if got := numbers(r); got != nil {
		t.Errorf("關掉的專案不能接手，得到 %v", got)
	}

	r = open(t)
	r.shares = false
	set(t, r, server("/w/shop", "", "web", 3000, 1, any4))
	if got := numbers(r); got != nil {
		t.Errorf("Linux 和 macOS 接不了手別人開的 port，不要試，得到 %v", got)
	}
}

func TestTwoProjectsSamePort(t *testing.T) {
	r := open(t)
	set(t, r, server("/w/a", "", "web", 3000, 1, any4), server("/w/b", "", "web", 3000, 2, any4))
	set(t, r, server("/w/a", "x", "web", 3006, 3, any4), server("/w/b", "", "web", 3000, 2, any4))
	if err := r.Use(id(t, r, "a"), "x"); err != nil {
		t.Fatal(err)
	}
	if got := r.Ports(); len(got) != 1 || got[0].Target.Addrs[0] != "127.0.0.2:3000" {
		t.Errorf("真的開在 3000 的優先，得到 %+v", got)
	}
}

func TestFrontGetsMainDomain(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Shop", "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Shop", "web", "package.json"), []byte(`{"dependencies":{"vite":"8"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := open(t)
	main := filepath.Join(root, "Shop")
	set(t, r, server(main, "", "src/Shop.Control.Api", 5000, 1))
	if got := reach(r, "shop.localhost") + " " + reach(r, "api.shop.localhost"); got != "missing 127.0.0.1:5000" {
		t.Errorf("前端還沒開時，後端就要叫 api：%s", got)
	}
	set(t, r, server(main, "", "src/Shop.Control.Api", 5000, 1), server(main, "", "src/Shop.Runtime.Api", 5025, 2), server(main, "", "web", 5173, 3))
	for host, want := range map[string]string{"shop.localhost": "127.0.0.1:5173", "api.shop.localhost": "127.0.0.1:5000", "runtime.shop.localhost": "127.0.0.1:5025"} {
		if got := reach(r, host); got != want {
			t.Errorf("%s 接到 %s，要的是 %s", host, got, want)
		}
	}
}

func TestFrontComesFirst(t *testing.T) {
	r := open(t)
	set(t, r, server("/w/shop", "", "z-api", 5000, 1), server("/w/shop", "", "api", 5001, 2))
	set(t, r, server("/w/shop", "", "web", 3000, 3))
	var paths []string
	for _, s := range r.State().Projects[0].Servers {
		paths = append(paths, s.Path)
	}
	if !slices.Equal(paths, []string{"web", "api", "z-api"}) {
		t.Errorf("前端要在最前面，其他照名稱排：%v", paths)
	}
}

func TestNames(t *testing.T) {
	r := open(t)
	set(t, r, server("/a/shop", "", "web", 1, 1), server("/b/Shop", "", "web", 2, 2), server("/c/DevDomain", "", "web", 3, 3))
	var names []string
	for _, p := range r.State().Projects {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{"shop", "shop-2", "devdomain-2"}) {
		t.Errorf("同名要加編號，devdomain 是管理畫面自己的：%v", names)
	}
}

func TestRemember(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	err := edit(t, r, "shop", func(p *Project) {
		p.Name, p.Redirect, p.Servers[0].Port, p.Servers[1].Label = "Store.localhost", true, 4000, "backend"
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Use(id(t, r, "store"), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	again, err := Open(r.file)
	if err != nil {
		t.Fatal(err)
	}
	set(t, again, everything()...)
	p := again.State().Projects[0]
	if p.Name != "store" || !p.Redirect || p.Servers[0].Port != 4000 || p.Servers[1].Label != "backend" {
		t.Errorf("設定沒有留下來：%+v", p)
	}
	if p.Now != "main" || p.Picked {
		t.Errorf("目前使用哪一份不能留下來：%+v", p)
	}
	if err := again.Forget(p.ID); err != nil {
		t.Fatal(err)
	}
	set(t, again)
	if n := len(again.State().Projects); n != 1 {
		t.Errorf("移除之後還剩 %d 個，要剩 1 個", n)
	}
}

func TestShortLivedIsForgotten(t *testing.T) {
	r := open(t)
	r.data.Settings.RememberAfter = "10s"
	clock := time.Now()
	r.now = func() time.Time { return clock }
	names := func() (out []string) {
		again, err := Open(r.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range again.State().Projects {
			for _, s := range p.Servers {
				out = append(out, p.Name+"/"+s.Path)
			}
		}
		return out
	}
	web, tests := server("/w/shop", "", "web", 3000, 1), server("/w/shop", "", "tests", 41234, 2)
	set(t, r, web, tests, server("/w/tool", "", ".", 41235, 3))
	if got := reach(r, "tool.localhost"); got != "127.0.0.1:41235" {
		t.Errorf("在跑的時候要馬上能用，得到 %s", got)
	}
	clock = clock.Add(5 * time.Second)
	set(t, r, web)
	if p := r.State().Projects; len(p) != 1 || len(p[0].Servers) != 1 || p[0].Servers[0].Path != "web" {
		t.Errorf("跑測試時短暫開的不要記住：%+v", p)
	}
	if got := names(); got != nil {
		t.Errorf("還沒跑滿 10 秒，不用寫進檔案：%v", got)
	}
	clock = clock.Add(6 * time.Second)
	set(t, r, web)
	set(t, r)
	if got := names(); !slices.Equal(got, []string{"shop/web"}) {
		t.Errorf("跑超過 10 秒的要記住：%v", got)
	}
	set(t, r, tests)
	if err := edit(t, r, "shop", func(p *Project) { p.Redirect = true }); err != nil {
		t.Fatal(err)
	}
	set(t, r)
	if got := names(); !slices.Equal(got, []string{"shop/web", "shop/tests"}) && !slices.Equal(got, []string{"shop/tests", "shop/web"}) {
		t.Errorf("使用者改過設定的要記住：%v", got)
	}
}

func TestAskAfter(t *testing.T) {
	for saved, want := range map[string]time.Duration{
		`"checkEvery":"2s"`: 3 * time.Second, // 舊的設定檔沒有這一項
		`"askAfter":"1m"`:   time.Minute,
		`"askAfter":"0s"`:   0,
		`"askAfter":"三秒"`:   3 * time.Second, // 只能手動改檔案，打錯字時不能變成馬上去問
		`"askAfter":"2h"`:   3 * time.Second,
	} {
		file := filepath.Join(t.TempDir(), "projects.json")
		if err := os.WriteFile(file, []byte(`{"schema":1,"settings":{`+saved+`},"projects":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := Open(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.AskAfter(); got != want {
			t.Errorf("%s 得到 %v，要的是 %v", saved, got, want)
		}
		if err := r.SaveSettings(r.State().Settings); err != nil {
			t.Errorf("設定檔寫 %s 時，「設定」頁存不進去：%v", saved, err)
		}
	}
}

func TestNoLimits(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(file, []byte(`{"schema":1,"settings":{"keepChoice":"off","startWait":"off","logRuns":-1,"eventKeep":-1},"projects":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	limit, said := r.StartWait()
	_, runs, _ := r.Limits()
	_, events := r.EventLimits()
	if limit != Forever || said != "off" || runs != 0 || events != 0 {
		t.Errorf("得到 %v %q %d %d", limit, said, runs, events)
	}
	s := r.State().Settings
	if err := r.SaveSettings(s); err != nil || r.State().Settings != s {
		t.Errorf("存一次之後不一樣：%v %+v", err, r.State().Settings)
	}
	s.StartWait, s.KeepChoice, s.LogRuns = "45m", "2h", 500 // 超過原本的上限
	if err := r.SaveSettings(s); err != nil {
		t.Error(err)
	}
}

// 手動改檔案寫錯的那一項換回預設值，不能當成 0，也不能讓「設定」頁存不進去。
func TestWrongSettingsInFile(t *testing.T) {
	usual := DefaultSettings()
	for saved, get := range map[string]func(Settings) (got, want any){
		`"checkEvery":"快"`:       func(s Settings) (any, any) { return s.CheckEvery, usual.CheckEvery },
		`"keepChoice":"4000d"`:   func(s Settings) (any, any) { return s.KeepChoice, usual.KeepChoice },
		`"rememberAfter":"很久"`:   func(s Settings) (any, any) { return s.RememberAfter, usual.RememberAfter },
		`"stopWait":"三秒"`:        func(s Settings) (any, any) { return s.StopWait, usual.StopWait },
		`"startWait":"1s"`:       func(s Settings) (any, any) { return s.StartWait, usual.StartWait },
		`"copySize":"1"`:         func(s Settings) (any, any) { return s.CopySize, usual.CopySize },
		`"logRuns":0`:            func(s Settings) (any, any) { return s.LogRuns, usual.LogRuns },
		`"logSize":"大"`:          func(s Settings) (any, any) { return s.LogSize, usual.LogSize },
		`"eventKeep":-2`:         func(s Settings) (any, any) { return s.EventKeep, usual.EventKeep },
		`"lookDepth":99`:         func(s Settings) (any, any) { return s.LookDepth, usual.LookDepth },
		`"containerEvery":"1ms"`: func(s Settings) (any, any) { return s.ContainerEvery, usual.ContainerEvery },
	} {
		file := filepath.Join(t.TempDir(), "projects.json")
		if err := os.WriteFile(file, []byte(`{"schema":1,"settings":{`+saved+`},"projects":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		r, err := Open(file)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := get(r.State().Settings); got != want {
			t.Errorf("%s 得到 %v，要的是 %v", saved, got, want)
		}
		if err := r.SaveSettings(r.State().Settings); err != nil {
			t.Errorf("設定檔寫 %s 時，「設定」頁存不進去：%v", saved, err)
		}
	}
}

func TestBrokenFileIsKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(file, []byte("{壞掉"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	set(t, r, everything()...)
	if b, err := os.ReadFile(file + ".broken"); err != nil || string(b) != "{壞掉" {
		t.Errorf("壞掉的檔案要留一份：%v %s", err, b)
	}
}

func TestSaveRejects(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	for field, change := range map[string]func(*Project){
		"name":             func(p *Project) { p.Name = "search" },
		"name ":            func(p *Project) { p.Name = "購物車" },
		"name  ":           func(p *Project) { p.Name = "devdomain" },
		"servers[0].port":  func(p *Project) { p.Servers[0].Port = 70000 },
		"servers[1].label": func(p *Project) { p.Servers[1].Label = "" },
		"servers[0].env":   func(p *Project) { p.Servers[0].Env = "JAVA_HOME" },
	} {
		err := edit(t, r, "shop", change)
		var problems config.Problems
		if !errors.As(err, &problems) || problems[0].Field != strings.TrimSpace(field) || problems[0].Message == "" {
			t.Errorf("%s 沒有擋下來：%v", field, err)
		}
	}
	if err := r.SaveSettings(Settings{CheckEvery: "很久", KeepChoice: "30s", RememberAfter: "10s"}); err == nil {
		t.Error("看不懂的時間沒有擋下來")
	}
	if err := r.SaveSettings(Settings{CheckEvery: "2s", KeepChoice: "30s", RememberAfter: "10s"}); err != nil || r.State().Settings.CheckEvery != "2s" {
		t.Errorf("存不進去：%v", err)
	}
}

func TestRewrites(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	for host, want := range map[string]map[string]string{
		"shop.localhost": {
			"localhost:3000": "shop.localhost", "localhost:5000": "api.shop.localhost", "127.0.0.1:5000": "api.shop.localhost",
			"localhost:5006": "api.shop-fix-cart.localhost", "localhost:5200": "search.localhost",
		},
		"shop-fix-cart.localhost": {"localhost:5000": "api.shop-fix-cart.localhost", "localhost:5200": "search.localhost"},
		"nope.localhost":          {"localhost:5000": ""},
	} {
		got := r.Rewrites(host)
		for from, to := range want {
			if got[from] != to {
				t.Errorf("在 %s，%s 換成 %q，要的是 %q", host, from, got[from], to)
			}
		}
	}
}

func TestOrigin(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	for from, want := range map[string]string{
		"https://shop.localhost":               "http://localhost:3000",
		"https://shop-fix-cart.localhost:8443": "http://localhost:3000",
		"https://api.shop.localhost":           "http://localhost:5000",
		"http://localhost:3006":                "http://localhost:3000",
		"http://localhost:3000":                "http://localhost:3000",
		"http://localhost:9999":                "http://localhost:9999",
		"https://nope.localhost":               "https://nope.localhost",
	} {
		if got := r.Origin(from); got != want {
			t.Errorf("%s 平常的網址是 %s，要的是 %s", from, got, want)
		}
	}
}

func TestUnknownAndAssign(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	loose := Running{Process: scan.Process{PID: 77, Started: 70, Command: "dotnet Shop.dll"}, Port: 5816, Addrs: []netip.Addr{netip.MustParseAddr(local4)}}
	update := func() {
		t.Helper()
		if err := r.Set(everything(), []Running{loose}); err != nil {
			t.Fatal(err)
		}
	}
	update()
	if u := r.State().Unknown; len(u) != 1 || u[0] != (Unknown{PID: 77, Port: 5816, Command: "dotnet Shop.dll", Hidden: true}) {
		t.Fatalf("認不出專案的要列出來：%+v", u)
	}
	if err := r.Assign(77, id(t, r, "shop"), "api"); err != nil {
		t.Fatal(err)
	}
	if got := reach(r, "api.shop-5816.localhost"); got != "127.0.0.1:5816" || len(r.State().Unknown) != 0 {
		t.Errorf("指定之後接到 %s，還剩 %v", got, r.State().Unknown)
	}
	loose.Process.Started = 71 // 同一個 PID 換了別的程式
	update()
	if len(r.State().Unknown) != 1 {
		t.Error("程式換掉之後，之前指定的不能算")
	}
}

func TestForgottenWhileRunning(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	// 移除之後、下一次檢查之前，頁面還是會送請求進來，不能當掉
	r.data.Projects[0].Servers = nil
	r.Rewrites("search.localhost")
	r.Origin("http://localhost:3006")
	r.State()
	if err := r.Forget(r.data.Projects[0].ID); err != nil {
		t.Fatal(err)
	}
	r.Rewrites("search.localhost")
	r.Origin("http://localhost:3006")
	if got := reach(r, "shop.localhost"); got != "missing" {
		t.Errorf("移除之後接到 %s", got)
	}
}

func TestConflict(t *testing.T) {
	r := open(t)
	set(t, r, everything()...)
	if err := r.Use(id(t, r, "shop"), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	r.SetBlocked(map[int]bool{5000: true})
	if got := r.State().Projects[0].Conflicts; len(got) != 1 || got[0].Port != 5000 || got[0].By != "主資料夾" || got[0].PID != 2 {
		t.Errorf("要說出是誰佔住：%+v", got)
	}
}
