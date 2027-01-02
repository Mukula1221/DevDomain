//go:build unix

package filesys

import (
	"errors"
	"os"
	"syscall"
)

func hold(f *os.File, wait bool) error {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	err := syscall.Flock(int(f.Fd()), how)
	for errors.Is(err, syscall.EINTR) { // 等的時候被系統訊號打斷，不是拿不到
		err = syscall.Flock(int(f.Fd()), how)
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrLocked
	}
	return err
}

// 只關檔不夠：剛好在開別的程式時，那個程式還拿著同一個檔，要等它換上去才會放開
func release(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
