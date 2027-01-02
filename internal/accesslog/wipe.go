package accesslog

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Mukula1221/Gokula/filesys"
)

// 同時只能有一個在改，不然後改的會把先改的蓋掉。
var wiping sync.Mutex

// 換下來的舊檔，Caddy 要一點時間壓縮。每隔多久看一次、最多看幾次。
var (
	settleEvery = 100 * time.Millisecond
	settleTries = 30
)

// Clear 清掉全部的記錄，換下來的舊檔直接刪掉。
func Clear(path string) error { return wipe(path, nil, nil) }

// Remove 清掉符合的連線，其他的留著。
func Remove(path string, here Here, f Filter) error {
	return wipe(path, func(line []byte) bool {
		r, _, ok := here.read(line)
		return ok && f.Match(r)
	}, func(old string) extent { // 看得出來整個檔案都不用動的，就不用讀
		if rolled := rolledAt(path, old); !f.Since.IsZero() && rolled.Before(f.Since) {
			return nothing
		}
		if ts := first(old); !f.Until.IsZero() && ts != 0 && !seconds(ts).Before(f.Until) {
			return nothing
		}
		return some
	})
}

// extent 是一個舊檔要清掉多少。
type extent int

const (
	some extent = iota
	whole
	nothing
)

// wipe 清掉 drop 說要清的那幾行，nil 是全部。look 先看一個舊檔要不要讀，nil 是都要。清的時候 Caddy 可能剛好換了新檔，所以要做到沒有新的舊檔為止。
func wipe(path string, drop func(line []byte) bool, look func(old string) extent) error {
	wiping.Lock()
	defer wiping.Unlock()
	done := map[string]bool{}
	var failed error
	for first := true; ; first = false {
		list, err := files(path, time.Time{})
		if err != nil {
			return errors.Join(failed, err)
		}
		more := false
		for _, old := range list[:len(list)-1] {
			name := strings.TrimSuffix(old, ".gz")
			if done[name] {
				continue
			}
			done[name], more = true, true
			how := some
			if look != nil {
				how = look(old)
			}
			switch how {
			case whole:
				failed = errors.Join(failed, rewrite(name, nil))
			case some:
				failed = errors.Join(failed, rewrite(name, drop))
			}
		}
		if !first && !more {
			return failed
		}
		failed = errors.Join(failed, blank(path, drop))
	}
}

// blank 把目前這個檔案裡的那幾行抹成空白。
//
// 不能把檔案縮短。Caddy 還開著它，換過檔之後又不是接在最後面寫，縮短的話下一筆會寫在原本的位置，前面留下一整段空的。
func blank(path string, drop func(line []byte) bool) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	var at int64
	_, err = lines(f, func(line []byte) error {
		start := at
		at += int64(len(line))
		if empty(line) || (drop != nil && !drop(line)) {
			return nil
		}
		_, err := f.WriteAt(bytes.Repeat([]byte{' '}, len(line)-1), start)
		return err
	})
	return err
}

// empty 是已經抹掉的。
func empty(line []byte) bool { return line[0] == ' ' || line[0] == '\n' }

// rewrite 重寫一個換下來的舊檔，都清掉的話就刪除。name 不含 .gz。
func rewrite(name string, drop func(line []byte) bool) error {
	path := settled(name)
	if drop == nil { // 不用先讀，壞掉的才刪得掉
		return discard(name, name+".gz")
	}
	var kept bytes.Buffer
	z := gzip.NewWriter(&kept)
	left, gone, dropped := 0, 0, false
	if _, err := read(path, 0, nil, func(line []byte) error {
		if empty(line) {
			gone++
			return nil
		}
		if drop(line) {
			dropped, gone = true, gone+1
			return nil
		}
		left++
		_, err := z.Write(line)
		return err
	}); errors.Is(err, fs.ErrNotExist) { // 太舊，Caddy 剛好刪掉了
		return nil
	} else if err != nil {
		return err
	}
	if gone == 0 || (!dropped && left > 0) { // 整個都讀不出來，或沒有要清的
		return nil
	}
	if left == 0 {
		return discard(name, name+".gz")
	}
	if err := z.Close(); err != nil {
		return err
	}
	if err := filesys.WriteFile(name+".gz", kept.Bytes(), 0o600); err != nil {
		return err
	}
	return discard(name)
}

func discard(files ...string) (failed error) {
	for _, file := range files {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

// settled 等 Caddy 把舊檔壓縮好，回傳要讀哪一個。壓到一半就改的話，壓好的那個還是原本的內容。
func settled(name string) string {
	for range settleTries {
		if _, err := os.Stat(name); errors.Is(err, fs.ErrNotExist) {
			return name + ".gz"
		}
		time.Sleep(settleEvery)
	}
	return name
}
