package bench

import (
	"encoding/json"
	"os"
	"slices"
	"time"

	"devdomain/internal/storage"
)

// Used 是測試結果用了多少空間。
func (b Book) Used() (bytes int64, oldest time.Time, err error) {
	list, err := b.List()
	if err != nil || len(list) == 0 {
		return 0, oldest, err
	}
	info, err := os.Stat(b.Path)
	if err != nil {
		return 0, oldest, err
	}
	first := slices.MinFunc(list, func(a, b Result) int { return a.At.Compare(b.At) })
	return info.Size(), first.At, nil
}

// Cut 清掉 before 之前的，really 是 false 時只算會清掉多少。
func (b Book) Cut(before time.Time, really bool) (out storage.Cut, err error) {
	gone := func(r Result) bool { return storage.Before(r.At, before) }
	list, err := b.List()
	if err != nil {
		return out, err
	}
	for _, r := range list {
		if gone(r) {
			text, _ := json.Marshal(r)
			out.Count, out.Bytes = out.Count+1, out.Bytes+int64(len(text))
		}
	}
	if !really || out.Count == 0 {
		return out, nil
	}
	return out, b.edit(func(list []Result) []Result { return slices.DeleteFunc(list, gone) })
}
