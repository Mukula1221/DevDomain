package prepare

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// hide 讓 git 不要跳出黑色的視窗。
func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
