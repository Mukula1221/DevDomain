package registry

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/host/scan"
)

const webProject = `<Project Sdk="Microsoft.NET.Sdk.Web"></Project>`

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func add(t *testing.T, r *Registry, n Addition) (id, server string) {
	t.Helper()
	got, err := r.Add(n)
	if err != nil {
		t.Fatalf("%+v：%v", n, err)
	}
	return got.Project, got.Server
}

func inspect(t *testing.T, r *Registry, folder string) Proposal {
	t.Helper()
	p, err := r.Inspect(folder)
	if err != nil {
		t.Fatalf("%s：%v", folder, err)
	}
	return p
}

func TestAddProject(t *testing.T) {
	main := disk(t)
	r := open(t)
	web := filepath.Join(main, "web")
	want := Proposal{Name: "shop", Server: "web", Domain: "shop", Command: "npm run dev", Inside: []string{}}
	if got := inspect(t, r, `"`+web+`"`); !reflect.DeepEqual(got, want) { // 檔案總管的「複製路徑」會加引號
		t.Errorf("得到 %+v，要的是 %+v", got, want)
	}
	if n := len(r.State().Projects); n != 0 {
		t.Fatalf("只是看看，不能加進清單，現在有 %d 個", n)
	}

	id, server := add(t, r, Addition{Folder: web, Name: "My-Shop.localhost"})
	again, err := Open(r.file) // 重新啟動之後還在
	if err != nil {
		t.Fatal(err)
	}
	p := again.State().project(t, "my-shop")
	if p.ID != id || server != "web" || p.Folder != main || len(p.Servers) != 1 || !p.Servers[0].Front || p.Servers[0].Command != "" {
		t.Errorf("得到 %+v。猜得到的指令不用記，專案改了才會跟著變", p.Project)
	}
	if list, err := r.Plan(id, "main", nil); err != nil || paths(list) != "/web:npm run dev" {
		t.Errorf("加好就能啟動，得到 %q %v", paths(list), err)
	}
}

// 選的是某個分支的資料夾，要啟動的就是那個分支。
func TestAddFromWorktree(t *testing.T) {
	main := disk(t)
	r := open(t)
	got, err := r.Add(Addition{Folder: filepath.Join(filepath.Dir(main), "shop.worktrees", "fix-cart", "web")})
	if err != nil || got.Copy != "fix-cart" || got.Server != "web" {
		t.Errorf("得到 %+v %v", got, err)
	}
	if list, err := r.Plan(got.Project, got.Copy, []string{got.Server}); err != nil || paths(list) != "fix-cart/web:npm run dev" {
		t.Errorf("得到 %q %v", paths(list), err)
	}
}

// 前端和後端會分兩次加，後端的網域前面多一段。
func TestAddSecondServer(t *testing.T) {
	main := disk(t)
	r := open(t)
	id, _ := add(t, r, Addition{Folder: filepath.Join(main, "web")})
	api := filepath.Join(main, "api")
	if got := inspect(t, r, api); got.Project != id || got.Name != "shop" || got.Domain != "api.shop" || got.Command != "dotnet run" {
		t.Errorf("得到 %+v", got)
	}
	if same, server := add(t, r, Addition{Folder: api, Port: 5816, Name: "別的名稱", Command: "dotnet run"}); same != id || server != "api" {
		t.Errorf("要加到同一個專案，得到 %s %s", same, server)
	}
	if s := r.State().project(t, "shop").Servers; len(s) != 2 || s[1].Port != 5816 || !s[1].Sure || s[1].Command != "" {
		t.Errorf("得到 %+v", s)
	}

	add(t, r, Addition{Folder: api, Command: "dotnet watch"})
	if got := inspect(t, r, api); !got.Known || got.Command != "dotnet watch" {
		t.Errorf("已經在清單上的要說，得到 %+v", got)
	}
	if s := r.State().project(t, "shop").Servers; len(s) != 2 || s[1].Command != "dotnet watch" || s[1].Port != 5816 {
		t.Errorf("再加一次是改啟動指令，其他不動，得到 %+v", s)
	}
}

// 用系統管理員身分開的認不出專案。加進來之後網域不能突然打不開。
func TestAddKeepsRunningServer(t *testing.T) {
	main := disk(t)
	r := open(t)
	loose := server("", "", "", 5816, 1)
	loose.Process = scan.Process{PID: 77, Started: 1, Command: "dotnet Shop.dll"}
	if err := r.Set(nil, []Running{loose}); err != nil {
		t.Fatal(err)
	}
	if u := r.State().Unknown; len(u) != 1 || !u[0].Hidden {
		t.Errorf("看不到資料夾的要說明，得到 %+v", u)
	}
	id, path := add(t, r, Addition{Folder: filepath.Join(main, "api"), Port: 5816})
	if route := r.RouteTo(id, path); route.Kind != Found || !strings.HasSuffix(route.Target.Addrs[0], ":5816") {
		t.Errorf("還開著的要接得到，得到 %+v", route)
	}
	if u := r.State().Unknown; len(u) != 0 {
		t.Errorf("已經知道是誰的，不用再列，得到 %+v", u)
	}

	// 前端也是別處開的。兩個都算主資料夾的，畫面才不會說其中一個沒有在跑
	front := server("", "", "", 3816, 2)
	front.Process = scan.Process{PID: 78, Started: 2, Command: "node start.js"}
	if err := r.Set(nil, []Running{loose, front}); err != nil {
		t.Fatal(err)
	}
	add(t, r, Addition{Folder: filepath.Join(main, "web"), Port: 3816})
	if p := r.State().project(t, "shop"); p.Now != "main" || len(p.Copies) != 1 || len(p.Copies[0].Servers) != 2 {
		t.Errorf("得到 %s %+v", p.Now, p.Copies)
	}
	if err := r.Set(nil, nil); err != nil {
		t.Fatal(err)
	}
	if list, err := r.Plan(id, "main", nil); err != nil || paths(list) != "/web:npm run dev /api:dotnet run" {
		t.Errorf("停掉之後就能從這裡啟動，得到 %q %v", paths(list), err)
	}
}

// 選到專案的最上層時，列出裡面可以啟動的。
func TestInspectWholeProject(t *testing.T) {
	main := disk(t)
	write(t, filepath.Join(main, "api", "Shop.Api.csproj"), webProject)
	write(t, filepath.Join(main, "src", "Shop.Core", "Shop.Core.csproj"), `<Project Sdk="Microsoft.NET.Sdk"></Project>`)
	got := inspect(t, open(t), main)
	want := []string{filepath.Join(main, "api"), filepath.Join(main, "web")}
	if got.Server != "." || got.Command != "" || !slices.Equal(got.Inside, want) {
		t.Errorf("得到 %+v，要列出 %v", got, want)
	}
}

func TestAddRejects(t *testing.T) {
	main := disk(t)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := open(t)
	add(t, r, Addition{Folder: filepath.Join(main, "web")})
	other := filepath.Join(filepath.Dir(main), "blog")
	write(t, filepath.Join(other, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(other, "go.mod"), "module blog\n")

	cases := map[string]struct {
		n     Addition
		field string
	}{
		"沒填":       {Addition{}, "folder"},
		"不是完整路徑":   {Addition{Folder: "shop/web"}, "folder"},
		"找不到":      {Addition{Folder: filepath.Join(main, "nope")}, "folder"},
		"不在 git 裡": {Addition{Folder: outside, Command: "npm start"}, "folder"},
		"猜不出指令":    {Addition{Folder: other}, "command"},
		"名稱不能用":    {Addition{Folder: other, Command: "go run .", Name: "我的"}, "name"},
		"名稱用過了":    {Addition{Folder: other, Command: "go run .", Name: "shop"}, "name"},
		"保留的名稱":    {Addition{Folder: other, Command: "go run .", Name: "devdomain"}, "name"},
	}
	if runtime.GOOS == "windows" { // 打開網路上的資料夾，Windows 會把登入資訊送給那台主機
		cases["網路上的資料夾"] = struct {
			n     Addition
			field string
		}{Addition{Folder: `\\nas\share\shop`, Command: "npm start"}, "folder"}
	}
	for name, c := range cases {
		_, err := r.Add(c.n)
		var ps config.Problems
		if !errors.As(err, &ps) || len(ps) != 1 || ps[0].Field != c.field {
			t.Errorf("%s：錯誤要標在 %s，得到 %v", name, c.field, err)
		}
	}
	if n := len(r.State().Projects); n != 1 {
		t.Errorf("被擋下來的不能留在清單上，現在有 %d 個", n)
	}
}

// 第一個伺服器就用使用者填的網域，不管看起來像不像網頁。之後加的前面才多一段，用資料夾名稱。
func TestAddFirstServerTakesTheDomain(t *testing.T) {
	main := disk(t)
	r := open(t)
	api := filepath.Join(main, "api")
	if got := inspect(t, r, api); got.Domain != "shop" {
		t.Errorf("加進來之前就要說對網域，得到 %s", got.Domain)
	}
	got, err := r.Add(Addition{Folder: api, Name: "store", Env: "A=1\r\nB=2\r\n"})
	if err != nil || got.Domain != "store" {
		t.Fatalf("得到 %+v %v", got, err)
	}
	web := filepath.Join(main, "web")
	if got := inspect(t, r, web); got.Domain != "web.store" {
		t.Errorf("第二個用資料夾名稱，得到 %s", got.Domain)
	}
	add(t, r, Addition{Folder: web})
	if s := r.State().project(t, "store").Servers; len(s) != 2 || s[0].Label+","+s[1].Label != "web," || s[1].Env != "A=1\nB=2" {
		t.Errorf("得到 %+v", s)
	}

	add(t, r, Addition{Folder: api, Command: "dotnet watch"})
	if s := r.State().project(t, "store").Servers[1]; s.Env != "A=1\nB=2" || s.Command != "dotnet watch" {
		t.Errorf("沒有寫環境變數就不動，得到 %+v", s)
	}
	_, err = r.Add(Addition{Folder: api, Env: "沒有等號"})
	var ps config.Problems
	if !errors.As(err, &ps) || ps[0].Field != "env" {
		t.Errorf("寫錯要標在環境變數，得到 %v", err)
	}
}

// 加錯了一個，不用整個專案刪掉重加。
func TestForgetOneServer(t *testing.T) {
	main := disk(t)
	r := open(t)
	id, _ := add(t, r, Addition{Folder: filepath.Join(main, "web")})
	add(t, r, Addition{Folder: filepath.Join(main, "api"), Command: "dotnet watch"})
	if err := r.Forget(id, "nope"); err == nil {
		t.Error("沒有這個伺服器時要說")
	}
	if err := r.Forget(id, "api"); err != nil {
		t.Fatal(err)
	}
	again, err := Open(r.file)
	if err != nil {
		t.Fatal(err)
	}
	if s := again.State().project(t, "shop").Servers; len(s) != 1 || s[0].Path != "web" {
		t.Errorf("只能拿掉那一個，得到 %+v", s)
	}
	add(t, r, Addition{Folder: filepath.Join(main, "api")})
	if s := r.State().project(t, "shop").Servers; len(s) != 2 || s[1].Command != "" {
		t.Errorf("再加回來是新的，得到 %+v", s)
	}
	if err := r.Forget(id, "web", "api"); err != nil || len(r.State().Projects) != 0 {
		t.Errorf("全部拿掉就等於移除專案，得到 %v %+v", err, r.State().Projects)
	}
}
