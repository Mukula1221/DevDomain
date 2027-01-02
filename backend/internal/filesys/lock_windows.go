package filesys

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	lockFileEx   = kernel32.NewProc("LockFileEx")
	unlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const (
	lockExclusive       = 2
	lockFailImmediately = 1

	errLockViolation = syscall.Errno(33)
)

func hold(f *os.File, wait bool) error {
	how := uintptr(lockExclusive)
	if !wait {
		how |= lockFailImmediately
	}
	var at syscall.Overlapped // 從第一個 byte 開始鎖一個，檔案是空的也可以
	if ok, _, err := lockFileEx.Call(f.Fd(), how, 0, 1, 0, uintptr(unsafe.Pointer(&at))); ok == 0 {
		if err == errLockViolation {
			return ErrLocked
		}
		return os.NewSyscallError("LockFileEx", err)
	}
	return nil
}

func release(f *os.File) {
	var at syscall.Overlapped
	unlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&at)))
}
