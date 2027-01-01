package config

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"devdomain/internal/storage"
)

// Used 是變更紀錄用了多少空間。目前的設定不算。
func (s *Store) Used() (bytes int64, oldest time.Time, err error) {
	cut, err := s.cut(time.Time{}, false)
	if ids, failed := s.entryIDs(); failed == nil && len(ids) > 0 {
		oldest = entryAt(ids[len(ids)-1])
	}
	return cut.Bytes, oldest, err
}

// Cut 清掉 before 之前的變更紀錄，really 是 false 時只算會清掉多少。目前的設定不會動到。
func (s *Store) Cut(before time.Time, really bool) (storage.Cut, error) {
	unlock, err := s.Lock()
	if err != nil {
		return storage.Cut{}, err
	}
	defer unlock()
	return s.cut(before, really)
}

func (s *Store) cut(before time.Time, really bool) (out storage.Cut, err error) {
	ids, err := s.entryIDs()
	if err != nil {
		return out, err
	}
	for _, id := range ids {
		if !storage.Before(entryAt(id), before) {
			continue
		}
		info, err := os.Stat(s.entryPath(id))
		if err == nil && really {
			err = os.Remove(s.entryPath(id))
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return out, err
		}
		out.Count, out.Bytes = out.Count+1, out.Bytes+info.Size()
	}
	return out, nil
}
