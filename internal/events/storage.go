package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"

	"devdomain/internal/storage"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// Used 是事件用了多少空間。
func (l *Log) Used() (bytes int64, oldest time.Time, err error) {
	unlock, err := l.lock()
	if errors.Is(err, fs.ErrNotExist) { // 還沒寫過
		return 0, oldest, nil
	}
	if err != nil {
		return 0, oldest, err
	}
	defer unlock()
	for i := l.olds(); i >= 0; i-- {
		b, err := os.ReadFile(l.old(i))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return bytes, oldest, err
		}
		bytes += int64(len(b))
		if list := parse(b); oldest.IsZero() && len(list) > 0 {
			oldest = list[0].At
		}
	}
	return bytes, oldest, nil
}

// Cut 清掉 before 之前的，留一筆說是誰清的。really 是 false 時只算會清掉多少。
func (l *Log) Cut(before time.Time, really bool, by string) (out storage.Cut, err error) {
	unlock, err := l.lock()
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer unlock()
	last, err := l.newest()
	if err != nil {
		return out, err
	}
	for i := l.olds(); i >= 0; i-- { // 從最舊的開始，當掉時檔案的編號還是連續的
		b, err := os.ReadFile(l.old(i))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return out, err
		}
		kept, cut := apart(b, before)
		out = out.Add(cut)
		if !really || cut.Count == 0 {
			continue
		}
		if len(kept) == 0 {
			err = os.Remove(l.old(i))
		} else {
			err = filesys.WriteFile(l.old(i), kept, 0o600)
		}
		if err != nil {
			return out, err
		}
	}
	if !really || out.Count == 0 {
		return out, nil
	}
	return out, l.add(Event{Kind: Cleared, By: by, Say: lang.T("清除以前的事件")}, last)
}

// apart 分成要留的和要清的。看不懂的那幾行留著，全部清掉時才一起清。
func apart(b []byte, before time.Time) (kept []byte, cut storage.Cut) {
	for line := range bytes.Lines(b) {
		var s struct{ At time.Time }
		if before.IsZero() || (json.Unmarshal(line, &s) == nil && !s.At.IsZero() && s.At.Before(before)) {
			cut.Count, cut.Bytes = cut.Count+1, cut.Bytes+int64(len(line))
			continue
		}
		kept = append(kept, line...)
	}
	return kept, cut
}
