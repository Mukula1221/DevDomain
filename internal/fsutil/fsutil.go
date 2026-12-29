// Package fsutil 放存檔用的小工具。
package fsutil

import (
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// WriteFile 先寫到暫存檔再改名。寫到一半斷電或出錯時，原本的檔案不會壞掉。
func WriteFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replace(tmp.Name(), path)
}

// replace 用 from 蓋掉 to。在 Windows 上，剛寫好的檔案有時會被別的程式打開一下，例如防毒軟體，
// 那時候蓋不掉。量過幾毫秒就好，最多等一秒。
func replace(from, to string) error {
	err := os.Rename(from, to)
	for wait := time.Millisecond; err != nil && runtime.GOOS == "windows" && wait < time.Second; wait *= 2 {
		time.Sleep(wait)
		err = os.Rename(from, to)
	}
	return err
}
