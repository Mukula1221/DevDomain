// Package storage 是「儲存空間」用的：每一種留下來的資料用了多少、清掉了多少，和磁碟還剩多少。
package storage

import (
	"cmp"
	"slices"
	"time"
)

// 有哪幾種資料。
const (
	Captures = "captures" // 記錄的完整內容
	Logs     = "logs"     // 連線記錄
	Messages = "messages" // Caddy 自己的訊息
	Servers  = "servers"  // 從 DevDomain 啟動的伺服器印出來的
	Mail     = "mail"
	Events   = "events"
	History  = "history"
	Bench    = "bench"
	Stats    = "stats"
)

// Item 是一種資料用了多少。
type Item struct {
	Kind   string    `json:"kind"`
	Bytes  int64     `json:"bytes"`
	Oldest time.Time `json:"oldest,omitzero"` // 最舊的是什麼時候，沒有資料是零
}

// Unknown 是筆數要全部讀過才知道，沒有數。
const Unknown = -1

// Cut 是清掉的，或問的時候會清掉的。
type Cut struct {
	Count int64 `json:"count"` // 有可能是 Unknown
	Bytes int64 `json:"bytes"`
}

// Add 把兩個地方的加起來。
func (c Cut) Add(x Cut) Cut {
	if c.Count == Unknown || x.Count == Unknown {
		return Cut{Unknown, c.Bytes + x.Bytes}
	}
	return Cut{c.Count + x.Count, c.Bytes + x.Bytes}
}

// Merge 把同一種的加起來，用最多的在前面。
func Merge(lists ...[]Item) []Item {
	out := []Item{}
	for _, x := range slices.Concat(lists...) {
		i := slices.IndexFunc(out, func(y Item) bool { return y.Kind == x.Kind })
		if i < 0 {
			out = append(out, x)
			continue
		}
		out[i].Bytes += x.Bytes
		if old := out[i].Oldest; old.IsZero() || (!x.Oldest.IsZero() && x.Oldest.Before(old)) {
			out[i].Oldest = x.Oldest
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int { return cmp.Compare(b.Bytes, a.Bytes) })
	return out
}

// ParseBefore 是網址上寫的時間，空白是全部。
func ParseBefore(text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, text)
}

// Before 是這個時間在不在要清掉的範圍，before 是零代表全部。
func Before(at, before time.Time) bool { return before.IsZero() || at.Before(before) }

// Disk 是一個磁碟還剩多少。
type Disk struct {
	Name  string `json:"name"` // Windows 是 C: 這種，其他的是空白
	Free  int64  `json:"free"`
	Total int64  `json:"total"`
}
