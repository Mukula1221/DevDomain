package login

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "ps" { // 假的 docker：檔案在才算開好
		b, err := os.ReadFile(os.Getenv("FAKE_ENGINE"))
		if err != nil {
			os.Exit(1)
		}
		os.Stdout.Write(b)
		return
	}
	os.Exit(m.Run())
}

func TestFor(t *testing.T) {
	one, two := For("", "/x/devdomain-host", "devdomain"), For("", "/x/devdomain-host", "second")
	if one.Name != "DevDomain" || !strings.HasSuffix(one.Line, " login") {
		t.Errorf("得到 %+v", one)
	}
	if two.Name != "DevDomain second" || !strings.HasSuffix(two.Line, " login second") {
		t.Errorf("每一套要分開，得到 %+v", two)
	}
}

// 使用者可能很晚才打開 Podman，也可能裡面沒有這一套。
func TestWait(t *testing.T) {
	file := filepath.Join(t.TempDir(), "names")
	t.Setenv("FAKE_ENGINE", file)
	got := make(chan string, 1)
	var off atomic.Bool
	wait := func() {
		got <- Wait(t.Context(), []string{"no-such-engine", os.Args[0]}, "devdomain", 50*time.Millisecond, func() bool { return !off.Load() })
	}
	go wait()
	still := func(why string) {
		t.Helper()
		select {
		case <-got:
			t.Fatal(why)
		case <-time.After(400 * time.Millisecond):
		}
	}
	still("還沒開好就回來了")
	os.WriteFile(file, []byte("other\n"), 0o600)
	still("裡面沒有這一套")
	os.WriteFile(file, []byte("devdomain\n"), 0o600)
	select {
	case e := <-got:
		if e != os.Args[0] {
			t.Errorf("得到 %q", e)
		}
	case <-time.After(5 * time.Second):
		t.Error("開好了還在等")
	}
	os.Remove(file)
	go wait()
	still("還沒開好就回來了")
	off.Store(true)
	select {
	case e := <-got:
		if e != "" {
			t.Errorf("等的時候關掉這個設定就不要再開，得到 %q", e)
		}
	case <-time.After(5 * time.Second):
		t.Error("關掉之後還在等")
	}
}

func TestEntry(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("只有 Windows")
	}
	e := For(`Software\DevDomain-test\login`, `C:\a b\devdomain-host.exe`, "devdomain")
	t.Cleanup(func() { exec.Command("reg.exe", "delete", `HKCU\Software\DevDomain-test\login`, "/f").Run() })
	if e.On() {
		t.Fatal("一開始是關的")
	}
	for _, on := range []bool{true, true, false, false} {
		if err := e.Set(on); err != nil || e.On() != on {
			t.Fatalf("設成 %v 之後是 %v %v", on, e.On(), err)
		}
	}
	if !strings.Contains(e.Line, `conhost.exe --headless "C:\a b\devdomain-host.exe" login`) {
		t.Errorf("得到 %s", e.Line)
	}
}
