// Package stats 把連線記錄加總成一格一格的數字，給「統計」、指令和 Prometheus 用。
package stats

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"devdomain/internal/accesslog"
)

// 狀態碼的分類，Codes 照這個順序。
const (
	ok = iota
	moved
	refused
	broken
	gone // 還沒回應，瀏覽器就先走了
)

// limits 是每個花費區間最多幾毫秒，最後還有一個沒有上限的。改了要換 schema，存著的才不會讀錯。
var limits = [...]float64{1, 2, 3, 5, 7, 10, 15, 20, 30, 50, 70, 100, 150, 200, 300, 500, 700, 1000, 1500, 2000, 3000, 5000, 7000, 10_000, 15_000, 30_000, 60_000}

// Times 是每個花費區間有幾筆。只留幾筆，不留每一筆花多久，好幾段時間才加得起來。
type Times [len(limits) + 1]int64

// Add 記一筆花了幾毫秒的。
func (t *Times) Add(ms float64) {
	for i, limit := range limits {
		if ms <= limit {
			t[i]++
			return
		}
	}
	t[len(limits)]++
}

func (t Times) total() (n int64) {
	for _, x := range t {
		n += x
	}
	return n
}

// Merge 加上另一份。
func (t *Times) Merge(x Times) {
	for i, n := range x {
		t[i] += n
	}
}

// Bucket 是花費在 Over 到 To 毫秒之間的有幾筆。To 是 0 代表沒有上限。
type Bucket struct {
	Over  float64 `json:"over"`
	To    float64 `json:"to"`
	Count int64   `json:"count"`
}

// Buckets 是有資料的區間，中間沒有資料的也列，畫成圖才看得出間隔。
func (t Times) Buckets() []Bucket {
	out, enough := []Bucket{}, 0
	for i, n := range t {
		b := Bucket{Count: n}
		if i > 0 {
			b.Over = limits[i-1]
		}
		if i < len(limits) {
			b.To = limits[i]
		}
		if n > 0 || len(out) > 0 {
			out = append(out, b)
		}
		if n > 0 {
			enough = len(out)
		}
	}
	return out[:enough]
}

// Quantile 是排在 q 那個位置的花多久，例如 0.95 是比 95% 的都慢。沒有資料是 nil。
func (t Times) Quantile(q float64) *float64 {
	all := t.total()
	if all == 0 {
		return nil
	}
	rank, before := q*float64(all), 0.0
	for i, limit := range limits {
		if n := float64(t[i]); n > 0 && before+n >= rank {
			low := 0.0
			if i > 0 {
				low = limits[i-1]
			}
			ms := low + (limit-low)*(rank-before)/n // 當成平均分散在區間裡
			return &ms
		}
		before += float64(t[i])
	}
	most := limits[len(limits)-1]
	return &most
}

// 大多數的區間是 0，只存有的：第幾個、幾筆。
func (t Times) MarshalJSON() ([]byte, error) {
	pairs := []int64{}
	for i, n := range t {
		if n != 0 {
			pairs = append(pairs, int64(i), n)
		}
	}
	return json.Marshal(pairs)
}

func (t *Times) UnmarshalJSON(b []byte) error {
	var pairs []int64
	if err := json.Unmarshal(b, &pairs); err != nil {
		return err
	}
	*t = Times{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if at := pairs[i]; at >= 0 && at < int64(len(t)) {
			t[at] = pairs[i+1]
		}
	}
	return nil
}

// Count 是一段時間的加總。
type Count struct {
	Codes [5]int64 `json:"codes"`
	Times Times    `json:"times"`
	Out   int64    `json:"out"` // 送出幾個 byte
	In    int64    `json:"in"`
}

func (c *Count) add(r accesslog.Request) {
	kind := ok
	switch {
	case r.Gone():
		kind = gone
	case r.Status >= 500:
		kind = broken
	case r.Status >= 400:
		kind = refused
	case r.Status >= 300:
		kind = moved
	}
	c.Codes[kind]++
	c.Out += r.Size
	c.In += r.Received
	if timed(r) {
		c.Times.Add(r.Millis)
	}
}

// timed 是花費看得出有多慢。
func timed(r accesslog.Request) bool { return !r.Cut() && !r.Gone() && !r.Stays() }

func (c *Count) merge(x *Count) {
	for i, n := range x.Codes {
		c.Codes[i] += n
	}
	c.Times.Merge(x.Times)
	c.Out += x.Out
	c.In += x.In
}

func (c *Count) total() (n int64) {
	for _, x := range c.Codes {
		n += x
	}
	return n
}

func (c *Count) failed() int64 { return c.Codes[refused] + c.Codes[broken] + c.Codes[gone] }

// 編號不一樣的算同一個路徑：數字、UUID、夠長的十六進位。沒有數字的十六進位可能是真的字。
var (
	number = regexp.MustCompile(`^(?:\d+|[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}|[0-9a-fA-F]{16,})$`)
	digit  = regexp.MustCompile(`\d`)
)

// maxRoute 是一個路徑最多記幾個 byte。
const maxRoute = 200

// route 是統計裡的路徑，例如 POST /api/orders/{id}。GET 不用寫，大多是這種。
func route(method, uri string) string {
	path, _, _ := strings.Cut(uri, "?")
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if number.MatchString(part) && digit.MatchString(part) {
			parts[i] = "{id}"
		}
	}
	path = strings.Join(parts, "/")
	if path == "" {
		path = "/"
	}
	if method != "GET" {
		path = method + " " + path
	}
	if len(path) <= maxRoute {
		return path
	}
	end := maxRoute
	for end > 0 && !utf8.RuneStart(path[end]) {
		end--
	}
	return path[:end] + "…"
}
