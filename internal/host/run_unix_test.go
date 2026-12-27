//go:build unix

package host

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"devdomain/internal/host/command"
	"devdomain/internal/host/scan"
)

// 別的程式要 devdomain run 停下來時，跟直接停掉那個指令一樣。
func TestRunStopped(t *testing.T) {
	k, main, _ := remembered(t)
	t.Setenv("HOST_HELPER", "given")
	t.Setenv("HOST_LABEL", "terminal")
	t.Chdir(filepath.Join(main, "web"))
	done := make(chan int, 1)
	go func() { done <- command.RunHere([]string{os.Args[0]}, k.o, &strings.Builder{}) }()
	k.until("接上專案", 10*time.Second, func() bool { return k.get("shop.localhost", "/") == "terminal /" })
	pid := k.pid("web")
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 143 {
			t.Errorf("結束代碼要跟終端機一樣是 143，得到 %d", code)
		}
	case <-time.After(5 * time.Second):
		scan.Kill(pid)
		t.Fatal("收到停止通知，但是沒有停")
	}
	if _, alive := scan.Started(pid); alive {
		t.Error("server 還在跑")
	}
}
