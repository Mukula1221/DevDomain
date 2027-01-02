package upgrade

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/view"
	"devdomain/internal/release"
	"devdomain/lang"
)

// 測試執行檔重新執行自己，當成 docker 和換檔案的那個程式。
func TestMain(m *testing.M) {
	if log := os.Getenv("FAKE_ENGINE_LOG"); log != "" && len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-test.") {
		if os.Args[1] == FinishCommand {
			if err := Finish(os.Args[2], os.Stdout); err != nil {
				panic(err)
			}
			return
		}
		fakeEngine(log, strings.Join(os.Args[1:], " "))
		return
	}
	os.Exit(m.Run())
}

func fakeEngine(log, all string) {
	f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(f, all)
	f.Close()
	switch {
	case strings.HasPrefix(all, "image inspect"):
		os.Exit(1) // 還沒有這個 image
	case strings.HasPrefix(all, "pull") && os.Getenv("FAKE_NO_PULL") != "":
		fmt.Fprintln(os.Stderr, "denied")
		os.Exit(1)
	case strings.HasSuffix(all, " env"):
		fmt.Println("PATH=/bin\nDEVDOMAIN_MODE=ui\nDEVDOMAIN_HTTPS_PORT=8443\nDEVDOMAIN_HOST_TOKEN=secret\nDEVDOMAIN_PROXY=")
	case strings.HasPrefix(all, "logs"):
		fmt.Println("新版說的最後一句話")
	case strings.HasPrefix(all, "images"):
		fmt.Println("docker.io/library/devdomain:0.15.0\nghcr.io/mukula1221/devdomain:0.17.0\nghcr.io/mukula1221/devdomain:0.18.0\ndocker.io/library/postgres:9.0.0\nlocalhost/my-devdomain:0.1.0")
	}
}

// script 是假的啟動腳本：把自己是哪一版寫下來，等於那一版在跑了。
func script(version string) map[string]string {
	if runtime.GOOS == "windows" {
		return map[string]string{"devdomain.cmd": "@echo off\r\n>\"%~dp0running.txt\" echo " + version + "\r\n>>\"%~dp0ups.txt\" echo " + version + " %* %DEVDOMAIN_HTTPS_PORT%\r\n"}
	}
	return map[string]string{"devdomain.sh": "#!/bin/sh\ncd \"$(dirname \"$0\")\"\necho " + version + " > running.txt\necho \"" + version + " $* $DEVDOMAIN_HTTPS_PORT\" >> ups.txt\n"}
}

func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		to := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func content(root, name string) string {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return "（沒有）"
	}
	return strings.TrimSpace(string(b))
}

// world 是一套假的 DevDomain：安裝的資料夾、管理畫面、devdomain-host，還有發布頁。
type world struct {
	root    string
	options control.Options
	source  release.Source
	calls   func() string // 假的 docker 收到了什麼

	mu      sync.Mutex
	started []string // devdomain-host 收到要啟動的
	broken  string   // 這一版起不來
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{root: t.TempDir()}
	files := map[string]string{
		"compose.yaml": "0.17.0", "docs/old.md": "舊的說明", "README.md": "一樣的", "sites/README.txt": "舊", "sites/mine/index.html": "我的網頁", ".env": "DEVDOMAIN_UI_PORT=8900", "host/token": "secret", "host/projects.json": "{}",
		"files.txt": "compose.yaml\ndocs/old.md\nREADME.md\nsites/README.txt\nfiles.txt\n../outside.txt\n",
	}
	put(t, w.root, files)
	put(t, w.root, script("0.17.0"))
	put(t, w.root, map[string]string{"running.txt": "0.17.0"})

	ui := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get(control.TokenHeader) != "secret" { // 管理畫面設了密碼時，只有背景程式不用登入
			rw.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(rw, `{"code":"login"}`)
			return
		}
		version, state := content(w.root, "running.txt"), "running"
		w.mu.Lock()
		if version == w.broken {
			state = "restarting"
		}
		w.mu.Unlock()
		fmt.Fprintf(rw, `{"app":{"version":%q},"service":{"state":%q,"message":"port 443 已被其他程式佔用"}}`, version, state)
	}))
	t.Cleanup(ui.Close)
	host := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/start") {
			var b Running
			json.NewDecoder(r.Body).Decode(&b)
			w.mu.Lock()
			w.started = append(w.started, b.Project+" "+b.Copy+" "+strings.Join(b.Servers, ","))
			w.mu.Unlock()
		}
		json.NewEncoder(rw).Encode(view.State{Version: content(w.root, "running.txt")})
	}))
	t.Cleanup(host.Close)

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "calls.txt")
	t.Setenv("FAKE_ENGINE_LOG", log)
	w.calls = func() string { b, _ := os.ReadFile(log); return string(b) }
	w.options = control.Options{Dir: filepath.Join(w.root, "host"), Version: "0.17.0", Port: portOf(t, host.URL), UIPort: portOf(t, ui.URL), Engine: exe, Container: "devdomain"}

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	next := map[string]string{"compose.yaml": "0.18.0", "docs/new.md": "新的說明", "README.md": "一樣的", "sites/README.txt": "新", ".env": "不能蓋掉", "files.txt": "compose.yaml\ndocs/new.md\nREADME.md\nsites/README.txt\nfiles.txt\n"}
	for name, text := range script("0.18.0") {
		next[name] = text
	}
	for name, text := range next {
		f, err := z.Create("DevDomain-0.18.0/" + name)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(f, text)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	m := release.Manifest{Version: "0.18.0", Zip: release.File{Name: "DevDomain-0.18.0.zip", SHA256: fmt.Sprintf("%x", sha256.Sum256(buf.Bytes())), Size: int64(buf.Len())}, Image: release.Image{Name: "ghcr.io/mukula1221/devdomain", Digest: "sha256:" + strings.Repeat("a", 64)}}
	github := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/v0.18.0/devdomain.json":
			json.NewEncoder(rw).Encode(m)
		case "/download/v0.18.0/DevDomain-0.18.0.zip":
			rw.Write(buf.Bytes())
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(github.Close)
	w.source = release.Source{HTTP: github.Client(), Base: github.URL}
	return w
}

func portOf(t *testing.T, address string) int {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *world) upgrader(t *testing.T) *Upgrader {
	t.Helper()
	return New(t.Context(), w.options, w.source, func() []Running {
		return []Running{{"x", "", []string{"web"}}, {"x", "fix-cart", []string{"web", "api"}}}
	}, func(c *exec.Cmd) error { return c.Start() }, func(*lang.Text) {}, nil)
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("等不到%s", what)
		}
	}
}

func TestUpgradeReplacesFilesAndRestartsServers(t *testing.T) {
	w := newWorld(t)
	u := w.upgrader(t)
	if err := u.Start("0.18.0", false); err != nil {
		t.Fatal(err)
	}
	if err := u.Start("0.18.0", false); err == nil {
		t.Error("正在更新時不能再更新一次")
	}
	until(t, "更新完成", func() bool { s := u.State().Step; return s == Done || s == Failed })
	if s := u.State(); s.Step != Done || s.To != "0.18.0" || s.Why != "" || s.Ready != "" {
		t.Fatalf("得到 %+v\n%s", s, content(w.root, "host/update/update.log"))
	}
	for name, want := range map[string]string{
		"compose.yaml": "0.18.0", "docs/new.md": "新的說明", "docs/old.md": "（沒有）", "README.md": "一樣的", "sites/README.txt": "新",
		"sites/mine/index.html": "我的網頁", ".env": "DEVDOMAIN_UI_PORT=8900", "host/token": "secret", // 使用者自己的不能動
		"host/update/backup-0.17.0/docs/old.md": "舊的說明", "host/update/backup-0.17.0/README.md": "（沒有）", "host/update/settings-0.17.0/projects.json": "{}",
	} {
		if got := content(w.root, name); got != want {
			t.Errorf("%s 是「%s」，要是「%s」", name, got, want)
		}
	}
	if got := content(w.root, "ups.txt"); got != "0.18.0 up 8443" {
		t.Errorf("啟動腳本要執行一次，沿用原本的 port。得到 %s", got)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if want := []string{"x main web", "x fix-cart web,api"}; !slices.Equal(w.started, want) {
		t.Errorf("原本在跑的要再開起來，得到 %v", w.started)
	}
	calls := w.calls()
	for _, want := range []string{"pull -q ghcr.io/mukula1221/devdomain@sha256:aaaa", "tag ghcr.io/mukula1221/devdomain@sha256:" + strings.Repeat("a", 64) + " ghcr.io/mukula1221/devdomain:0.18.0", "rmi docker.io/library/devdomain:0.15.0"} {
		if !strings.Contains(calls, want) {
			t.Errorf("少了 %s，得到\n%s", want, calls)
		}
	}
	if strings.Count(calls, "rmi") != 1 {
		t.Errorf("只能刪比上一版舊的 DevDomain image，得到\n%s", calls)
	}
	u.Clear()
	if s := u.State(); s.Step != "" || s.To != "" {
		t.Errorf("看過之後就不用再說，得到 %+v", s)
	}
}

func TestBrokenVersionIsReplacedByTheOldOne(t *testing.T) {
	defer func(old time.Duration) { liveLimit = old }(liveLimit)
	liveLimit = time.Second
	w := newWorld(t)
	w.broken = "0.18.0"
	stage := filepath.Join(w.options.Dir, "update", "0.18.0")
	put(t, stage, script("0.18.0"))
	put(t, stage, map[string]string{"compose.yaml": "0.18.0", "docs/new.md": "新的說明", "files.txt": "compose.yaml\ndocs/new.md\n"})
	j := job{From: "0.17.0", To: "0.18.0", Root: w.root, Dir: w.options.Dir, Stage: stage, Backup: filepath.Join(w.options.Dir, "update", "backup-0.17.0"), Engine: w.options.Engine, Container: "devdomain", Port: w.options.Port, UIPort: w.options.UIPort, Restart: []Running{{"x", "", []string{"web"}}}}
	var out bytes.Buffer
	err := j.do(&out)
	if err == nil || !strings.Contains(err.Error(), "443") {
		t.Errorf("要說明新版為什麼起不來，得到 %v", err)
	}
	for name, want := range map[string]string{"compose.yaml": "0.17.0", "docs/old.md": "舊的說明", "docs/new.md": "（沒有）", "running.txt": "0.17.0"} {
		if got := content(w.root, name); got != want {
			t.Errorf("%s 要換回來，得到「%s」\n%s", name, got, out.String())
		}
	}
	if len(w.started) != 1 {
		t.Errorf("換回來之後，原本在跑的也要再開起來，得到 %v", w.started)
	}
}

// 問到一半時間到了，要說的是前一次問到的原因，不是「等太久」。
func TestReasonIsNotLostAtTheDeadline(t *testing.T) {
	defer func(old time.Duration) { liveLimit = old }(liveLimit)
	liveLimit = time.Second
	w := newWorld(t)
	asked := 0
	ui := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if asked++; asked > 1 {
			<-r.Context().Done()
			return
		}
		fmt.Fprint(rw, `{"app":{"version":"0.17.0"},"service":{"state":"restarting","message":"port 443 已被其他程式佔用"}}`)
	}))
	defer ui.Close()
	j := job{Dir: w.options.Dir, Port: w.options.Port, UIPort: portOf(t, ui.URL)}
	if err := j.wait("0.17.0"); err == nil || !strings.Contains(err.Error(), "443") || asked < 2 {
		t.Errorf("問了 %d 次，得到 %v", asked, err)
	}
}

func TestReasonOfAFailedStartIsKept(t *testing.T) {
	w := newWorld(t)
	stage := filepath.Join(w.options.Dir, "update", "0.18.0")
	put(t, stage, map[string]string{"devdomain.cmd": "@exit /b 1\r\n", "devdomain.sh": "exit 1\n", "compose.yaml": "0.18.0"})
	j := job{From: "0.17.0", To: "0.18.0", Root: w.root, Dir: w.options.Dir, Stage: stage, Backup: filepath.Join(w.options.Dir, "update", "backup-0.17.0"), Engine: w.options.Engine, Container: "devdomain", Port: w.options.Port, UIPort: w.options.UIPort}
	var out bytes.Buffer
	if err := j.do(&out); err == nil || !strings.Contains(err.Error(), logName) {
		t.Errorf("要說過程寫在哪裡，得到 %v", err)
	}
	if !strings.Contains(out.String(), "新版說的最後一句話") {
		t.Errorf("新版的 container 印的內容要留著，得到\n%s", out.String())
	}
	if got := content(w.root, "running.txt"); got != "0.17.0" {
		t.Errorf("要換回來，得到 %s", got)
	}
}

func TestSwapPutsEverythingBackWhenAFileCannotBeReplaced(t *testing.T) {
	w := newWorld(t)
	stage, backup := t.TempDir(), filepath.Join(t.TempDir(), "backup")
	put(t, stage, map[string]string{"compose.yaml": "0.18.0", "a/new.txt": "新的", "host-notes": "x", "z.txt": "換不掉", "files.txt": "compose.yaml\n"})
	put(t, w.root, map[string]string{"z.txt/inside": "這裡是資料夾"})
	if err := swap(w.root, stage, backup); err == nil {
		t.Fatal("z.txt 是資料夾，換不掉，應該要失敗")
	}
	for name, want := range map[string]string{"compose.yaml": "0.17.0", "a/new.txt": "（沒有）", "docs/old.md": "舊的說明", "files.txt": content(w.root, "files.txt")} {
		if got := content(w.root, name); got != want {
			t.Errorf("%s 要換回來，得到「%s」", name, got)
		}
	}
}

func TestImageIsBuiltHereWhenItCannotBeDownloaded(t *testing.T) {
	w := newWorld(t)
	t.Setenv("FAKE_NO_PULL", "1")
	u := w.upgrader(t)
	if err := u.Start("0.18.0", false); err != nil {
		t.Fatal(err)
	}
	until(t, "更新完成", func() bool { s := u.State().Step; return s == Done || s == Failed })
	if s := u.State(); s.Step != Done {
		t.Errorf("下載不到 image 也要能更新，得到 %+v", s)
	}
}

func TestPrepareOnlyDownloads(t *testing.T) {
	w := newWorld(t)
	u := w.upgrader(t)
	if err := u.Start("0.18.0", true); err != nil {
		t.Fatal(err)
	}
	until(t, "下載好", func() bool { return u.State().Ready == "0.18.0" })
	if s := u.State(); s.Step != "" || content(w.root, "compose.yaml") != "0.17.0" {
		t.Errorf("只能下載，不能換上。得到 %+v", s)
	}
	if again := w.upgrader(t).State(); again.Ready != "0.18.0" {
		t.Errorf("重開之後要記得已經下載好了，得到 %+v", again)
	}
}

func TestOnlyInstalledCopiesUpgradeThemselves(t *testing.T) {
	for name, edit := range map[string]func(w *world){
		"用 git 管理的": func(w *world) { put(t, w.root, map[string]string{".git/HEAD": "ref"}) },
		"自行編譯":      func(w *world) { w.options.Version = "dev" },
		"沒有其他檔案":    func(w *world) { os.Remove(filepath.Join(w.root, "compose.yaml")) },
		"已經是這一版":    func(w *world) { w.options.Version = "0.18.0" },
		"比現在舊":      func(w *world) { w.options.Version = "0.19.0" },
	} {
		w := newWorld(t)
		edit(w)
		if err := w.upgrader(t).Start("0.18.0", false); err == nil {
			t.Errorf("%s，不能更新", name)
		}
	}
	w := newWorld(t)
	u := w.upgrader(t)
	if err := u.Start("../0.18.0", false); err == nil {
		t.Error("版本號會放進路徑，不能亂寫")
	}
}

func TestInterruptedUpgradeIsReported(t *testing.T) {
	w := newWorld(t)
	put(t, w.root, map[string]string{"host/update/job.json": `{"from":"0.17.0","to":"0.18.0","pid":2147480000,"backup":"D:\\x\\backup-0.17.0"}`})
	u := w.upgrader(t)
	u.Resume()
	if s := u.State(); s.Step != Failed || !strings.Contains(s.Why, "backup-0.17.0") {
		t.Errorf("做到一半停掉的要說清楚，得到 %+v", s)
	}
	if _, err := os.Stat(filepath.Join(w.options.Dir, "update", "job.json")); err == nil {
		t.Error("說過一次就好")
	}
}

func TestExtractStaysInside(t *testing.T) {
	for _, name := range []string{"x/../../evil.txt", "x//etc/evil.txt", `x/..\..\evil.txt`} {
		if runtime.GOOS != "windows" && strings.Contains(name, `\`) {
			continue // 在這裡反斜線只是檔名的一部分
		}
		file := filepath.Join(t.TempDir(), "x.zip")
		f, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		if _, err := z.Create(name); err != nil {
			t.Fatal(err)
		}
		z.Close()
		f.Close()
		if err := extract(file, t.TempDir()); err == nil {
			t.Errorf("%s 會跑到外面，要擋下來", name)
		}
	}
}
