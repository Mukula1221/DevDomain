package filter

import (
	"fmt"
	"iter"
	"slices"
	"sync"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/filter/journal"
	"devdomain/internal/storage"
)

// Page 是清單上的一頁。
type Page struct {
	Entries []Summary // 進行中的在最前面，接著是寫完的，新的在前面
	Older   int       // 這一頁之後還有幾筆，是連線記錄裡沒有的
	More    bool      // 太多了沒有算完，Older 只是目前算到的
}

// countFor 是列完一頁之後，最多再花多久算後面還有幾筆。
const countFor = time.Second

// late 是寫完的時間最多比結束晚多久，例如在等複製請求的結果。超過的就不用再往前找。
const late = 10 * time.Minute

// query 是上一次找到哪裡。畫面每秒問一次，接著加新的就好，不用每次都從頭找。
type query struct {
	key  string
	used time.Time

	mu         sync.Mutex
	generation int64
	sealed     int64
	page       Page // 只有寫完的
}

// queries 是最近幾種條件，好幾個畫面同時開著也不用重找。
type queries struct {
	mu   sync.Mutex
	list []*query // 最近用的在前面
}

const mostQueries = 4

// idle 是畫面多久沒有來問，就不用再留著上一次找到的。
const idle = time.Minute

func (q *queries) tidy(now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.list = slices.DeleteFunc(q.list, func(x *query) bool { return now.Sub(x.used) > idle })
}

// Page 列出符合的，寫完的最多 limit 筆。logged 是連線記錄最早從什麼時候開始有，更早的只有這裡看得到。零是連線記錄一筆都沒有。
func (f *Filter) Page(q accesslog.Filter, logged time.Time, limit int) Page {
	s := &f.records
	x := f.queries.take(fmt.Sprintf("%+v %d %d", q, logged.UnixMicro(), limit))
	x.mu.Lock()
	defer x.mu.Unlock()

	generation := s.journal.Generation()
	s.mu.Lock()
	sealed, fresh := s.sealed, slices.Clone(s.fresh)
	s.mu.Unlock()
	missed := len(fresh) == 0 && x.sealed != sealed || len(fresh) > 0 && fresh[0].n > x.sealed+1
	add := func(one Summary, front bool) bool {
		switch {
		case front:
			x.page.Entries = slices.Insert(x.page.Entries, 0, one)
			if n := len(x.page.Entries); n > limit {
				x.page.Older += only(x.page.Entries[n-1], logged)
				x.page.Entries = x.page.Entries[:n-1]
			}
		case len(x.page.Entries) < limit:
			x.page.Entries = append(x.page.Entries, one)
		default:
			x.page.Older += only(one, logged)
			return false
		}
		return true
	}
	if x.sealed < 0 || x.generation != generation || missed {
		x.page, x.generation = Page{Entries: []Summary{}}, generation
		var full time.Time
		n := 0
		type found struct {
			Summary
			at    time.Time
			match bool
		}
		for one := range journal.NewestAs(s.journal, q.Until, func(e *journal.Entry) found {
			one := summaryOf(e)
			return found{one, e.At, q.Match(one.Request)}
		}) {
			if !q.Since.IsZero() && one.at.Before(q.Since.Add(-late)) {
				break
			}
			if one.match && !add(one.Summary, false) && full.IsZero() {
				full = time.Now()
			}
			if n++; n%256 == 0 && !full.IsZero() && time.Since(full) > countFor {
				x.page.More = true
				break
			}
		}
	} else {
		for _, one := range fresh {
			if one.n > x.sealed && q.Match(one.Request) && !slices.ContainsFunc(x.page.Entries, func(old Summary) bool { return old.UUID == one.UUID }) {
				add(one.Summary, true)
			}
		}
	}
	x.sealed = sealed

	out := Page{Entries: []Summary{}, Older: x.page.Older, More: x.page.More}
	for _, one := range s.running() {
		if q.Status == accesslog.Problems && one.Status == 0 && one.Ended.IsZero() { // 還沒有回應，不算錯誤
			continue
		}
		// 剛好在找的時候寫完的，兩邊都有
		if q.Match(one.Request) && !slices.ContainsFunc(x.page.Entries[:min(len(x.page.Entries), mostFresh)], func(old Summary) bool { return old.UUID == one.UUID }) {
			out.Entries = append(out.Entries, one)
		}
	}
	out.Entries = append(out.Entries, x.page.Entries...)
	return out
}

// only 是連線記錄裡沒有的算 1：重送的，和連線記錄已經刪掉的那一段。Caddy 送完才寫記錄，會晚一點。
func only(x Summary, logged time.Time) int {
	if x.Replay || logged.IsZero() || x.Ended.Before(logged.Add(-time.Second)) {
		return 1
	}
	return 0
}

func (q *queries) take(key string) *query {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.list, func(x *query) bool { return x.key == key })
	x := &query{key: key, sealed: -1}
	if i >= 0 {
		x = q.list[i]
		q.list = slices.Delete(q.list, i, i+1)
	}
	x.used = time.Now()
	q.list = slices.Insert(q.list, 0, x)
	q.list = q.list[:min(len(q.list), mostQueries)]
	return x
}

// Newest 是記下的全部請求，進行中的在最前面，接著是寫完的，新的在前面。
func (f *Filter) Newest() iter.Seq[Summary] {
	return func(yield func(Summary) bool) {
		var waiting []Summary // 已經結束，還在等複製請求這種結果的，照時間排進去
		for _, x := range f.records.running() {
			if !x.Ended.IsZero() {
				waiting = append(waiting, x)
			} else if !yield(x) {
				return
			}
		}
		slices.SortFunc(waiting, func(a, b Summary) int { return b.Ended.Compare(a.Ended) })
		before := func(at time.Time) bool {
			for len(waiting) > 0 && waiting[0].Ended.After(at) {
				if !yield(waiting[0]) {
					return false
				}
				waiting = waiting[1:]
			}
			return true
		}
		for x := range journal.NewestAs(f.records.journal, time.Time{}, summaryOf) {
			if !before(x.Ended) || !yield(x) {
				return
			}
		}
		before(time.Time{})
	}
}

// Oldest 是 since 之後結束的，舊的在前面，最後是進行中的。since 是零就是全部。
func (f *Filter) Oldest(since time.Time) iter.Seq[Summary] {
	return func(yield func(Summary) bool) {
		for x := range journal.OldestAs(f.records.journal, since, summaryOf) {
			if !yield(x) {
				return
			}
		}
		for _, x := range slices.Backward(f.records.running()) {
			if !yield(x) {
				return
			}
		}
	}
}

// Near 找大概在 at 結束的那一筆。連線記錄一筆一筆來問時，只看那段時間的檔案。
func (f *Filter) Near(id string, at time.Time) (Summary, bool) {
	if s, _, ok := f.records.find(id, at); ok {
		return s.Summary, true
	}
	return Summary{}, false
}

// Starting 找編號是這樣開頭的那一筆，回傳完整的編號。
func (f *Filter) Starting(prefix string) (id string, ok bool) { return f.records.starting(prefix) }

// Used 是記下的用了多少空間。
func (f *Filter) Used() (bytes int64, oldest time.Time) {
	_, bytes = f.records.journal.Usage()
	for x := range f.Oldest(time.Time{}) {
		return bytes, x.Started
	}
	return bytes, oldest
}

// Cut 清掉 before 之前的，really 是 false 時只算會清掉多少。
func (f *Filter) Cut(before time.Time, really bool) (storage.Cut, error) {
	if before.IsZero() {
		count, bytes := f.records.journal.Usage()
		out := storage.Cut{Count: int64(count), Bytes: bytes}
		if !really {
			return out, nil
		}
		return out, f.Clear(nil)
	}
	var out storage.Cut
	old := accesslog.Filter{Until: before}
	for size := range journal.NewestAs(f.records.journal, before, func(e *journal.Entry) int64 {
		if !old.Match(summaryOf(e).Request) { // 同一個檔案裡也有之後的
			return 0
		}
		return e.Size()
	}) {
		if size > 0 {
			out.Count, out.Bytes = out.Count+1, out.Bytes+size
		}
	}
	if !really || out.Count == 0 {
		return out, nil
	}
	return out, f.Drop(old.Match)
}

// Usage 是記下的有幾筆，全部用了多少空間。有寫 of 時，只算這幾個地方的筆數。
func (f *Filter) Usage(of []string) (count int, bytes int64) {
	count, bytes = f.records.journal.Usage()
	if of == nil {
		return count, bytes
	}
	count = 0
	for x := range journal.NewestAs(f.records.journal, time.Time{}, summaryOf) {
		if slices.Contains(of, x.Of) {
			count++
		}
	}
	return count, bytes
}
