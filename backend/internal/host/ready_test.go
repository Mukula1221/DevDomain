package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/registry"
	"devdomain/internal/testkit/freeport"
)

// branched 是真的 git 專案：shop 的 web 和 api 共用一個 lockfile，fix-cart 是它的 worktree。
// npm 是假的，會記下執行了幾次，install 是安裝時做的事。
func branched(t *testing.T, install string) (k *kit, id, main, branch string, times func() int) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, branch = filepath.Join(root, "shop"), filepath.Join(root, "shop.worktrees", "fix-cart")
	for name, text := range map[string]string{
		".gitignore": ".env\nnode_modules/\n", "package-lock.json": "{}",
		"web/package.json": `{"dependencies":{"vite":"8"}}`, "api/package.json": `{"dependencies":{"hono":"4"}}`,
	} {
		put(t, filepath.Join(main, filepath.FromSlash(name)), text)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-C", main}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v：%v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "first")
	git("worktree", "add", "-q", branch, "-b", "fix-cart")
	put(t, filepath.Join(main, ".env"), "PASSWORD=apple")

	tools, count := t.TempDir(), filepath.Join(t.TempDir(), "count")
	name, script, path := "npm", "#!/bin/sh\nif [ \"$1\" = ci ]; then\n  echo x >> '"+count+"'\n  "+install+"\n  exit\nfi\nHOST_HELPER=given HOST_LABEL=npm exec '"+os.Args[0]+"'\n", "PATH="+tools+":$PATH"
	if runtime.GOOS == "windows" {
		name, script, path = "npm.cmd", "@echo off\r\nif not \"%1\"==\"ci\" goto run\r\necho x>> \""+count+"\"\r\n"+install+"\r\nexit /b %errorlevel%\r\n:run\r\nset HOST_HELPER=given\r\nset HOST_LABEL=npm\r\n\""+os.Args[0]+"\"\r\n", "PATH="+tools+";%PATH%"
	}
	if err := os.WriteFile(filepath.Join(tools, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	k = serve(t, root)
	k.send("PUT", "settings", map[string]string{"checkEvery": "200ms", "askAfter": "0s"})
	for _, server := range []string{"web", "api"} {
		k.send("POST", "project", map[string]any{"folder": filepath.Join(main, server), "command": "npm run dev", "env": path, "port": freeport.Pick(t)})
	}
	return k, k.shop().ID, main, branch, func() int { b, _ := os.ReadFile(count); return strings.Count(string(b), "x") }
}

// installs 是假的 npm ci 平常做的事。
func installs(more string) string {
	if runtime.GOOS == "windows" {
		return "if not exist node_modules mkdir node_modules\r\necho added 3 packages\r\n" + more
	}
	return "mkdir -p node_modules; echo added 3 packages; " + more
}

func (k *kit) branchLog(project, copy string) string {
	k.t.Helper()
	var log struct{ Text string }
	if err := k.ask("GET", "log?project="+project+"&server=web&copy="+copy, nil, &log); err != nil {
		k.t.Fatal(err)
	}
	return log.Text
}

func TestPrepareBranch(t *testing.T) {
	k, id, main, branch, times := branched(t, installs(""))
	k.edit(func(p *registry.Project) { p.Files = "/.env" })
	k.send("POST", "start", map[string]any{"project": id, "copy": "fix-cart", "servers": []string{"web"}})
	k.until("沒有打開自動安裝，照舊說明要執行什麼", 10*time.Second, func() bool {
		f := k.shop().Failures
		return len(f) == 1 && strings.Contains(f[0].Lines[0], "npm ci")
	})
	if times() != 0 {
		t.Error("不能自己安裝")
	}

	k.edit(func(p *registry.Project) { p.Install = true })
	k.send("POST", "start", map[string]any{"project": id, "copy": "fix-cart"})
	k.until("兩個都開好", 20*time.Second, func() bool { return k.states() == "fix-cart/web=running* fix-cart/api=running*" })
	if n := times(); n != 1 {
		t.Errorf("共用一個 lockfile，只要安裝一次，得到 %d 次", n)
	}
	if b, err := os.ReadFile(filepath.Join(branch, ".env")); err != nil || string(b) != "PASSWORD=apple" {
		t.Errorf("分支要有 .env，得到 %q %v", b, err)
	}
	text := k.branchLog(id, "fix-cart")
	if !strings.Contains(text, "從主資料夾複製：.env") || strings.Contains(text, "apple") {
		t.Errorf("log 寫檔名，不寫內容：\n%s", text)
	}

	k.send("POST", "stop", map[string]any{"project": id, "copy": "fix-cart"})
	if err := os.Remove(filepath.Join(main, ".env")); err != nil {
		t.Fatal(err)
	}
	k.send("POST", "start", map[string]any{"project": id, "copy": "main"})
	k.until("主資料夾也開好", 20*time.Second, func() bool { return k.states() == "main/web=running* main/api=running*" })
	if n := times(); n != 2 {
		t.Errorf("主資料夾沒有套件也要安裝，共 %d 次", n)
	}
	if strings.Contains(k.branchLog(id, "main"), "複製") {
		t.Error("主資料夾不用複製")
	}
	var got struct{ Files []string }
	put(t, filepath.Join(main, ".env"), "")
	if err := k.ask("GET", "ignored?project="+id, nil, &got); err != nil || len(got.Files) != 1 || got.Files[0] != ".env" {
		t.Errorf("可以挑選的是 %v %v", got.Files, err)
	}
}

// 失敗訊息上的「安裝並啟動」：只裝這一次，不改專案的設定。
func TestInstallOnce(t *testing.T) {
	k, id, main, _, times := branched(t, installs(""))
	k.send("POST", "start", map[string]any{"project": id, "servers": []string{"web"}})
	if f := k.shop().Failures; len(f) != 1 || f[0].Fix != "install" {
		t.Fatalf("要說得出可以幫忙安裝，得到 %+v", f)
	}
	k.send("POST", "start", map[string]any{"project": id, "servers": []string{"web"}, "install": true})
	k.until("裝好並啟動", 20*time.Second, k.running("shop", "web"))
	if times() != 1 || k.shop().Install {
		t.Errorf("裝了 %d 次，設定變成 %v", times(), k.shop().Install)
	}
	k.send("POST", "stop", map[string]any{"project": id})

	os.Remove(filepath.Join(main, "package-lock.json"))
	os.RemoveAll(filepath.Join(main, "node_modules"))
	k.until("停好", 10*time.Second, func() bool { return k.server("shop", "web").State == "" })
	k.send("POST", "start", map[string]any{"project": id, "servers": []string{"web"}})
	if f := k.shop().Failures; len(f) != 1 || f[0].Fix != "" {
		t.Errorf("沒有 lockfile 的不能幫忙裝，得到 %+v", f)
	}
}

func TestInstallFails(t *testing.T) {
	k, id, _, branch, times := branched(t, map[bool]string{true: "mkdir node_modules\r\necho npm error network\r\nexit /b 1", false: "mkdir -p node_modules; echo npm error network; exit 1"}[runtime.GOOS == "windows"])
	k.edit(func(p *registry.Project) { p.Install = true })
	start := func() {
		k.send("POST", "start", map[string]any{"project": id, "copy": "fix-cart", "servers": []string{"web"}})
	}
	failed := func() bool { return len(k.shop().Failures) == 1 }
	start()
	k.until("安裝失敗", 15*time.Second, failed)
	f := k.shop().Failures[0]
	if f.Code != 1 || !f.Log || f.Lines[len(f.Lines)-1] != "npm error network" {
		t.Errorf("要列出 npm 說的原因，得到 %+v", f)
	}
	if _, err := os.Stat(filepath.Join(branch, "node_modules")); err != nil {
		t.Fatal("這個測試要有裝到一半的 node_modules")
	}
	k.send("DELETE", "failure/"+f.Job, nil)
	start()
	k.until("再試一次", 15*time.Second, func() bool { return times() == 2 })
	k.until("還是失敗，不能當成已經裝好", 15*time.Second, failed)
}

func TestInstallAgainAfterInterrupted(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "slow")
	slow := map[bool]string{true: "if exist \"" + gate + "\" ping -n 60 127.0.0.1 >nul", false: "if [ -e '" + gate + "' ]; then sleep 60; fi"}[runtime.GOOS == "windows"]
	k, id, _, branch, times := branched(t, installs(slow))
	put(t, gate, "")
	k.edit(func(p *registry.Project) { p.Install = true })
	start := func() {
		k.send("POST", "start", map[string]any{"project": id, "copy": "fix-cart", "servers": []string{"web"}})
	}
	start()
	k.until("安裝到一半", 15*time.Second, func() bool {
		_, err := os.Stat(filepath.Join(branch, "node_modules"))
		copies := k.shop().Copies
		return err == nil && len(copies) == 1 && copies[0].Servers[0].Line == "added 3 packages"
	})
	k.send("POST", "stop", map[string]any{"project": id, "copy": "fix-cart"})
	if got := k.states(); got != "" {
		t.Errorf("安裝到一半也停得掉，得到 %s", got)
	}
	if err := os.Remove(gate); err != nil {
		t.Fatal(err)
	}
	start()
	k.until("重新安裝之後開好", 20*time.Second, func() bool { return k.states() == "fix-cart/web=running*" })
	if n := times(); n != 2 {
		t.Errorf("裝到一半的要重新安裝，共 %d 次", n)
	}
}
