//go:build !windows

package tray

import (
	"os"
	"os/exec"
	"runtime"
	"strings"

	"devdomain/lang"
)

// Tray 在 macOS 和 Linux 上什麼都不做。
type Tray struct{}

func New(string, func() []Item, func() func()) *Tray { return &Tray{} }

func (t *Tray) Show() error { return nil }

func (t *Tray) Notify(title, text string, click func()) {}

func (t *Tray) Ask(title, text string) bool { return false }

func (t *Tray) Close() {}

// Choose 只有 Windows 有。
func Choose(title string) (string, error) {
	return "", lang.T("這個系統不支援選擇資料夾的視窗，請直接貼上路徑")
}

// Open 用預設的程式打開網址或資料夾。
func Open(target string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	} else if os.Getenv("WSL_DISTRO_NAME") != "" { // 檔案總管和瀏覽器都在 Windows 上
		name = "explorer.exe"
		if _, err := exec.LookPath(name); err != nil { // 使用者可能設定了不要帶 Windows 的 PATH
			name = "/mnt/c/Windows/explorer.exe"
		}
		if strings.HasPrefix(target, "/") {
			out, err := exec.Command("wslpath", "-w", target).Output()
			if err != nil {
				return err
			}
			target = strings.TrimSpace(string(out))
		}
	}
	cmd := exec.Command(name, target)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
