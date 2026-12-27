package sdk

import (
	"os/exec"
	"syscall"
)

const (
	suffix  = ".exe"
	venvBin = "Scripts"
)

// hide 不要跳出黑色的視窗。
func hide(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
