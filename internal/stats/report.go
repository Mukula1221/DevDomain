package stats

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"devdomain/internal/accesslog"
)

// top 是每種排行最多列幾個。
const top = 10

// Window 是要看哪一段時間，分成幾格。
type Window struct {
	Starts []time.Time // 每一格的開始，舊的在前面
	fine   bool        // 用每分鐘的加總。不是就用每小時的
}

// Span 是畫面上可以選的範圍，一張圖大約 30 到 100 格。24 小時從整點開始，7 天和 30 天從午夜開始。
func Span(name string, now time.Time) (w Window, known bool) {
	switch name {
	case "1h":
		w.fine = true
		for i := range 60 {
			w.Starts = append(w.Starts, minuteOf(now).Add(time.Duration(i-59)*time.Minute))
		}
	case "24h":
		w.fine = true
		for i := range 96 {
			w.Starts = append(w.Starts, hourOf(now).Add(-23*time.Hour+time.Duration(i)*15*time.Minute))
		}
	case "7d":
		for i := range 56 {
			w.Starts = append(w.Starts, clockOf(now, i/8-6, i%8*3))
		}
	case "30d":
		for i := range 30 {
			w.Starts = append(w.Starts, clockOf(now, i-29, 0))
		}
	default:
		return w, false
	}
	w.Starts = slices.DeleteFunc(w.Starts, now.Before) // 還沒到的不用列
	return w, true
}

// clockOf 是幾天後的幾點。日光節約時間換的那天不是 24 小時，不能直接加。
func clockOf(now time.Time, days, hour int) time.Time {
	now = now.Local()
	return time.Date(now.Year(), now.Month(), now.Day()+days, hour, 0, 0, 0, time.Local)
}

// Since 是從多久之前到現在，不分格。超過一小時的從整點開始，超過一天的從午夜開始，路徑的排行才是同一段時間。
func Since(ago time.Duration, now time.Time) Window {
	start := now.Add(-ago)
	switch {
	case ago <= time.Hour:
		return Window{Starts: []time.Time{minuteOf(start)}, fine: true}
	case ago <= 24*time.Hour:
		return Window{Starts: []time.Time{hourOf(start)}, fine: true}
	}
	return Window{Starts: []time.Time{dayOf(start)}}
}

// Series 跟 Since 是同一段時間，但是分成一格一格的：一小時以內每分鐘，一天以內每 15 分鐘，更久的每小時。
func Series(ago time.Duration, now time.Time) Window {
	w := Since(ago, now)
	step := time.Hour
	switch {
	case ago <= time.Hour:
		step = time.Minute
	case ago <= 24*time.Hour:
		step = 15 * time.Minute
	}
	for next := w.Starts[0].Add(step); !next.After(now); next = next.Add(step) {
		w.Starts = append(w.Starts, next)
	}
	return w
}

// Row 是一格、一個網域或一個路徑的數字。
type Row struct {
	Host   string   `json:"host,omitempty"`
	Path   string   `json:"path,omitempty"`
	Target string   `json:"target,omitempty"`
	Count  int64    `json:"count"`
	Failed int64    `json:"failed"`
	Codes  [5]int64 `json:"codes"` // 2xx、3xx、4xx、5xx、中斷
	Out    int64    `json:"out"`
	In     int64    `json:"in"`
	P50    *float64 `json:"p50"` // 毫秒。沒有可以算的是 null
	P95    *float64 `json:"p95"`
	P99    *float64 `json:"p99"`
}

type Cell struct {
	At time.Time `json:"at"`
	Row
}

type Report struct {
	Cells   []Cell     `json:"cells"`
	Total   Row        `json:"total"`
	Hosts   []Row      `json:"hosts"`
	Targets []Row      `json:"targets"` // 每個網域的每個目標。DevDomain 自己回答的不算
	Most    []Row      `json:"most"`    // 最常打開的路徑
	Slow    []Row      `json:"slow"`
	Failed  []Row      `json:"failed"`
	Since   *time.Time `json:"since"` // 從什麼時候開始有統計
}

func row(at place, c *Count) Row {
	return Row{
		Host: at.host, Path: at.path, Target: at.target, Count: c.total(), Failed: c.failed(), Codes: c.Codes, Out: c.Out, In: c.In,
		P50: c.Times.quantile(0.5), P95: c.Times.quantile(0.95), P99: c.Times.quantile(0.99),
	}
}

type place struct{ host, path, target string }

// inside 是這段時間裡，每個網域裡面分開算的加總。
func (w Window) inside(x inside, now time.Time, hosts []string, at func(host, name string) place) map[place]*Count {
	cells := x.Days
	if w.fine {
		cells = x.Hours
		if !w.Starts[0].Before(oldestInsideMinute(now)) {
			cells = x.Minutes
		}
	}
	out := map[place]*Count{}
	for start, found := range cells {
		if w.cell(start) < 0 {
			continue
		}
		for host, all := range found {
			if accesslog.Among(hosts, host) {
				for name, c := range all {
					sum(out, at(host, name), c)
				}
			}
		}
	}
	return out
}

// Report 先讀新的連線再算。hosts 是只看哪幾個網域，可以寫 *.shop.localhost，空的是全部。
func (s *Stats) Report(w Window, hosts []string) (Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.read(); err != nil {
		return Report{}, err
	}
	cells := s.data.Hours
	if w.fine {
		cells = s.data.Minutes
	}
	sums, total, byHost := make([]Count, len(w.Starts)), &Count{}, map[place]*Count{}
	for at, found := range cells {
		i := w.cell(at)
		if i < 0 {
			continue
		}
		for host, c := range found {
			if accesslog.Among(hosts, host) {
				sums[i].merge(c)
				total.merge(c)
				sum(byHost, place{host: host}, c)
			}
		}
	}
	now := s.now()
	byPath := w.inside(s.data.Paths, now, hosts, func(host, path string) place { return place{host: host, path: path} })
	byTarget := w.inside(s.data.Targets, now, hosts, func(host, target string) place { return place{host: host, target: target} })

	r := Report{Total: row(place{}, total), Cells: make([]Cell, len(sums))}
	for i := range sums {
		r.Cells[i] = Cell{At: w.Starts[i], Row: row(place{}, &sums[i])}
	}
	count := func(c Row) float64 { return float64(c.Count) }
	r.Hosts, r.Targets = ranked(byHost, count), ranked(byTarget, count)
	r.Most = first(ranked(byPath, count))
	r.Slow = first(ranked(byPath, func(c Row) float64 { return orZero(c.P95) }))
	r.Failed = first(ranked(byPath, func(c Row) float64 { return float64(c.Failed) }))
	if len(s.data.Hours) > 0 {
		since := time.Unix(slices.Min(slices.Collect(maps.Keys(s.data.Hours))), 0)
		r.Since = &since
	}
	return r, nil
}

// Table 是每一格的每個網域，照時間排，沒有連線的不列。匯出用。
func (s *Stats) Table(w Window, hosts []string) ([]Cell, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.read(); err != nil {
		return nil, err
	}
	cells := s.data.Hours
	if w.fine {
		cells = s.data.Minutes
	}
	sums := make([]map[place]*Count, len(w.Starts))
	for at, found := range cells {
		i := w.cell(at)
		if i < 0 {
			continue
		}
		if sums[i] == nil {
			sums[i] = map[place]*Count{}
		}
		for host, c := range found {
			if accesslog.Among(hosts, host) {
				sum(sums[i], place{host: host}, c)
			}
		}
	}
	out := []Cell{}
	for i, byHost := range sums {
		for _, r := range ranked(byHost, func(c Row) float64 { return float64(c.Count) }) {
			out = append(out, Cell{w.Starts[i], r})
		}
	}
	return out, nil
}

// cell 是這個時間在第幾格，不在範圍裡是 -1。
func (w Window) cell(at int64) int {
	i, exact := slices.BinarySearchFunc(w.Starts, at, func(start time.Time, at int64) int { return cmp.Compare(start.Unix(), at) })
	if exact {
		return i
	}
	return i - 1
}

func sum(all map[place]*Count, at place, c *Count) {
	if all[at] == nil {
		all[at] = &Count{}
	}
	all[at].merge(c)
}

// ranked 照 by 從大到小排，0 的不列。一樣大的先看次數再看名稱，每次問的順序才會一樣。
func ranked(all map[place]*Count, by func(Row) float64) []Row {
	out := []Row{}
	for at, c := range all {
		if r := row(at, c); by(r) > 0 {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Row) int {
		return cmp.Or(cmp.Compare(by(b), by(a)), cmp.Compare(b.Count, a.Count), cmp.Compare(a.Host+a.Path+a.Target, b.Host+b.Path+b.Target))
	})
	return out
}

func first(rows []Row) []Row { return rows[:min(len(rows), top)] }
