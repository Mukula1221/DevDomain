//go:build unix

package runner

import (
	"os"
	"os/exec"
	"syscall"

	"devdomain/internal/host/scan"
)

// Hide 讓程式離開目前的終端機，在那裡按 Ctrl+C 才不會影響到它。
func Hide(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func ownConsole() {}

// Shell 執行一行指令，跟使用者在終端機打的一樣。
func Shell(command string) *exec.Cmd { return exec.Command("/bin/sh", "-c", command) }

// Background 執行一行指令，跟目前的終端機分開。
func Background(command string) *exec.Cmd {
	cmd := Shell(command)
	Hide(cmd)
	return cmd
}

// alone 讓指令自己一組，底下開的程式都在同一組裡，才能一起關。
func alone(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func send(cmd *exec.Cmd, s syscall.Signal) error { return syscall.Kill(-cmd.Process.Pid, s) }

// left 是指令開的程式還有沒有在跑的。
func left(cmd *exec.Cmd) bool { return send(cmd, 0) == nil }

func interrupt(cmd *exec.Cmd) { send(cmd, syscall.SIGTERM) }

func kill(cmd *exec.Cmd) { send(cmd, syscall.SIGKILL) }

// ExitCode 是結束代碼。被訊號停掉的，跟終端機一樣是 128 加上訊號的號碼。
func ExitCode(s *os.ProcessState) int {
	if w, ok := s.Sys().(syscall.WaitStatus); ok && w.Signaled() {
		return 128 + int(w.Signal())
	}
	return s.ExitCode()
}

// PassOn 把停止通知交給指令和底下的每個程式，回傳通知了哪些。Ctrl+C 不用，終端機會送給同一組的每個程式。
// 不能只通知 sh：Ubuntu 和 Debian 的 sh 會把指令另外開成一個程式，sh 自己結束了，server 還留著。
func PassOn(cmd *exec.Cmd, s os.Signal) []scan.Process {
	if s != syscall.SIGTERM {
		return nil
	}
	asked, _ := scan.Ask(cmd.Process.Pid) // 剛好自己結束了就不用通知
	return asked
}
