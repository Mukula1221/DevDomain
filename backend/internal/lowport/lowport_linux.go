// Package lowport 讓 container 裡的一般使用者也開得了 80 和 443。
//
// image 裡的 devdomain 執行檔帶著「可以開 1024 以下的 port」這一項權限，平常用不到：Docker 本來就讓
// container 裡的程式開任何 port，compose.yaml 也有設定。用 podman run 直接開的時候才要靠它，不然 Caddy 會起不來。
// Caddy 的執行檔不能自己帶權限，container 拿掉所有權限時會跑不起來，所以由 devdomain 交給它。
package lowport

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	bindService  = 10 // CAP_NET_BIND_SERVICE
	capVersion3  = 0x20080522
	prCapAmbient = 47
	ambientRaise = 2
)

// allowed 是這個程式有沒有這項權限。
func allowed() bool {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	_, rest, _ := strings.Cut(string(b), "CapPrm:")
	line, _, _ := strings.Cut(rest, "\n")
	caps, err := strconv.ParseUint(strings.TrimSpace(line), 16, 64)
	return err == nil && caps&(1<<bindService) != 0
}

// Give 讓接下來啟動的程式開得了 80 和 443。沒有這項權限時不改。
func Give(attr *syscall.SysProcAttr) {
	if allowed() {
		attr.AmbientCaps = append(attr.AmbientCaps, bindService)
	}
}

// Keep 給 cmd 版用：自己等一下會換成 Caddy 執行，權限要跟著過去。權限跟著執行緒，所以之後都要留在同一個。
func Keep() error {
	if !allowed() {
		return nil
	}
	runtime.LockOSThread()
	header := struct {
		version uint32
		pid     int32
	}{version: capVersion3}
	var data [2]struct{ effective, permitted, inheritable uint32 }
	if _, _, failed := syscall.RawSyscall(syscall.SYS_CAPGET, uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&data[0])), 0); failed != 0 {
		return failed
	}
	data[0].effective |= 1 << bindService
	data[0].inheritable |= 1 << bindService
	if _, _, failed := syscall.RawSyscall(syscall.SYS_CAPSET, uintptr(unsafe.Pointer(&header)), uintptr(unsafe.Pointer(&data[0])), 0); failed != 0 {
		return failed
	}
	if _, _, failed := syscall.RawSyscall6(syscall.SYS_PRCTL, prCapAmbient, ambientRaise, bindService, 0, 0, 0); failed != 0 {
		return failed
	}
	return nil
}
