package runner

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"devdomain/internal/host/scan"
)

const (
	createNoWindow = 0x08000000
	utf8Page       = 65001
	terminate      = 0x0001
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	setCtrlHandler   = kernel32.NewProc("SetConsoleCtrlHandler")
	sendCtrlEvent    = kernel32.NewProc("GenerateConsoleCtrlEvent")
	consolePrograms  = kernel32.NewProc("GetConsoleProcessList")
	setConsoleOutput = kernel32.NewProc("SetConsoleOutputCP")
	setConsoleInput  = kernel32.NewProc("SetConsoleCP")
)

// Hide 讓程式不要跳出黑色的視窗。hold 會有一個看不見的主控台，server 也會用同一個。
func Hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

func ownConsole() {
	// devdomain-host 是自己一組的程式，Windows 會讓它底下的程式都收不到 Ctrl+C，要恢復才行
	setCtrlHandler.Call(0, 0)
	// 不換成 UTF-8 的話，dotnet 和 cmd 的中文訊息會是 Big5
	setConsoleOutput.Call(utf8Page)
	setConsoleInput.Call(utf8Page)
}

// alone 不用做事，同一個主控台的程式就是一組。
func alone(*exec.Cmd) {}

// Shell 執行一行指令，跟使用者在終端機打的一樣。
func Shell(command string) *exec.Cmd {
	cmd := &exec.Cmd{Path: scan.SystemFile("cmd.exe")}
	// cmd 有自己的引號規則：/s 加上最外面這一對引號，中間的內容就會原封不動
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /d /s /c "` + command + `"`}
	return cmd
}

// Background 執行一行指令，不會跳出視窗。
func Background(command string) *exec.Cmd {
	cmd := Shell(command)
	cmd.SysProcAttr.HideWindow, cmd.SysProcAttr.CreationFlags = true, createNoWindow
	return cmd
}

// others 是同一個主控台裡的其他程式。
func others() []uint32 {
	buf := make([]uint32, 64)
	for {
		n, _, _ := consolePrograms.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if int(n) > len(buf) { // 放不下，換大一點再問一次
			buf = make([]uint32, n)
			continue
		}
		var out []uint32
		for _, pid := range buf[:n] {
			if int(pid) != os.Getpid() {
				out = append(out, pid)
			}
		}
		return out
	}
}

// left 是指令開的程式還有沒有在跑的。只看同一個主控台的，跟在終端機按 Ctrl+C 影響到的一樣。
// 例如 dotnet 編譯時會留下共用的背景程式，別的編譯可能正在用，不能一起關。
func left(*exec.Cmd) bool { return len(others()) > 0 }

func interrupt(*exec.Cmd) { sendCtrlEvent.Call(syscall.CTRL_C_EVENT, 0) }

// ExitCode 是結束代碼。
func ExitCode(s *os.ProcessState) int { return s.ExitCode() }

// PassOn 不用做事，停止通知會送給同一個主控台的每個程式。
func PassOn(*exec.Cmd, os.Signal) []scan.Process { return nil }

func kill(cmd *exec.Cmd) {
	scan.Kill(cmd.Process.Pid) // 剛開起來、還沒接上主控台的也找得到
	for _, pid := range others() {
		if h, err := syscall.OpenProcess(terminate, false, pid); err == nil {
			syscall.TerminateProcess(h, 1)
			syscall.CloseHandle(h)
		}
	}
}
