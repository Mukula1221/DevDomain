package runner

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"devdomain/internal/storage"
)

// eachLog 走過 root 底下全部的 log。還沒啟動過時沒有這個資料夾。
func eachLog(root string, use func(path string, info fs.FileInfo) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".log") {
			return err
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return use(path, info)
	})
}

// Used 是 root 底下的 log 用了多少空間。
func Used(root string) (storage.Item, error) {
	out := storage.Item{Kind: storage.Servers}
	err := eachLog(root, func(_ string, info fs.FileInfo) error {
		out.Bytes += info.Size()
		if at := info.ModTime(); out.Oldest.IsZero() || at.Before(out.Oldest) {
			out.Oldest = at
		}
		return nil
	})
	return out, err
}

// Cut 刪掉 root 底下最後一次寫入在 before 之前的 log，really 是 false 時只算會刪掉多少。還在寫的不刪。
func (r *Runner) Cut(root string, before time.Time, really bool) (out storage.Cut, err error) {
	var failed error
	err = eachLog(root, func(path string, info fs.FileInfo) error {
		if !storage.Before(info.ModTime(), before) {
			return nil
		}
		r.mu.Lock() // 看完到刪掉之間，不能剛好有人開始用
		defer r.mu.Unlock()
		if slices.ContainsFunc(r.jobs, func(j *job) bool { return !j.Failed && j.log != nil && j.log.path == path }) {
			return nil
		}
		if really {
			if err := os.Remove(path); err != nil { // 有一個刪不掉，其他的照樣刪
				failed = errors.Join(failed, err)
				return nil
			}
			delete(r.logs, path)
		}
		out.Count, out.Bytes = out.Count+1, out.Bytes+info.Size()
		return nil
	})
	return out, errors.Join(err, failed)
}
