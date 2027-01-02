//go:build unix

package host

import (
	"os/exec"
	"syscall"
)

// spawn 讓程式離開目前的終端機，視窗關掉之後還會繼續跑。
func spawn(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
