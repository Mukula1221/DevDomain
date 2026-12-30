//go:build !windows

package tray

import (
	"os/exec"
	"runtime"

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
	}
	cmd := exec.Command(name, target)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
