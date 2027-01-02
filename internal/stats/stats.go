package stats

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

const (
	schema    = 1
	readEvery = time.Minute // 有人看的時候會馬上讀，這是沒有人看的時候
	saveEvery = 5 * time.Minute

	// 每分鐘的留一天。多一個小時，24 小時的那張圖從整點開始才夠
	keepMinutes = 25 * time.Hour
	// 萬用網域可能有很多個名稱，超過的合在一起
	maxHosts = 200
	other    = "other"
)

// Options 跟著設定變，每次要用的時候才問。
type Options struct {
	Here  accesslog.Here
	Days  int // 每小時的留幾天
	Paths int // 每個網域在每段時間最多記幾個路徑
}

// 一格的開始（秒）→ 網域 → 加總。路徑和目標的多一層。
type (
	hostCells   map[int64]map[string]*Count
	insideCells map[int64]map[string]map[string]*Count
)

// inside 是每個網域裡面再分開算的，例如路徑。
type inside struct {
	Minutes insideCells `json:"minutes"` // 留一小時
	Hours   insideCells `json:"hours"`   // 留一天
	Days    insideCells `json:"days"`
}

func newInside() inside { return inside{insideCells{}, insideCells{}, insideCells{}} }

// data 是存在檔案裡的。
type data struct {
	Schema  int            `json:"schema"`
	Mark    accesslog.Mark `json:"mark"` // 記錄檔讀到哪裡。跟數字存在一起，才不會少算或重複算
	Minutes hostCells      `json:"minutes"`
	Hours   hostCells      `json:"hours"`
	Paths   inside         `json:"paths"`
	Targets inside         `json:"targets"`
}

func empty(mark accesslog.Mark) *data {
	return &data{Schema: schema, Mark: mark, Minutes: hostCells{}, Hours: hostCells{}, Paths: newInside(), Targets: newInside()}
}

// Stats 是全部網域的統計。第一次用到時才讀檔。
type Stats struct {
	file, log string
	options   func() Options
	now       func() time.Time

	mu    sync.Mutex
	data  *data
	dirty bool
	since time.Time // 這次啟動的時間，Prometheus 的數字從這裡開始
	live  map[string]*running
}

// Open 的 file 是存統計的檔案，log 是連線記錄。
func Open(file, log string, options func() Options) *Stats {
	return &Stats{file: file, log: log, options: options, now: time.Now, since: time.Now(), live: map[string]*running{}}
}

// Read 把新的連線加進來。
func (s *Stats) Read() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *Stats) read() error {
	var failed error
	if s.data == nil {
		s.data, failed = load(s.file)
	}
	o, now := s.options(), s.now()
	next, err := accesslog.Follow(s.log, o.Here, s.data.Mark, func(r accesslog.Request) {
		s.add(r, o, now)
		s.count(r)
	})
	if next != s.data.Mark {
		s.data.Mark, s.dirty = next, true
	}
	s.forget(o, now)
	return errors.Join(failed, err)
}

// load 讀不到或壞掉時都回傳空的，從還留著的記錄檔重新算。
func load(file string) (*data, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return empty(accesslog.Mark{}), nil
	}
	d := empty(accesslog.Mark{})
	if err == nil {
		var z *gzip.Reader
		if z, err = gzip.NewReader(bytes.NewReader(b)); err == nil {
			err = json.NewDecoder(z).Decode(d)
		}
	}
	if err != nil {
		return empty(accesslog.Mark{}), lang.T("統計檔案已損毀，將由保留的記錄重新計算：{why}", err)
	}
	if d.Schema != schema {
		return empty(accesslog.Mark{}), nil
	}
	return d, nil
}

// Save 存檔。沒有變就不用存。
func (s *Stats) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return nil
	}
	var b bytes.Buffer
	z, err := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	if err != nil {
		return err
	}
	if err := errors.Join(json.NewEncoder(z).Encode(s.data), z.Close()); err != nil {
		return err
	}
	if err := filesys.WriteFile(s.file, b.Bytes(), 0o600); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

// Clear 全部忘掉。記錄檔讀過的位置要留著，不然下次又會算進來。
func (s *Stats) Clear() error {
	s.mu.Lock()
	err := s.read()
	s.data, s.dirty = empty(s.data.Mark), true
	s.mu.Unlock()
	return errors.Join(err, s.Save())
}

// Run 一直讀到 ctx 結束，最後存檔。report 是出錯時要告訴誰。
func (s *Stats) Run(ctx context.Context, report func(error)) {
	try := func(work func() error) {
		if err := work(); err != nil {
			report(err)
		}
	}
	saved := time.Now()
	for ctx.Err() == nil {
		try(s.Read)
		if time.Since(saved) >= saveEvery {
			try(s.Save)
			saved = time.Now()
		}
		select {
		case <-ctx.Done():
		case <-time.After(readEvery):
		}
	}
	try(s.Read)
	try(s.Save)
}

func minuteOf(t time.Time) time.Time { return t.Truncate(time.Minute) }

// 用這台電腦的時區，有些地方的時區差半小時，不能直接除。
func hourOf(t time.Time) time.Time {
	t = t.Local()
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, time.Local)
}

func dayOf(t time.Time) time.Time {
	t = t.Local()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

func (s *Stats) add(r accesslog.Request, o Options, now time.Time) {
	d := s.data
	d.Minutes.add(r, minuteOf(r.Time), oldestMinute(now))
	d.Hours.add(r, hourOf(r.Time), o.oldestHour(now))
	d.Paths.add(r, route(r.Method, r.URI), o, now)
	if r.Target != "" { // DevDomain 自己回答的沒有目標
		d.Targets.add(r, r.Target, o, now)
	}
}

// add 加進 start 那一格。比 oldest 舊的不用算，第一次會讀到很久以前的記錄。
func (cells hostCells) add(r accesslog.Request, start, oldest time.Time) {
	if start.Before(oldest) {
		return
	}
	hosts := cells[start.Unix()]
	if hosts == nil {
		hosts = map[string]*Count{}
		cells[start.Unix()] = hosts
	}
	host := named(hosts, r.Host)
	if hosts[host] == nil {
		hosts[host] = &Count{}
	}
	hosts[host].add(r)
}

func (x inside) add(r accesslog.Request, name string, o Options, now time.Time) {
	x.Minutes.add(r, name, minuteOf(r.Time), oldestInsideMinute(now), o.Paths)
	x.Hours.add(r, name, hourOf(r.Time), oldestMinute(now), o.Paths)
	x.Days.add(r, name, dayOf(r.Time), o.oldestHour(now), o.Paths)
}

func (cells insideCells) add(r accesslog.Request, name string, start, oldest time.Time, most int) {
	if start.Before(oldest) {
		return
	}
	hosts := cells[start.Unix()]
	if hosts == nil {
		hosts = map[string]map[string]*Count{}
		cells[start.Unix()] = hosts
	}
	host := named(hosts, r.Host)
	names := hosts[host]
	if names == nil {
		names = map[string]*Count{}
		hosts[host] = names
	}
	if names[name] == nil {
		if len(names) >= 2*most { // 長到兩倍才整理一次，不用每多一個就整理
			trim(names, most)
		}
		names[name] = &Count{}
	}
	names[name].add(r)
}

func (x inside) forget(o Options, now time.Time) {
	prune(x.Minutes, oldestInsideMinute(now))
	prune(x.Hours, oldestMinute(now))
	prune(x.Days, o.oldestHour(now))
}

// named 是要記在哪個網域底下。已經太多個時，新的合在一起。
func named[T any](hosts map[string]T, host string) string {
	if _, known := hosts[host]; known || len(hosts) < maxHosts {
		return host
	}
	return other
}

// trim 只留 keep 個：最常打開的、最常出錯的、最慢的輪流選。
func trim(paths map[string]*Count, keep int) {
	orders := make([][]string, 0, 3)
	for _, by := range []func(*Count) float64{
		func(c *Count) float64 { return float64(c.total()) },
		func(c *Count) float64 { return float64(c.failed()) },
		func(c *Count) float64 { return orZero(c.Times.Quantile(0.95)) },
	} {
		names := slices.Collect(maps.Keys(paths))
		slices.SortFunc(names, func(a, b string) int {
			return cmp.Or(cmp.Compare(by(paths[b]), by(paths[a])), cmp.Compare(a, b))
		})
		orders = append(orders, names)
	}
	kept := map[string]bool{}
	for i := range orders[0] {
		for _, names := range orders {
			if len(kept) < keep {
				kept[names[i]] = true
			}
		}
	}
	maps.DeleteFunc(paths, func(name string, _ *Count) bool { return !kept[name] })
}

func orZero(ms *float64) float64 {
	if ms == nil {
		return 0
	}
	return *ms
}

func oldestMinute(now time.Time) time.Time       { return now.Add(-keepMinutes) }
func oldestInsideMinute(now time.Time) time.Time { return now.Add(-61 * time.Minute) }
func (o Options) oldestHour(now time.Time) time.Time {
	return dayOf(now).AddDate(0, 0, 1-o.Days)
}

// forget 丟掉太舊的。
func (s *Stats) forget(o Options, now time.Time) {
	d := s.data
	prune(d.Minutes, oldestMinute(now))
	prune(d.Hours, o.oldestHour(now))
	d.Paths.forget(o, now)
	d.Targets.forget(o, now)
}

func prune[T any](cells map[int64]T, oldest time.Time) {
	maps.DeleteFunc(cells, func(at int64, _ T) bool { return at < oldest.Unix() })
}
