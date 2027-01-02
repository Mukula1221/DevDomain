package filesys

import (
	"errors"
	"os"
	"sync"
)

// ErrLocked 是別人正在用。用 errors.Is 比對。
var ErrLocked = errors.New("file is locked")

// 還沒放開的檔。丟掉 unlock 的人還是要鎖得住，少了這裡，Go 回收記憶體時會把檔關掉，鎖就不見了
var holding sync.Map

// Lock 鎖住 path，別人已經拿著的話會一直等。用完呼叫 unlock，呼叫很多次也沒關係。
// 同一個程式裡的其他 goroutine 和別的程式都算別人。程式結束或當掉時，系統會自己放開，
// 所以想一路鎖到程式結束的話，可以不呼叫 unlock。
//
// path 要另外用一個檔，例如存 config.json 時鎖 config.json.lock，沒有的話會建立。
// 直接鎖要存的檔，在 Windows 上會存不進去。放開之後那個檔會留著，不要刪：
// 刪掉的那一刻有人剛好在等，會變成兩個人都拿到。
//
// 只擋得住同樣會來鎖的程式，擋不住直接去改檔案的。
func Lock(path string) (unlock func(), err error) { return lock(path, true) }

// TryLock 跟 Lock 一樣，但是別人拿著時不等，馬上回傳 ErrLocked。
func TryLock(path string) (unlock func(), err error) { return lock(path, false) }

func lock(path string, wait bool) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := hold(f, wait); err != nil {
		f.Close()
		return nil, err
	}
	holding.Store(f, nil)
	return sync.OnceFunc(func() {
		holding.Delete(f)
		release(f)
		f.Close()
	}), nil
}
