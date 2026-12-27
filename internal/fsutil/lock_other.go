//go:build !unix

package fsutil

import "errors"

// Lock 只有 container 裡會用到。devdomain-host 在 Windows 上只用到同一個套件的其他函式。
func Lock(string) (unlock func(), err error) {
	return nil, errors.New("這個系統不支援鎖定檔案")
}
