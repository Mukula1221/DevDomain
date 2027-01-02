package filesys

import (
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// WriteFile 存檔。先寫到同一個資料夾的暫存檔，寫完才換掉原本的，所以寫到一半當掉或磁碟滿了，原本的內容還在。
// 當掉時會留下 .tmp- 開頭的暫存檔，可以刪掉。
//
// 參數跟 os.WriteFile 一樣，有兩個地方不同：檔案已經在的話，權限也會換成 perm。
// path 是捷徑（symlink）的話，捷徑會換成一般的檔案，原本指到的檔案不變。
//
// Windows 不讓人換掉別人正在打開的檔案，這時候會一直重試，最多 1 秒。
func WriteFile(path string, data []byte, perm os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	// 成功之後不能刪，那個名稱可能已經是別人的了
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replace(tmp.Name(), path)
}

// 每次等一樣短。等待的時間加倍的話，1 秒內只試得到十次，一直有人讀的時候會剛好每次都撞到
func replace(from, to string) error {
	err := os.Rename(from, to)
	for end := time.Now().Add(time.Second); err != nil && runtime.GOOS == "windows" && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
		err = os.Rename(from, to)
	}
	return err
}
