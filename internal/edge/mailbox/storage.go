package mailbox

import (
	"os"
	"slices"
	"time"

	"devdomain/internal/storage"
)

// Used 是信件用了多少空間。
func (b *Box) Used() storage.Item {
	out := storage.Item{Kind: storage.Mail}
	for _, l := range b.List() { // 新的在前面
		out.Bytes, out.Oldest = out.Bytes+l.Size, l.At
	}
	if info, err := os.Stat(b.indexFile()); err == nil && out.Bytes > 0 {
		out.Bytes += info.Size()
	}
	return out
}

// Cut 清掉 before 之前收到的，really 是 false 時只算會清掉多少。
func (b *Box) Cut(before time.Time, really bool) (out storage.Cut, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	gone := func(l Letter) bool { return storage.Before(l.At, before) }
	for _, l := range b.letters {
		if gone(l) {
			out.Count, out.Bytes = out.Count+1, out.Bytes+l.Size
			if really {
				b.stale = append(b.stale, l.ID)
			}
		}
	}
	if !really || out.Count == 0 {
		return out, nil
	}
	b.letters = slices.DeleteFunc(b.letters, gone)
	b.sweep() // 磁碟全滿時，先刪掉才寫得進去
	return out, b.save(0)
}
