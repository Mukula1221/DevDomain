package stats

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"devdomain/internal/storage"
)

// older 數有幾格、before 之前的有幾格，really 才真的拿掉。
func older[T any](cells map[int64]T, before time.Time, really bool) (old, all int64) {
	for at := range cells {
		if all++; at < before.Unix() {
			old++
		}
	}
	if really {
		prune(cells, before)
	}
	return old, all
}

func (d *data) cut(before time.Time, really bool) (old, all int64) {
	add := func(x, y int64) { old, all = old+x, all+y }
	hour, day := hourOf(before), dayOf(before) // 有一部分在之後的那一格要留著
	add(older(d.Minutes, before, really))
	add(older(d.Hours, hour, really))
	for _, x := range []inside{d.Paths, d.Targets} {
		add(older(x.Minutes, before, really))
		add(older(x.Hours, hour, really))
		add(older(x.Days, day, really))
	}
	return old, all
}

func (s *Stats) size() (int64, error) {
	info, err := os.Stat(s.file)
	if errors.Is(err, fs.ErrNotExist) { // 還沒存過
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// Used 是統計用了多少空間。
func (s *Stats) Used() (bytes int64, oldest time.Time, err error) {
	s.mu.Lock()
	err = s.read()
	for at := range s.data.Hours {
		if t := time.Unix(at, 0); oldest.IsZero() || t.Before(oldest) {
			oldest = t
		}
	}
	s.mu.Unlock()
	if err != nil {
		return 0, oldest, err
	}
	// 平常幾分鐘才存一次，還沒存的看不出多大。
	// 磁碟滿了會存不進去，照上次存的算。這裡回傳錯誤的話，「儲存空間」整頁都看不到，就沒有地方可以清
	s.Save()
	bytes, err = s.size()
	return bytes, oldest, err
}

// Cut 清掉 before 之前的，really 是 false 時只算會清掉多少。全部存在同一個檔案，大小照比例算。
func (s *Stats) Cut(before time.Time, really bool) (storage.Cut, error) {
	out := storage.Cut{Count: storage.Unknown}
	var err error
	if out.Bytes, err = s.size(); err != nil {
		return out, err
	}
	if before.IsZero() {
		if really {
			err = s.Clear()
		}
		return out, err
	}
	s.mu.Lock()
	err = s.read()
	old, all := s.data.cut(before, really)
	s.dirty = s.dirty || (really && old > 0)
	s.mu.Unlock()
	if err == nil && really {
		err = s.Save()
	}
	out.Bytes = out.Bytes * old / max(1, all)
	return out, err
}
