package prepare

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, folder string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = folder
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v：%v\n%s", args, err, out)
	}
}

// shop 是真的 git 專案，fix-cart 是它的 worktree。
func shop(t *testing.T) (main, branch string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, branch = filepath.Join(root, "shop"), filepath.Join(root, "shop.worktrees", "fix-cart")
	put(t, filepath.Join(main, ".gitignore"), ".env*\nLicenses/\nnode_modules/\nbin/\n.vs/\n*.local.json\n")
	put(t, filepath.Join(main, "web", "package.json"), "{}")
	run(t, main, "init", "-q")
	run(t, main, "add", ".")
	run(t, main, "commit", "-qm", "first")
	run(t, main, "worktree", "add", "-q", branch, "-b", "fix-cart")
	for _, name := range []string{".env", ".env.prod", "web/.env", "Licenses/a.lic", "bin/.env", "web/node_modules/x/.env", ".vs/settings.json", "api/appsettings.local.json", "notes.txt"} {
		put(t, filepath.Join(main, filepath.FromSlash(name)), "secret of "+name)
	}
	return main, branch
}

func files(t *testing.T, main, branch string, patterns ...string) []string {
	t.Helper()
	got, err := Files(t.Context(), os.Environ(), main, branch, patterns)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

func want(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s：得到 %q，要的是 %q", what, got, want)
	}
}

func TestFiles(t *testing.T) {
	main, branch := shop(t)
	inside := filepath.Join(main, ".claude", "worktrees", "other")
	run(t, main, "worktree", "add", "-q", inside, "-b", "other")
	put(t, filepath.Join(inside, ".env"), "other")

	want(t, "沒有寫要複製什麼", files(t, main, branch))
	want(t, "套件、編譯的資料夾和別的 worktree 不算", files(t, main, branch, ".env"), ".env", "web/.env")
	want(t, "/ 開頭是最上層的", files(t, main, branch, "/.env", "/Licenses/"), ".env", "Licenses/a.lic")
	want(t, "排除", files(t, main, branch, "/.env*", "!.env.prod"), ".env")
	want(t, "git 沒有忽略的不複製", files(t, main, branch, "notes.txt"))
	want(t, "已經 commit 的不複製", files(t, main, branch, "package.json"))

	put(t, filepath.Join(main, ".worktreeinclude"), "# 說明\nLicenses/\n.env.prod\n")
	want(t, "一起照 .worktreeinclude", files(t, main, branch, "/.env"), ".env", ".env.prod", "Licenses/a.lic")
	want(t, "自己寫的可以排除 .worktreeinclude 裡的", files(t, main, branch, "!.env.prod"), "Licenses/a.lic")

	put(t, filepath.Join(branch, ".env.prod"), "自己的")
	want(t, "分支已經有的不覆蓋", files(t, main, branch), "Licenses/a.lic")
	put(t, filepath.Join(branch, ".gitignore"), "node_modules/\n")
	want(t, "分支的 git 沒有忽略的不複製", files(t, main, branch, "/.env"))
}

func TestCopy(t *testing.T) {
	main, branch := shop(t)
	if err := Copy(main, branch, []string{".env", "Licenses/a.lic"}, 1000); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".env", "Licenses/a.lic"} {
		if b, err := os.ReadFile(filepath.Join(branch, name)); err != nil || string(b) != "secret of "+name {
			t.Errorf("%s：%q %v", name, b, err)
		}
	}
	if err := Copy(main, branch, []string{"web/.env", ".env.prod"}, 20); !errors.As(err, new(TooBig)) {
		t.Errorf("總共太大要說明，得到 %v", err)
	}
	if _, err := os.Stat(filepath.Join(branch, "web", ".env")); err == nil {
		t.Error("太大時一個都不複製")
	}
	put(t, filepath.Join(branch, ".env.prod"), "自己的")
	if err := Copy(main, branch, []string{".env.prod"}, 1000); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(branch, ".env.prod")); string(b) != "自己的" {
		t.Error("剛好有人先建立的，也不能蓋掉")
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" { // 建立 symlink 要系統管理員權限，junction 不用
		if info, err := os.Stat(to); err == nil && info.IsDir() {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			return
		}
	}
	if err := os.Symlink(to, at); err != nil {
		t.Skip("不能建立捷徑：", err)
	}
}

func TestCopyStaysInside(t *testing.T) {
	main, branch := shop(t)
	outside := t.TempDir()
	link(t, outside, filepath.Join(branch, "Licenses"))
	if err := Copy(main, branch, []string{"Licenses/a.lic"}, 1000); err == nil {
		t.Error("分支的資料夾指到外面時要說不行")
	}
	if list, _ := os.ReadDir(outside); len(list) != 0 {
		t.Errorf("不能寫到分支外面，多了 %v", list)
	}
	for _, name := range []string{"../outside.txt", "/etc/passwd", `C:\outside.txt`} {
		if err := Copy(main, branch, []string{name}, 1000); err == nil {
			t.Errorf("%q 不是專案裡的檔案", name)
		}
	}
}

func TestLinksAreSkipped(t *testing.T) {
	main, branch := shop(t)
	real := filepath.Join(t.TempDir(), "real")
	put(t, real, "別的程式的")
	link(t, real, filepath.Join(main, ".env.link"))
	want(t, "捷徑不複製", files(t, main, branch, "/.env.link", "/.env"), ".env")
}

func TestOwnerAndNoGit(t *testing.T) {
	main, branch := shop(t)
	other := append(os.Environ(), "GIT_TEST_ASSUME_DIFFERENT_OWNER=1") // git 自己測試用的，當成資料夾是別人的
	if got, err := Files(t.Context(), other, main, branch, []string{"/.env"}); err != nil || !slices.Equal(got, []string{".env"}) {
		t.Errorf("資料夾的擁有者是別人也要讀得到，得到 %v %v", got, err)
	}
	if _, err := Files(t.Context(), []string{"PATH="}, main, branch, []string{"/.env"}); !errors.Is(err, ErrNoGit) {
		t.Errorf("沒有 git 要說明，得到 %v", err)
	}
	if got, err := Files(t.Context(), []string{"PATH="}, main, branch, nil); err != nil || len(got) != 0 {
		t.Errorf("沒有要複製的就不用問 git，得到 %v %v", got, err)
	}
	broken := t.TempDir()
	if _, err := Files(t.Context(), os.Environ(), broken, broken, []string{"/.env"}); err == nil || errors.Is(err, ErrNoGit) {
		t.Errorf("git 說的錯誤要留著，得到 %v", err)
	}
}

func TestIgnored(t *testing.T) {
	main, _ := shop(t)
	got, err := Ignored(t.Context(), os.Environ(), main)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "可以挑選的", got, ".env", ".env.prod", "Licenses/", "api/appsettings.local.json", "web/.env")
}

// 別的分支才有的資料夾，切換分支就會回來。
func TestTracked(t *testing.T) {
	main, branch := shop(t)
	put(t, filepath.Join(branch, "admin", "package.json"), "{}")
	run(t, branch, "add", "admin")
	run(t, branch, "commit", "-qm", "admin")
	for folder, want := range map[string]bool{"web": true, "admin": true, "bin": false, "out/try-1": false, ":(glob)**": false} {
		if got, err := Tracked(t.Context(), os.Environ(), main, folder); err != nil || got != want {
			t.Errorf("%s 得到 %v %v", folder, got, err)
		}
	}
	if got, err := Tracked(t.Context(), os.Environ(), t.TempDir(), "web"); err != nil || got {
		t.Errorf("沒有用 git 的得到 %v %v", got, err)
	}
}
