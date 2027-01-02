//go:build !windows

package tray

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 在 WSL 裡，檔案總管和瀏覽器都在 Windows 上。
func TestOpenInWSL(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("只有 Linux 會在 WSL 裡")
	}
	bin := t.TempDir()
	said := filepath.Join(bin, "said")
	for name, script := range map[string]string{
		"explorer.exe": "#!/bin/sh\necho \"explorer $1\" >> " + said + "\nexit 1\n",
		"wslpath":      "#!/bin/sh\necho \"W:$2\"\n",
		"xdg-open":     "#!/bin/sh\necho \"xdg $1\" >> " + said + "\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("WSL_DISTRO_NAME", "")
	opened := func(target, want string) {
		t.Helper()
		if err := Open(target); err != nil {
			t.Fatal(err)
		}
		for range 100 {
			if b, _ := os.ReadFile(said); strings.Contains(string(b), want+"\n") {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		b, _ := os.ReadFile(said)
		t.Errorf("要執行 %q，得到 %q", want, b)
	}
	opened("/work/shop", "xdg /work/shop")
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	opened("/work/shop", "explorer W:/work/shop")
	opened("https://shop.localhost", "explorer https://shop.localhost")
}
