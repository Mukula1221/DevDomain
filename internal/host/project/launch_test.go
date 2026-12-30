package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCopies(t *testing.T) {
	root := tree(t, map[string]string{
		"shop/.git/HEAD":                      "ref: refs/heads/develop\n",
		"shop/.git/worktrees/pay/HEAD":        "ref: refs/heads/feature/pay\n",
		"shop/.git/worktrees/pay/gitdir":      "ROOT/shop.worktrees/pay/.git\n",
		"shop.worktrees/pay/.git":             "gitdir: ROOT/shop/.git/worktrees/pay\n",
		"shop/.git/worktrees/fix-cart/HEAD":   "ref: refs/heads/fix/cart\n",
		"shop/.git/worktrees/fix-cart/gitdir": "../../../../shop.worktrees/fix-cart/.git\n", // 新版 git 可以用相對路徑記
		"shop.worktrees/fix-cart/.git":        "gitdir: ../../shop/.git/worktrees/fix-cart\n",
		"shop/.git/worktrees/gone/HEAD":       "ref: refs/heads/gone\n",
		"shop/.git/worktrees/gone/gitdir":     "ROOT/shop.worktrees/gone/.git\n",
		"tool.git/HEAD":                       "ref: refs/heads/main\n",
		"tool.git/worktrees/main/HEAD":        "ref: refs/heads/main\n",
		"tool.git/worktrees/main/gitdir":      "ROOT/work/main/.git\n",
		"work/main/.git":                      "gitdir: ROOT/tool.git/worktrees/main\n",
		"tool.git/worktrees/next/HEAD":        "ref: refs/heads/next\n",
		"tool.git/worktrees/next/gitdir":      "ROOT/work/next/.git\n",
		"work/next/.git":                      "gitdir: ROOT/tool.git/worktrees/next\n",
	})
	list := func(main string) string {
		var out []string
		for _, p := range Copies(filepath.Join(root, main)) {
			rel, err := filepath.Rel(root, p.Root)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p.Copy+"="+p.Branch+"@"+filepath.ToSlash(rel))
		}
		return strings.Join(out, " ")
	}
	if got, want := list("shop"), "=develop@shop fix-cart=fix/cart@shop.worktrees/fix-cart pay=feature/pay@shop.worktrees/pay"; got != want {
		t.Errorf("得到 %s\n要的是 %s", got, want)
	}
	if got, want := list("tool"), "=main@work/main next=next@work/next"; got != want {
		t.Errorf("只有 bare repo 時得到 %s\n要的是 %s", got, want)
	}
	if got := list("nope"); got != "" {
		t.Errorf("不存在的專案得到 %s", got)
	}
}

func TestCommand(t *testing.T) {
	root := tree(t, map[string]string{
		"npm/package.json":           `{"scripts":{"start":"next start","dev":"next dev"}}`,
		"mono/pnpm-lock.yaml":        "",
		"mono/apps/web/package.json": `{"scripts":{"dev":"vite"}}`,
		"yarn/yarn.lock":             "",
		"yarn/package.json":          `{"scripts":{"dev":"vite"}}`,
		"near/yarn.lock":             "",
		"near/web/package-lock.json": "",
		"near/web/package.json":      `{"scripts":{"dev":"vite"}}`,
		"start/package.json":         `{"scripts":{"start":"node a.js","build":"x"}}`,
		"serve/package.json":         `{"scripts":{"serve":"vue-cli-service serve"}}`,
		"lib/package.json":           `{"scripts":{"build":"x"}}`,
		"api/Shop.Api.csproj":        "",
		"go/go.mod":                  "",
	})
	for name, want := range map[string]string{
		"npm": "npm run dev", "mono/apps/web": "pnpm run dev", "yarn": "yarn run dev", "near/web": "npm run dev",
		"start": "npm start", "serve": "npm run serve", "lib": "", "api": "dotnet run", "go": "", "missing": "",
	} {
		folder := filepath.Join(root, filepath.FromSlash(name))
		if got := Command(folder, filepath.Join(root, strings.Split(name, "/")[0])); got != want {
			t.Errorf("%s：得到 %q，要的是 %q", name, got, want)
		}
	}
}

func TestPrepare(t *testing.T) {
	root := tree(t, map[string]string{
		"web/package.json": `{"scripts":{"next":"next dev -p 3001","vite":"vite","start":"set A=1&& node scripts/start.js","test":"vitest",
			"wrapped":"cross-env A=1 node_modules/.bin/next dev","both":"tsc && vite --host","last":"vite && echo ok","build":"vite build --watch",
			"many":"concurrently \"next dev\" \"node api.js\"","ng":"ng serve --open","chain":"npm run vite"}}`,
		"api/Shop.Api.csproj": "",
		"api/Properties/launchSettings.json": `{"profiles":{"IIS Express":{"commandName":"IISExpress"},
			"first":{"commandName":"Project","applicationUrl":"http://localhost:5001","environmentVariables":{"NAME":"first"}},
			"second":{"commandName":"Project","applicationUrl":"https://localhost:7000;http://localhost:5000","commandLineArgs":"--seed",
				"environmentVariables":{"ASPNETCORE_ENVIRONMENT":"Development","ASPNETCORE_URLS":"http://localhost:1"}}}}`,
		"plain/Plain.csproj": "",
	})
	for _, c := range []struct{ folder, command, want, env string }{
		{"web", "npm run next", "npm run next -- --port 51234", "PORT=51234"},
		{"web", "pnpm run vite", "pnpm run vite --port 51234", "PORT=51234"},
		{"web", "yarn vite", "yarn vite --port 51234", "PORT=51234"},
		{"web", "npm run next -- --turbo", "npm run next -- --turbo --port 51234", "PORT=51234"},
		{"web", "npm start", "npm start", "PORT=51234"},
		{"web", "npm run test", "npm run test", "PORT=51234"},
		{"web", "npm run wrapped", "npm run wrapped -- --port 51234", "PORT=51234"},
		{"web", "npm run both", "npm run both -- --port 51234", "PORT=51234"},
		{"web", "npm run last", "npm run last", "PORT=51234"},
		{"web", "npm run build", "npm run build", "PORT=51234"},
		{"web", "npm run many", "npm run many", "PORT=51234"},
		{"web", "npm run ng", "npm run ng -- --port 51234", "PORT=51234"},
		{"web", "npm run chain", "npm run chain", "PORT=51234"},
		{"web", "npx vite", "npx vite --port 51234", "PORT=51234"},
		{"web", "npm run vite -- --port {port} --host", "npm run vite -- --port 51234 --host", "PORT=51234"},
		{"plain", "python app.py --port {port}", "python app.py --port 51234", "PORT=51234"},
		{"api", "dotnet run", "dotnet run --no-launch-profile -- --seed", "ASPNETCORE_ENVIRONMENT=Development ASPNETCORE_URLS=http://localhost:1 ASPNETCORE_URLS=http://localhost:51234"},
		{"api", "dotnet run -c Release -- --x", "dotnet run --no-launch-profile -c Release -- --x", "ASPNETCORE_ENVIRONMENT=Development ASPNETCORE_URLS=http://localhost:1 ASPNETCORE_URLS=http://localhost:51234"},
		{"api", "dotnet watch", "dotnet watch --no-launch-profile -- --seed", "ASPNETCORE_ENVIRONMENT=Development ASPNETCORE_URLS=http://localhost:1 ASPNETCORE_URLS=http://localhost:51234"},
		{"api", "dotnet run --launch-profile first", "dotnet run --launch-profile first", "ASPNETCORE_URLS=http://localhost:51234"},
		{"api", "dotnet run --urls http://localhost:{port}", "dotnet run --urls http://localhost:51234", ""},
		{"plain", "dotnet run", "dotnet run --no-launch-profile", "ASPNETCORE_URLS=http://localhost:51234"},
		// 路徑有空白時會用引號包起來
		{"plain", `"C:\Program Files\dotnet\dotnet.exe" run`, `"C:\Program Files\dotnet\dotnet.exe" run --no-launch-profile`, "ASPNETCORE_URLS=http://localhost:51234"},
		{"plain", `"D:\my run\dotnet.exe" run`, `"D:\my run\dotnet.exe" run --no-launch-profile`, "ASPNETCORE_URLS=http://localhost:51234"},
		{"web", `"/opt/my tools/npx" vite`, `"/opt/my tools/npx" vite --port 51234`, "PORT=51234"},
		{"web", `'/opt/my tools/npx' vite`, `'/opt/my tools/npx' vite --port 51234`, "PORT=51234"},
	} {
		got := Prepare(filepath.Join(root, c.folder), c.command, 51234, 5000)
		env := slices.DeleteFunc(slices.Clone(got.Env), func(s string) bool { return s == "BROWSER=none" })
		if got.Command != c.want || strings.Join(env, " ") != c.env {
			t.Errorf("%s：\n得到 %q %v\n要的 %q %s", c.command, got.Command, env, c.want, c.env)
		}
		if len(env) == len(got.Env) {
			t.Errorf("%s：啟動時不能自己打開瀏覽器", c.command)
		}
	}
	// 沒有一組是平常的 port 時，跟 dotnet run 一樣用第一組
	if got := Prepare(filepath.Join(root, "api"), "dotnet run", 51234, 9999); !slices.Contains(got.Env, "NAME=first") {
		t.Errorf("要用第一組：%v", got.Env)
	}
}

func TestNotInstalled(t *testing.T) {
	root := tree(t, map[string]string{
		"new/package-lock.json":           "",
		"new/web/package.json":            `{"dependencies":{"vite":"8"}}`,
		"pnpm/pnpm-lock.yaml":             "",
		"pnpm/web/package.json":           `{"devDependencies":{"vite":"8"}}`,
		"fresh/web/package.json":          `{"dependencies":{"vite":"8"}}`,
		"ok/web/package.json":             `{"dependencies":{"vite":"8"}}`,
		"ok/web/node_modules/vite/a.js":   "",
		"hoist/web/package.json":          `{"dependencies":{"vite":"8"}}`,
		"hoist/node_modules/vite/a.js":    "",
		"pnp/web/package.json":            `{"dependencies":{"vite":"8"}}`,
		"pnp/.pnp.cjs":                    "",
		"nothing/web/package.json":        `{"scripts":{"dev":"node a.js"}}`,
		"node_modules/outside/index.html": "", // 專案外面的不算
	})
	for _, c := range []struct{ name, command, where, run string }{
		{"new", "npm run dev", "new", "npm ci"},
		{"pnpm", "pnpm run dev", "pnpm", "pnpm install"},
		{"fresh", "npm run dev", "fresh/web", "npm install"},
		{"ok", "npm run dev", "", ""}, {"hoist", "npm run dev", "", ""}, {"pnp", "yarn dev", "", ""}, {"nothing", "npm run dev", "", ""},
		{"fresh", "dotnet run", "", ""},
		{"fresh", `"C:\Program Files\nodejs\node.exe" server.mjs`, "fresh/web", "npm install"},
	} {
		got := NotInstalled(filepath.Join(root, c.name, "web"), filepath.Join(root, c.name), c.command).String()
		if c.where == "" && got != "" {
			t.Errorf("%s 用 %s：不用提醒，得到 %q", c.name, c.command, got)
		}
		if c.where != "" && (!strings.Contains(got, filepath.Join(root, filepath.FromSlash(c.where))+" ") || !strings.Contains(got, c.run)) {
			t.Errorf("%s：要說明在 %s 執行 %s，得到 %q", c.name, c.where, c.run, got)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
}

func TestInstaller(t *testing.T) {
	for _, x := range []struct {
		files          []string
		command, where string
	}{
		{[]string{"package-lock.json"}, "npm ci", "."},
		{[]string{"pnpm-lock.yaml"}, "pnpm install --frozen-lockfile", "."},
		{[]string{"yarn.lock"}, "yarn install --frozen-lockfile", "."},
		{[]string{"yarn.lock", ".yarnrc.yml"}, "yarn install --immutable", "."},
		{[]string{"bun.lock"}, "bun install --frozen-lockfile", "."},
		{[]string{"bun.lockb"}, "bun install --frozen-lockfile", "."},
		{[]string{"web/package-lock.json", "pnpm-lock.yaml"}, "npm ci", "web"}, // 最近的優先
		{nil, "", ""}, // 沒有 lockfile 的話，安裝會在專案裡多出一個檔案
		{[]string{"npm-shrinkwrap.json"}, "", ""},
	} {
		root := t.TempDir()
		folder := filepath.Join(root, "web")
		for _, name := range append(x.files, "web/package.json") {
			path := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		command, where, ok := Installer(folder, root)
		if command != x.command || ok != (x.command != "") || (ok && where != filepath.Join(root, x.where)) {
			t.Errorf("%v：得到 %q，在 %s", x.files, command, where)
		}
	}
}
