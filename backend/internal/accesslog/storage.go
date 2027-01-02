package accesslog

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"devdomain/internal/storage"
)

// rolledAt 是舊檔什麼時候換下來的，裡面的都比這個時間早。
func rolledAt(path, old string) time.Time {
	m := rolledName.FindStringSubmatch(strings.TrimPrefix(filepath.Base(old), strings.TrimSuffix(filepath.Base(path), ".log")))
	if m == nil {
		return time.Time{}
	}
	at, _ := time.Parse("2006-01-02T15-04-05.000", m[1])
	return at
}

func sizeOf(file string) int64 {
	if info, err := os.Stat(file); err == nil {
		return info.Size()
	}
	return 0
}

// Used 是記錄檔用了多少空間。還在寫的那個檔案，抹成空白的不算，清除之後才會變少。
func Used(path string) (bytes int64, oldest time.Time, err error) {
	list, err := files(path, time.Time{})
	if err != nil {
		return 0, oldest, err
	}
	for _, old := range list[:len(list)-1] {
		bytes += sizeOf(old)
	}
	now, err := split(path, time.Time{})
	return bytes + now.older, Oldest(path), err
}

// parts 是一個檔案裡，某個時間之前的和全部的各有幾個 byte。
type parts struct{ older, all int64 }

func split(file string, before time.Time) (p parts, err error) {
	_, err = read(file, 0, nil, func(line []byte) error {
		if empty(line) {
			return nil
		}
		p.all += int64(len(line))
		if ts := timeOf(line); before.IsZero() || (ts != 0 && seconds(ts).Before(before)) {
			p.older += int64(len(line))
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return p, err
}

// Cut 清掉 before 之前的，really 是 false 時只算會清掉多少。整個檔案都要清的不用讀，磁碟滿了也清得掉。
func Cut(path string, before time.Time, really bool) (out storage.Cut, err error) {
	out.Count = storage.Unknown
	list, err := files(path, time.Time{})
	if err != nil {
		return out, err
	}
	look := func(old string) extent {
		rolled := rolledAt(path, old)
		switch {
		case before.IsZero(), !rolled.IsZero() && rolled.Before(before):
			return whole
		case !seconds(first(old)).Before(before):
			return nothing
		}
		return some
	}
	for i, file := range list {
		how := some
		if i < len(list)-1 {
			how = look(file)
		}
		switch how {
		case whole:
			out.Bytes += sizeOf(file)
		case some: // 壓縮過的照比例算
			p, err := split(file, before)
			if err != nil {
				return out, err
			}
			if size := sizeOf(file); i == len(list)-1 {
				out.Bytes += p.older
			} else if p.all > 0 {
				out.Bytes += size * p.older / p.all
			}
		}
	}
	if !really {
		return out, nil
	}
	var drop func(line []byte) bool // nil 是全部
	if !before.IsZero() {
		drop = func(line []byte) bool { ts := timeOf(line); return ts != 0 && seconds(ts).Before(before) }
	}
	return out, wipe(path, drop, look)
}
