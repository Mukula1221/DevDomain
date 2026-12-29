//go:build !unix

package fsutil

import (
	"errors"

	"devdomain/lang"
)

// ErrLocked 是別人正在用。
var ErrLocked = errors.New("locked")

// TryLock 也只有 container 裡會用到。
func TryLock(path string) (unlock func(), err error) { return Lock(path) }

// Lock 只有 container 裡會用到。devdomain-host 在 Windows 上只用到同一個套件的其他函式。
func Lock(string) (unlock func(), err error) {
	return nil, lang.T("這個系統不支援鎖定檔案")
}
