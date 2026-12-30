package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// Note 記一件事。寫不進去不影響已經做好的事，所以只說一聲。
func (e *Engine) Note(ctx context.Context, ev events.Event) {
	ev.By = cmp.Or(ev.By, events.By(ctx))
	if err := e.Events.Add(ev); err != nil {
		fmt.Fprintln(os.Stderr, "devdomain: "+lang.T("無法寫入事件：{why}", err).In(lang.Console()))
	}
}

// Opened 記下 DevDomain 自己啟動了。
func (e *Engine) Opened(version string) {
	e.Note(context.Background(), events.Event{Kind: events.App, Say: lang.T("DevDomain {version}啟動", version)})
}

func (e *Engine) Closed() {
	e.Note(context.Background(), events.Event{Kind: events.App, Say: lang.T("DevDomain 停止")})
}

// entry 是網域或轉送裡，看得出改了什麼的那幾項。
type entry struct {
	id     string
	rev    int
	paused bool
}

// among 比較同一種東西的前後，看是新增、刪除、開關還是修改，跟哪一筆有關。都一樣是空白。
func among(old, next []entry) (kind, id string) {
	find := func(list []entry, id string) int {
		return slices.IndexFunc(list, func(x entry) bool { return x.id == id })
	}
	only := func(list, other []entry) []entry {
		return slices.DeleteFunc(slices.Clone(list), func(x entry) bool { return find(other, x.id) >= 0 })
	}
	one := func(list []entry) string {
		if len(list) == 1 {
			return list[0].id
		}
		return ""
	}
	if added := only(next, old); len(added) > 0 {
		return events.Added, one(added)
	}
	if removed := only(old, next); len(removed) > 0 {
		return events.Removed, one(removed)
	}
	for _, x := range next {
		switch before := old[find(old, x.id)]; {
		case before.paused != x.paused:
			return pausing(x.paused), x.id
		case before.rev != x.rev:
			return events.Changed, x.id
		}
	}
	return "", ""
}

func entries(c config.Config) (sites, forwards []entry) {
	for _, s := range c.Sites {
		sites = append(sites, entry{s.ID, s.Rev, s.Paused})
	}
	for _, f := range c.Forwards {
		forwards = append(forwards, entry{f.ID, f.Rev, f.Paused})
	}
	return sites, forwards
}

// difference 看改設定是做了哪一種事，跟哪一個網域或哪一筆轉送有關。只調整順序的是空白，不用記。
func difference(old, next config.Config) (kind, id string) {
	if old.Paused != next.Paused {
		return pausing(next.Paused), ""
	}
	sites, forwards := entries(old)
	newSites, newForwards := entries(next)
	if kind, id := among(sites, newSites); kind != "" {
		return kind, id
	}
	if kind, id := among(forwards, newForwards); kind != "" {
		return kind, id
	}
	if old.Settings.MailOn != next.Settings.MailOn {
		return pausing(!next.Settings.MailOn), ""
	}
	if !reflect.DeepEqual(old.Settings, next.Settings) {
		return events.Settings, ""
	}
	return "", ""
}

func pausing(paused bool) string {
	if paused {
		return events.Paused
	}
	return events.Resumed
}

// EventCursor 是兩邊的事件各讀到哪裡。
type EventCursor struct{ Here, Computer int64 }

func (c EventCursor) String() string { return fmt.Sprintf("%d.%d", c.Here, c.Computer) }

func ParseEventCursor(text string) (c EventCursor, ok bool) {
	here, computer, _ := strings.Cut(text, ".")
	var a, b error
	c.Here, a = strconv.ParseInt(here, 10, 64)
	c.Computer, b = strconv.ParseInt(computer, 10, 64)
	return c, a == nil && b == nil && c.Here >= 0 && c.Computer >= 0
}

const (
	eventPart = 1000
	atOnce    = time.Second // 平常每秒問一次，沒開的時候不能讓畫面跟著等
)

// onComputer 讀使用者電腦上的事件。連不到時當作沒有，之後會接著讀。
// oldest 是從最舊的開始，要全部讀完時用。wait 是最多等多久。
func (e *Engine) onComputer(ctx context.Context, after int64, limit int, oldest bool, wait time.Duration, c lang.Code) (got control.Events, err error) {
	got.Next = after
	host := e.Host(e.settings())
	if host == nil {
		return got, nil
	}
	q := url.Values{"after": {strconv.FormatInt(after, 10)}, "limit": {strconv.Itoa(limit)}}
	if oldest {
		q.Set("oldest", "1")
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var answer control.Events
	err = host.In(c).Call(ctx, http.MethodGet, "events?"+q.Encode(), nil, &answer)
	if errors.Is(err, control.ErrDown) || errors.Is(err, context.DeadlineExceeded) {
		return got, nil
	}
	return answer, err
}

func (e *Engine) here(after int64, limit int, oldest bool, c lang.Code) (got control.Events, err error) {
	got.Next = after
	list, err := e.Events.Read(after, limit, oldest)
	for _, ev := range list {
		got.Entries, got.Next = append(got.Entries, ev.Said(c)), ev.N
	}
	return got, err
}

func byTime(a, b events.Entry) int { return a.At.Compare(b.At) }

// EventsAfter 是 container 和使用者電腦的事件，照時間排，舊的在前面。最多 limit 筆，太多時留新的。
func (e *Engine) EventsAfter(ctx context.Context, at EventCursor, limit int, c lang.Code) ([]events.Entry, EventCursor, error) {
	here, err := e.here(at.Here, limit, false, c)
	if err != nil {
		return nil, at, err
	}
	computer, err := e.onComputer(ctx, at.Computer, limit, false, atOnce, c)
	if err != nil {
		return nil, at, err
	}
	all := slices.Concat([]events.Entry{}, here.Entries, computer.Entries)
	slices.SortStableFunc(all, byTime)
	return all[max(0, len(all)-limit):], EventCursor{here.Next, computer.Next}, nil
}

// EventsPage 讀游標之後符合的事件，舊的在前面。cursor 空白是從最舊的開始。
func (e *Engine) EventsPage(ctx context.Context, cursor string, f events.Filter, limit int, c lang.Code) (accesslog.Page[events.Entry], error) {
	at, _ := ParseEventCursor(cursor) // 看不懂就從頭開始
	out := accesslog.Page[events.Entry]{Entries: []events.Entry{}}
	next, err := e.eachEvent(ctx, at, atOnce, c, func(x events.Entry) error {
		if f.Match(x, c) {
			out.Keep(x, limit)
		}
		return nil
	})
	out.Last(limit)
	out.Next = next.String()
	return out, err
}

// EachEvent 從最舊的開始，把全部的事件照時間一件一件交給 each。
func (e *Engine) EachEvent(ctx context.Context, c lang.Code, each func(events.Entry) error) error {
	_, err := e.eachEvent(ctx, EventCursor{}, 10*time.Second, c, each)
	return err
}

// eachEvent 的 wait 是連不到使用者的電腦時，每次等多久。
func (e *Engine) eachEvent(ctx context.Context, at EventCursor, wait time.Duration, c lang.Code, each func(events.Entry) error) (EventCursor, error) {
	here := &side{next: at.Here, read: func(after int64) (control.Events, error) { return e.here(after, eventPart, true, c) }}
	computer := &side{next: at.Computer, read: func(after int64) (control.Events, error) { return e.onComputer(ctx, after, eventPart, true, wait, c) }}
	sides := []*side{here, computer}
	for {
		for _, s := range sides {
			if err := s.fill(); err != nil {
				return at, err
			}
		}
		sides = slices.DeleteFunc(sides, func(s *side) bool { return len(s.waiting) == 0 })
		if len(sides) == 0 {
			return EventCursor{here.next, computer.next}, nil
		}
		first := slices.MinFunc(sides, func(a, b *side) int { return byTime(a.waiting[0], b.waiting[0]) })
		if err := each(first.waiting[0]); err != nil {
			return at, err
		}
		first.waiting = first.waiting[1:]
	}
}

// side 是其中一邊，一次讀一段，不用全部放進記憶體。
type side struct {
	read    func(after int64) (control.Events, error)
	next    int64
	waiting []events.Entry
}

func (s *side) fill() error {
	if len(s.waiting) > 0 {
		return nil
	}
	got, err := s.read(s.next)
	slices.SortStableFunc(got.Entries, byTime) // 過了才知道的事，記的時間比前一筆早
	s.waiting, s.next = got.Entries, got.Next
	return err
}

// ClearEvents 兩邊的都清掉。
func (e *Engine) ClearEvents(ctx context.Context) error {
	if err := e.Events.Clear(events.By(ctx)); err != nil {
		return err
	}
	if host := e.Host(e.settings()); host != nil {
		return host.Call(ctx, http.MethodDelete, "events", nil, nil)
	}
	return nil
}
