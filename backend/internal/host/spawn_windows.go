package host

import (
	"errors"
	"os/exec"
	"syscall"
)

const (
	detachedProcess   = 0x00000008
	breakawayFromJob  = 0x01000000
	newProcessGroup   = 0x00000200
	errorAccessDenied = syscall.Errno(5)
)

// spawn 讓程式離開目前的視窗。有些終端機和編輯器關掉時，會把底下的程式一起關掉，所以能離開就離開。
func spawn(cmd *exec.Cmd) error {
	start := func(flags uint32) error {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
		return cmd.Start()
	}
	err := start(detachedProcess | newProcessGroup | breakawayFromJob)
	if errors.Is(err, errorAccessDenied) { // 對方不讓底下的程式離開
		*cmd = exec.Cmd{Path: cmd.Path, Args: cmd.Args, Dir: cmd.Dir, Stdout: cmd.Stdout, Stderr: cmd.Stderr}
		err = start(detachedProcess | newProcessGroup)
	}
	return err
}
