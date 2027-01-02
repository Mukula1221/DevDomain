//go:build unix

package fsutil

import (
	"os"
	"syscall"
)

// ErrLocked 是別人正在用。
var ErrLocked error = syscall.EWOULDBLOCK

// Lock 讓網頁和指令不會同時改同一份檔案。拿不到時會等到對方放開。
func Lock(path string) (unlock func(), err error) { return lock(path, syscall.LOCK_EX) }

// TryLock 跟 Lock 一樣，但是拿不到時不等，錯誤是 ErrLocked。
func TryLock(path string) (unlock func(), err error) {
	return lock(path, syscall.LOCK_EX|syscall.LOCK_NB)
}

func lock(path string, how int) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		// 只關檔不夠：剛好在開別的程式時，那個程式還拿著同一個檔，要等它換上去才會放開
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
