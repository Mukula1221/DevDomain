package runner

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"devdomain/internal/host/scan"
	"devdomain/lang"
)

// 測試執行檔重新啟動自己，當成 hold、開發 server 或 devdomain-host。
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "hold" {
		os.Exit(Hold(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "leash" {
		os.Exit(Leash(os.Args[2:]))
	}
	stop := make(chan os.Signal, 1)
	switch os.Getenv("RUNNER_HELPER") {
	case "":
		os.Exit(m.Run())
	case "polite":
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		fmt.Println("好了", os.Getpid(), os.Getenv("PORT"))
		<-stop
		time.Sleep(100 * time.Millisecond)
		fmt.Println("收尾完成")
	case "stubborn":
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		if os.Getenv("RUNNER_CHILD") == "" {
			child := exec.Command(os.Args[0])
			child.Env, child.Stdout = append(os.Environ(), "RUNNER_CHILD=1"), os.Stdout
			if err := child.Start(); err != nil {
				panic(err)
			}
		}
		fmt.Println("好了", os.Getpid())
		time.Sleep(time.Minute)
	case "stdin":
		go func() { time.Sleep(400 * time.Millisecond); fmt.Println("還開著"); os.Exit(0) }()
		io.Copy(io.Discard, os.Stdin)
		fmt.Println("讀到結尾")
	case "environment":
		fmt.Println("PATH", len(os.Getenv("PATH")) > 0, "SECRET", os.Getenv("RUNNER_SECRET"), "ADDED", os.Getenv("RUNNER_ADDED"))
	case "leasher": // 模擬 devdomain-host 開了 ssh，之後會被強制結束
		cmd := exec.Command(os.Args[0], "leash", os.Args[0])
		cmd.Env, cmd.Stdout = append(os.Environ(), "RUNNER_HELPER=polite"), os.Stdout
		if _, err := cmd.StdinPipe(); err != nil {
			panic(err)
		}
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		time.Sleep(time.Minute)
	case "exit3":
		fmt.Fprintln(os.Stderr, "原因")
		os.Exit(3)
	case "host": // 模擬 devdomain-host，之後會被強制結束
		dir := os.Getenv("RUNNER_DIR")
		if _, err := New(func() {}).Start(Spec{Server: "web", Folder: dir, Command: helper("polite"), Log: filepath.Join(dir, "log")}, limits); err != nil {
			panic(err)
		}
		time.Sleep(time.Minute)
	}
}

var limits = Limits{Wait: 5 * time.Second, Runs: 5, Size: 1 << 20}

// helper 是啟動測試用 server 的指令。用指令設定環境變數，才跟真的使用者填的一樣。
func helper(mode string) string {
	if runtime.GOOS == "windows" {
		return `set RUNNER_HELPER=` + mode + `&& "` + os.Args[0] + `"`
	}
	return "RUNNER_HELPER=" + mode + " '" + os.Args[0] + "'"
}

type kit struct {
	t   *testing.T
	r   *Runner
	dir string
}

func open(t *testing.T) *kit {
	k := &kit{t, New(func() {}), t.TempDir()}
	t.Cleanup(k.r.Close)
	return k
}

func (k *kit) spec(server, command string) Spec {
	return Spec{Project: "x", Server: server, Folder: k.dir, Command: command, Port: 51234, Env: []string{"PORT=51234"}, Log: filepath.Join(k.dir, "logs", server)}
}

func (k *kit) start(server, command string, l Limits) Job {
	k.t.Helper()
	j, err := k.r.Start(k.spec(server, command), l)
	if err != nil {
		k.t.Fatal(err)
	}
	return j
}

func (k *kit) log(server string) string {
	k.t.Helper()
	folder := filepath.Join(k.dir, "logs", server)
	runs := Runs(folder)
	if len(runs) == 0 {
		return ""
	}
	c, err := k.r.Read(folder, runs[0].ID, 0, 1<<20)
	if err != nil {
		k.t.Fatal(err)
	}
	return c.Text
}

func until(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("等不到%s", what)
}

// pids 是 server 自己印出來的 PID。
func pids(text string) []int {
	var out []int
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(line, "好了 "); ok {
			n, _ := strconv.Atoi(strings.Fields(rest)[0])
			out = append(out, n)
		}
	}
	return out
}

// 不能用 scan.Started，在 macOS 上不會真的去查。
func alive(pid int) bool { _, err := scan.Inspect(pid); return err == nil }

func TestStartAndStop(t *testing.T) {
	t.Parallel()
	k := open(t)
	j := k.start("web", helper("polite"), limits)
	if j.Failed || j.Stopping || j.PID == 0 || j.ID == "" {
		t.Errorf("剛啟動的狀態不對：%+v", j)
	}
	until(t, "server 印出內容", 10*time.Second, func() bool { return strings.Contains(k.log("web"), " 51234") })
	if _, err := k.r.Start(k.spec("web", helper("polite")), limits); err == nil {
		t.Error("同一個 server 不能重複啟動")
	}
	server := pids(k.log("web"))
	if len(server) != 1 || !alive(server[0]) {
		t.Fatalf("找不到 server：%s", k.log("web"))
	}
	time.Sleep(brief) // 太早停的話不會收尾
	k.r.Stop(j.ID)
	if alive(server[0]) || alive(j.PID) {
		t.Error("停止之後還在跑")
	}
	text := k.log("web")
	for _, want := range []string{helper("polite"), k.dir, "收尾完成", "已停止"} {
		if !strings.Contains(text, want) {
			t.Errorf("log 裡沒有 %q：\n%s", want, text)
		}
	}
	if jobs := k.r.Jobs(); len(jobs) != 0 {
		t.Errorf("自己停掉的不算失敗：%+v", jobs)
	}
}

func TestStubborn(t *testing.T) {
	t.Parallel()
	k := open(t)
	short := limits
	short.Wait = 300 * time.Millisecond
	j := k.start("web", helper("stubborn"), short)
	until(t, "兩個程式", 10*time.Second, func() bool { return len(pids(k.log("web"))) == 2 })
	time.Sleep(brief)
	begin := time.Now()
	k.r.Stop(j.ID)
	if took := time.Since(begin); took < 250*time.Millisecond || took > 3*time.Second {
		t.Errorf("等了 %v 才停", took)
	}
	for _, pid := range pids(k.log("web")) {
		if alive(pid) {
			t.Errorf("%d 還在跑", pid)
		}
	}
}

func TestStopRightAway(t *testing.T) {
	t.Parallel()
	k := open(t)
	for _, wait := range []time.Duration{0, 5 * time.Millisecond, 30 * time.Millisecond, 100 * time.Millisecond} {
		j := k.start("web", helper("polite"), limits)
		time.Sleep(wait)
		begin := time.Now()
		k.r.Stop(j.ID)
		if took := time.Since(begin); took > 2*time.Second {
			t.Errorf("啟動 %v 之後停止，等了 %v", wait, took)
		}
	}
}

func TestStdinStaysOpen(t *testing.T) {
	t.Parallel()
	k := open(t)
	k.start("web", helper("stdin"), limits)
	until(t, "server 結束", 10*time.Second, func() bool { return k.r.Jobs()[0].Failed })
	if text := k.log("web"); !strings.Contains(text, "還開著") || strings.Contains(text, "讀到結尾") {
		t.Errorf("標準輸入要一直開著：\n%s", text)
	}
}

func TestFailure(t *testing.T) {
	t.Parallel()
	changed := make(chan struct{}, 10)
	k := open(t)
	k.r = New(func() { changed <- struct{}{} })
	command := "echo one&& echo two&& exit 3"
	j := k.start("web", command, limits)
	k.r.Ready(j.ID)
	select {
	case <-changed:
	case <-time.After(10 * time.Second):
		t.Fatal("結束了要通知")
	}
	jobs := k.r.Jobs()
	if len(jobs) != 1 || !jobs[0].Failed || !jobs[0].Ready || jobs[0].Code != 3 || !slices.Equal(jobs[0].Lines, []string{"one", "two"}) {
		t.Fatalf("失敗的狀態不對：%+v", jobs)
	}
	if text := k.log("web"); !strings.Contains(text, "結束代碼 3") {
		t.Errorf("log 最後要寫結束代碼：\n%s", text)
	}
	k.r.Fail(k.spec("api", "npm run dev"), lang.T("還沒安裝套件"))
	if jobs := k.r.Jobs(); len(jobs) != 2 || !jobs[1].Failed || !slices.Equal(jobs[1].Lines, []string{"還沒安裝套件"}) {
		t.Errorf("沒有真的啟動也要留下原因：%+v", jobs)
	}
	k.r.Clear(jobs[0].ID)
	if jobs := k.r.Jobs(); len(jobs) != 1 || jobs[0].Server != "api" {
		t.Errorf("關閉之後還在：%+v", jobs)
	}
	k.start("api", helper("polite"), limits)
	if jobs := k.r.Jobs(); len(jobs) != 1 || jobs[0].Failed {
		t.Errorf("再啟動一次，上次的失敗就不用留：%+v", jobs)
	}
	k.r.Clear(k.r.Jobs()[0].ID)
	if len(k.r.Jobs()) != 1 {
		t.Error("還在跑的不能只是清掉")
	}
	k.r.Close()
}

func TestCommandNotFound(t *testing.T) {
	k := open(t)
	k.start("web", "devdomain-no-such-program", limits)
	until(t, "失敗", 10*time.Second, func() bool { return k.r.Jobs()[0].Failed })
	if j := k.r.Jobs()[0]; j.Code == 0 || !strings.Contains(strings.Join(j.Lines, ""), "devdomain-no-such-program") {
		t.Errorf("要說明是哪個指令：%+v", j)
	}
	if _, err := k.r.Start(Spec{Server: "gone", Folder: filepath.Join(k.dir, "gone"), Command: "echo", Log: k.dir}, limits); err == nil {
		t.Error("資料夾不存在要說明")
	}
}

func TestCloseStopsAll(t *testing.T) {
	t.Parallel()
	k := open(t)
	k.start("web", helper("polite"), limits)
	k.start("api", helper("polite"), limits)
	until(t, "兩個 server", 10*time.Second, func() bool { return len(pids(k.log("web"))) == 1 && len(pids(k.log("api"))) == 1 })
	servers := append(pids(k.log("web")), pids(k.log("api"))...)
	k.r.Close()
	for _, pid := range servers {
		if alive(pid) {
			t.Errorf("%d 還在跑", pid)
		}
	}
	if _, err := k.r.Start(k.spec("web", helper("polite")), limits); err == nil {
		t.Error("關閉之後不能再啟動")
	}
}

func TestHoldFollowsHost(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	host := exec.Command(os.Args[0])
	host.Env, host.Stderr = append(os.Environ(), "RUNNER_HELPER=host", "RUNNER_DIR="+dir), os.Stderr
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Process.Kill(); host.Wait() })
	log := func() string {
		runs := Runs(filepath.Join(dir, "log"))
		if len(runs) == 0 {
			return ""
		}
		b, _ := os.ReadFile(filepath.Join(dir, "log", runs[0].ID+".log"))
		return string(b)
	}
	until(t, "server 開好", 10*time.Second, func() bool { return len(pids(log())) == 1 })
	server := pids(log())[0]
	host.Process.Kill()
	until(t, "server 跟著收掉", 5*time.Second, func() bool { return !alive(server) })
}

// devdomain-host 被強制結束時，ssh 不能留在背景。
func TestLeashFollowsHost(t *testing.T) {
	host := exec.Command(os.Args[0])
	host.Env = append(os.Environ(), "RUNNER_HELPER=leasher")
	out, err := host.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	line := make([]byte, 64)
	n, err := out.Read(line)
	if err != nil {
		t.Fatal(err)
	}
	inside := pids(string(line[:n]) + "\n")
	if len(inside) != 1 || !alive(inside[0]) {
		t.Fatalf("沒有開起來：%q", line[:n])
	}
	host.Process.Kill()
	host.Wait()
	until(t, "跟著結束", 3*time.Second, func() bool { return !alive(inside[0]) })
}

func TestLeashPassesResult(t *testing.T) {
	cmd := exec.Command(os.Args[0], "leash", os.Args[0])
	cmd.Env = append(os.Environ(), "RUNNER_HELPER=exit3")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	var said strings.Builder
	cmd.Stderr = &said
	cmd.Run()
	if code := cmd.ProcessState.ExitCode(); code != 3 || !strings.Contains(said.String(), "原因") {
		t.Errorf("得到 %d %q", code, said.String())
	}
	missing := exec.Command(os.Args[0], "leash", "devdomain-no-such-program")
	if missing.Run(); missing.ProcessState.ExitCode() != 1 {
		t.Errorf("得到 %d", missing.ProcessState.ExitCode())
	}
}

func TestCleanEnvironment(t *testing.T) {
	t.Setenv("RUNNER_SECRET", "終端機裡的東西")
	t.Setenv("DEVDOMAIN_HOST_DIR", "x")
	k := open(t)
	s := k.spec("web", helper("environment"))
	s.Env = []string{"RUNNER_ADDED=有"}
	if _, err := k.r.Start(s, limits); err != nil {
		t.Fatal(err)
	}
	until(t, "結束", 10*time.Second, func() bool { return k.r.Jobs()[0].Failed })
	want := "PATH true SECRET  ADDED 有"
	if runtime.GOOS != "windows" { // 其他系統沿用終端機的，不然找不到使用者裝的工具
		want = "PATH true SECRET 終端機裡的東西 ADDED 有"
	}
	if text := k.log("web"); !strings.Contains(text, want) {
		t.Errorf("要有 %q：\n%s", want, text)
	}
	env, err := Environment()
	if err != nil || slices.ContainsFunc(env, func(s string) bool { return strings.HasPrefix(s, "DEVDOMAIN_") }) {
		t.Errorf("DevDomain 自己的變數不能傳下去：%v", err)
	}
}
