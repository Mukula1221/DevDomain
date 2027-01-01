package accesslog

import (
	"errors"
	"io/fs"
	"slices"
	"time"
)

// counting 是湊滿之後，再花多久數總共有幾筆。記錄檔可以一直留著，全部數完可能要好幾分鐘。
var counting = 300 * time.Millisecond

// newest 從最新的檔案往回讀，湊滿 limit 筆、又數了一陣子就停。一個檔案裡的順序不變。
func newest[T any](path string, limit int, read func(line []byte) (T, float64, bool)) (Page[T], error) {
	out := Page[T]{Entries: []T{}}
	list, err := files(path, time.Time{})
	if err != nil {
		return out, err
	}
	var mark Mark
	var failed error
	var enough time.Time
	for _, file := range slices.Backward(list) {
		if !enough.IsZero() && time.Since(enough) > counting {
			out.More = true
			break
		}
		var part Page[T]
		last := 0.0
		done, err := readFrom(file, func(line []byte) {
			x, ts, ok := read(line)
			if ok {
				part.Keep(x, limit)
			}
			if ts != 0 {
				last = ts
			}
		})
		if errors.Is(err, fs.ErrNotExist) { // 太舊，Caddy 剛好刪掉了
			continue
		}
		failed = errors.Join(failed, err)
		if mark.Offset == 0 { // 剛換的新檔還是空的，先記著舊檔的結尾
			mark.Offset = done
		}
		if mark.Last == 0 {
			mark.Last = last
		}
		part.Last(limit - len(out.Entries))
		if len(out.Entries) < limit && len(part.Entries) > 0 {
			out.Entries = append(part.Entries, out.Entries...)
		}
		out.Matched += part.Matched
		if len(out.Entries) >= limit && enough.IsZero() {
			enough = time.Now()
		}
	}
	out.Next = mark.String()
	return out, failed
}

func readFrom(file string, each func(line []byte)) (done int64, err error) {
	return read(file, 0, nil, func(line []byte) error {
		if !empty(line) {
			each(line)
		}
		return nil
	})
}

// Latest 是最新的 limit 筆 match 說要的，舊的在前面。match 可以改內容，留下來的是改過的。
func Latest(path string, here Here, limit int, match func(*Request) bool) ([]Request, error) {
	page, err := newest(path, limit, func(line []byte) (Request, float64, bool) {
		r, ts, ok := here.read(line)
		return r, ts, ok && match(&r)
	})
	return page.Entries, err
}
