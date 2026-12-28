package project

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"devdomain/internal/host/scan"
)

// tree 在暫存資料夾建立檔案，回傳最上層的位置。
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, "/") {
			os.MkdirAll(file, 0o755)
			continue
		}
		if err := os.WriteFile(file, []byte(strings.ReplaceAll(body, "ROOT", filepath.ToSlash(root))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// shop 是有兩個 worktree 的專案，長相跟真的 git 建出來的一樣。
func shop(t *testing.T) string {
	return tree(t, map[string]string{
		"shop/.git/HEAD":                           "ref: refs/heads/feature/加入購物車\n",
		"shop/web/package.json":                    `{"scripts":{"dev":"next dev -p 3001"},"dependencies":{"next":"15"}}`,
		"shop/api/Shop.Api.csproj":                 "<Project/>",
		"shop/api/bin/Debug/net10.0/Shop.dll":      "",
		"shop/docs/a.md":                           "",
		"shop/.git/worktrees/fix-cart/HEAD":        "ref: refs/heads/fix/cart\n",
		"shop.worktrees/fix-cart/.git":             "gitdir: ROOT/shop/.git/worktrees/fix-cart\n",
		"shop.worktrees/fix-cart/web/package.json": `{}`,
		"shop/.git/worktrees/shop-pay/HEAD":        "0123456789abcdef0123456789abcdef01234567\n",
		"shop-pay/.git":                            "gitdir: ../shop/.git/worktrees/shop-pay\n",
		"loose/server.js":                          "",
	})
}

func TestLocate(t *testing.T) {
	root := shop(t)
	main := filepath.Join(root, "shop")
	for _, c := range []struct {
		folder string
		want   Place
	}{
		{"shop/web", Place{Main: main, Root: main, Branch: "feature/加入購物車", Server: "web"}},
		{"shop/api/bin/Debug/net10.0", Place{Main: main, Root: main, Branch: "feature/加入購物車", Server: "api"}},
		{"shop", Place{Main: main, Root: main, Branch: "feature/加入購物車", Server: "."}},
		{"shop/docs", Place{Main: main, Root: main, Branch: "feature/加入購物車", Server: "docs"}},
		{"shop.worktrees/fix-cart/web", Place{Main: main, Copy: "fix-cart", Root: filepath.Join(root, "shop.worktrees", "fix-cart"), Branch: "fix/cart", Server: "web"}},
		{"shop-pay", Place{Main: main, Copy: "pay", Root: filepath.Join(root, "shop-pay"), Branch: "0123456", Server: "."}},
	} {
		got, ok := Locate(filepath.Join(root, filepath.FromSlash(c.folder)))
		if !ok || got != c.want {
			t.Errorf("%s\n得到 %+v\n要的 %+v", c.folder, got, c.want)
		}
	}
	if runtime.GOOS == "windows" { // AI 工具常常照 Git Bash 的寫法給路徑
		bash := "/" + strings.ToLower(root[:1]) + filepath.ToSlash(root[2:]) + "/shop/web"
		if got, ok := Locate(bash); !ok || got.Main != main || got.Server != "web" {
			t.Errorf("%s 得到 %+v", bash, got)
		}
	}
	if got, ok := Locate(filepath.Join(root, "loose")); ok {
		t.Errorf("不在 git 裡的資料夾也認成專案了：%+v", got)
	}
	if _, ok := Locate(""); ok {
		t.Error("沒有資料夾也認成專案了")
	}
}

func TestLocateProcess(t *testing.T) {
	root := shop(t)
	web := filepath.Join(root, "shop", "web")
	parents := map[int]scan.Process{
		2: {PID: 2, Parent: 3, Name: "node", Command: "node npm-cli.js run dev"},
		3: {PID: 3, Parent: 4, Name: "cmd", Command: `cmd /c "cd /d ` + web + ` && npm run dev"`},
		5: {PID: 5, Parent: 6, Name: "Code", Command: "Code.exe " + web},
	}
	parent := func(pid int) (scan.Process, error) {
		if p, ok := parents[pid]; ok {
			return p, nil
		}
		return scan.Process{}, scan.ErrGone
	}
	for name, p := range map[string]scan.Process{
		"工作資料夾":  {Folder: web},
		"指令裡的程式": {Name: "node", Command: `node "` + filepath.Join(web, "node_modules", "next", "dist", "bin", "next") + `" dev -p 3001`},
		"上層的指令":  {Parent: 2, Name: "node", Command: "node scripts/start.js"},
		"工作資料夾不在專案裡，改看指令": {Folder: filepath.Join(root, "loose"), Command: "node " + filepath.Join(web, "package.json")},
	} {
		got, ok := LocateProcess(p, parent)
		if !ok || got.Server != "web" || got.Main != filepath.Join(root, "shop") {
			t.Errorf("%s：得到 %+v %v", name, got, ok)
		}
	}
	built := scan.Process{Folder: filepath.Join(root, "shop"), Command: `"` + filepath.Join(root, "shop", "api", "bin", "Debug", "net10.0", "Shop.dll") + `"`}
	if got, ok := LocateProcess(built, parent); !ok || got.Server != "api" {
		t.Errorf("dotnet run --project 要看執行檔在哪裡：%+v %v", got, ok)
	}
	if got, ok := LocateProcess(scan.Process{Parent: 5, Command: "node x.js"}, parent); ok {
		t.Errorf("從編輯器打開的資料夾不能當作 server 的資料夾：%+v", got)
	}
}

func TestInspect(t *testing.T) {
	launch := `{"profiles":{"IIS Express":{"commandName":"IISExpress","applicationUrl":"http://localhost:9"},
		"api":{"commandName":"Project","applicationUrl":"https://localhost:5001;http://localhost:5000"}}}`
	root := tree(t, map[string]string{
		"next/package.json":                     `{"scripts":{"dev":"next dev -p 3001"},"dependencies":{"next":"15"}}`,
		"vite/package.json":                     `{"scripts":{"dev":"vite --port=5174"},"devDependencies":{"vite":"8"}}`,
		"cra/package.json":                      `{"scripts":{"start":"set PORT=3005&& react-scripts start"},"dependencies":{"react-scripts":"5"}}`,
		"ejected/package.json":                  `{"scripts":{"start":"node scripts/start.js"},"devDependencies":{"webpack-dev-server":"4"}}`,
		"angular/package.json":                  `{"dependencies":{"@angular/core":"20"}}`,
		"node-api/package.json":                 `{"scripts":{"start":"node index.js"},"dependencies":{"express":"5"}}`,
		"broken/package.json":                   `{`,
		"dotnet/Api.csproj":                     "",
		"dotnet/Properties/launchSettings.json": "\ufeff" + launch,
		"deep/apps/web/package.json":            `{"dependencies":{"vite":"8"}}`,
		"back/node_modules/next/package.json":   `{"dependencies":{"next":"15"}}`,
		"back/src/Api.csproj":                   "",
	})
	for name, want := range map[string]Look{
		"next": {Front: true, Port: 3001}, "vite": {Front: true, Port: 5174}, "cra": {Front: true, Port: 3005}, "ejected": {Front: true},
		"angular": {Front: true}, "node-api": {}, "broken": {}, "dotnet": {Port: 5000}, "missing": {},
	} {
		if got := Inspect(filepath.Join(root, name)); got != want {
			t.Errorf("%s：得到 %+v，要的是 %+v", name, got, want)
		}
	}
	if !HasFront(filepath.Join(root, "deep")) {
		t.Error("deep 有前端")
	}
	if HasFront(filepath.Join(root, "back")) {
		t.Error("node_modules 裡面的不能算")
	}
}

func TestSlug(t *testing.T) {
	for raw, want := range map[string]string{
		"My.Docs": "my-docs", "my_webchat": "my-webchat", "--a  b--": "a-b", "購物車": "project", "shop-購物車-v2": "shop-v2", "": "project",
		strings.Repeat("a", 80): strings.Repeat("a", 30),
	} {
		if got := Slug(raw); got != want {
			t.Errorf("%q：得到 %q，要的是 %q", raw, got, want)
		}
	}
}

func TestLabel(t *testing.T) {
	for _, c := range []struct {
		server string
		others []string
		want   string
	}{
		{"backend/src/Shop.Api", nil, "api"},
		{"src/Shop.Jobs", nil, "jobs"},
		{"src/Shop.Jobs", []string{"src/Shop.Api"}, "jobs"},
		{"src/Shop.Control.Api", []string{"web"}, "api"},
		{"web", []string{"src/Shop.Api"}, "web"},
		{"src/server", []string{"web"}, "server"},
		{".", []string{"web"}, "shop"},
		{"src/Shop.Runtime.Api", []string{"src/Shop.Control.Api"}, "runtime"},
		{"src/Shop.Control.Api", []string{"src/Shop.Runtime.Api"}, "control"},
		{"apps/admin", []string{"apps/web"}, "admin"},
		{"a/Shop.Api", []string{"b/Shop.Api"}, "shop-api"},
	} {
		if got := Label(c.server, "Shop", c.others); got != c.want {
			t.Errorf("%s：得到 %q，要的是 %q", c.server, got, c.want)
		}
	}
	if got := Label("src/OrderDesk.Worker", "order-desk", nil); got != "worker" {
		t.Errorf("專案名稱寫在一起也認得，得到 %q", got)
	}
}

func TestServers(t *testing.T) {
	root := tree(t, map[string]string{
		"web/package.json":                   `{"scripts":{"dev":"vite"}}`,
		"web/node_modules/x/package.json":    `{"scripts":{"dev":"x"}}`,
		"src/Shop.Api/Shop.Api.csproj":       `<Project Sdk="Microsoft.NET.Sdk.Web"></Project>`,
		"src/Shop.Core/Shop.Core.csproj":     `<Project Sdk="Microsoft.NET.Sdk"></Project>`,
		"src/Shop.Worker/Shop.Worker.fsproj": `<Project Sdk="Microsoft.NET.Sdk.Worker"></Project>`,
		"tests/e2e/package.json":             `{"scripts":{"start":"playwright"}}`,
		"docs/package.json":                  `{"scripts":{"lint":"eslint"}}`,
		"a/b/c/d/package.json":               `{"scripts":{"dev":"vite"}}`,
		".hidden/package.json":               `{"scripts":{"dev":"vite"}}`,
	})
	var got []string
	for _, folder := range Servers(root) {
		rel, _ := filepath.Rel(root, folder)
		got = append(got, filepath.ToSlash(rel))
	}
	if strings.Join(got, " ") != "src/Shop.Api web" {
		t.Errorf("得到 %v", got)
	}
}
