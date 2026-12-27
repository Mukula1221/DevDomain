//go:build unix

package fsutil

import (
	"os"
	"syscall"
)

// Lock 讓網頁和指令不會同時改同一份檔案。拿不到時會等到對方放開。
func Lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil // 關檔就會放開
}
