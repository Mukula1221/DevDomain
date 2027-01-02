package scan

import (
	"bufio"
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 測試執行檔重新啟動自己，當成真的子程式來查。
func TestMain(m *testing.M) {
	switch os.Getenv("SCAN_HELPER") {
	case "sleep":
		time.Sleep(time.Minute)
	case "spawn":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "SCAN_HELPER=sleep")
		if err := child.Start(); err != nil {
			panic(err)
		}
		os.Stdout.WriteString(strconv.Itoa(child.Process.Pid) + "\n")
		time.Sleep(time.Minute)
	default:
		os.Exit(m.Run())
	}
}

func helper(t *testing.T, mode, dir string) (pid int, out *bufio.Reader) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env, cmd.Dir = append(os.Environ(), "SCAN_HELPER="+mode), dir
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-exited })
	return cmd.Process.Pid, bufio.NewReader(pipe)
}

func gone(pid int, within time.Duration) bool {
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if _, err := Inspect(pid); err != nil {
			return true
		}
	}
	return false
}

func TestSocketsFindsOwnListener(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1", "0.0.0.0"} {
		l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
		if err != nil {
			t.Skipf("這個環境開不了 %s：%v", host, err)
		}
		defer l.Close()
		want := Socket{PID: os.Getpid(), Addr: netip.AddrPortFrom(netip.MustParseAddr(host), uint16(l.Addr().(*net.TCPAddr).Port))}
		if host == "0.0.0.0" { // Go 開的是 :: 或 0.0.0.0，兩種都代表所有位址
			want.Addr = l.Addr().(*net.TCPAddr).AddrPort()
		}
		all, err := Sockets()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(all, want) {
			t.Errorf("找不到自己開的 %v", want)
		}
	}
}

func TestDatagramsFindsOwnPort(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1"} {
		c, err := net.ListenPacket("udp", net.JoinHostPort(host, "0"))
		if err != nil {
			t.Skipf("這個環境開不了 %s：%v", host, err)
		}
		defer c.Close()
		want := Socket{PID: os.Getpid(), Addr: netip.AddrPortFrom(netip.MustParseAddr(host), uint16(c.LocalAddr().(*net.UDPAddr).Port))}
		all, err := Datagrams()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(all, want) {
			t.Errorf("找不到自己開的 %v", want)
		}
	}
}

func TestInspectChild(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := helper(t, "sleep", dir)
	p, err := Inspect(pid)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(p.Folder, dir) {
		t.Errorf("資料夾是 %q，要的是 %q", p.Folder, dir)
	}
	if p.PID != pid || p.Parent != os.Getpid() || p.Started == 0 {
		t.Errorf("程式的資料不對：%+v", p)
	}
	exe := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if p.Name != exe || !strings.Contains(p.Command, exe) {
		t.Errorf("名稱是 %q、指令是 %q，要有 %q", p.Name, p.Command, exe)
	}
}

func TestInspectMissing(t *testing.T) {
	pid, _ := helper(t, "sleep", t.TempDir())
	p, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	p.Kill()
	if !gone(pid, 3*time.Second) {
		t.Error("程式結束了還查得到")
	}
}

func TestWaitExit(t *testing.T) {
	pid, _ := helper(t, "sleep", t.TempDir())
	p, err := Inspect(pid)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { WaitExit(t.Context(), p); close(done) }()
	select {
	case <-done:
		t.Fatal("程式還在跑就回來了")
	case <-time.After(400 * time.Millisecond):
	}
	if err := Kill(pid); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("程式結束一秒後還沒回來")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	WaitExit(ctx, Process{PID: os.Getpid()}) // ctx 結束也要回來，不然測試會卡住
}

func TestKillTree(t *testing.T) {
	pid, out := helper(t, "spawn", t.TempDir())
	line, err := out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	if err := Kill(pid); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{pid, child} {
		if _, err := Inspect(id); err == nil {
			t.Error("Kill 回來的時候，程式就要已經停了")
		}
	}
}

func TestParseLsof(t *testing.T) {
	got := parseLsof("p812\nf23\ntIPv4\nn127.0.0.1:3000\nf24\ntIPv6\nn[::1]:3000\np90\nf7\ntIPv6\nn*:5000\nf8\ntIPv4\nn*:5001\n")
	want := []Socket{
		{812, netip.MustParseAddrPort("127.0.0.1:3000")},
		{812, netip.MustParseAddrPort("[::1]:3000")},
		{90, netip.MustParseAddrPort("[::]:5000")},
		{90, netip.MustParseAddrPort("0.0.0.0:5001")},
	}
	if !slices.Equal(got, want) {
		t.Errorf("得到 %v\n要的 %v", got, want)
	}
}

func TestParsePS(t *testing.T) {
	p, err := parsePS(77, "  812 Sat Dec 26 23:44:05 2026 node /work/shop/node_modules/.bin/vite --port 5173\n")
	if err != nil {
		t.Fatal(err)
	}
	if p.Parent != 812 || p.Name != "node" || p.Command != "node /work/shop/node_modules/.bin/vite --port 5173" || p.Started == 0 {
		t.Errorf("得到 %+v", p)
	}
	if _, err := parsePS(77, ""); err == nil {
		t.Error("ps 沒有輸出代表程式不在了，要回傳錯誤")
	}
}

func TestUnder(t *testing.T) {
	pid, out := helper(t, "spawn", t.TempDir())
	line, err := out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Kill(pid) })
	other, _ := helper(t, "sleep", t.TempDir())
	roots := map[int]bool{pid: true}
	for _, id := range []int{pid, child} {
		if root, ok := Under(id, roots); !ok || root != pid {
			t.Errorf("%d 要算在 %d 底下，得到 %d %v", id, pid, root, ok)
		}
	}
	if _, ok := Under(child, map[int]bool{os.Getpid(): true}); !ok {
		t.Error("隔好幾層也要找得到")
	}
	for _, id := range []int{other, os.Getpid(), 0} {
		if root, ok := Under(id, roots); ok {
			t.Errorf("%d 不在底下，得到 %d", id, root)
		}
	}
}
