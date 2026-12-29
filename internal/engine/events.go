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

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// Note 記一件事。寫不進去不影響已經做好的事，所以只說一聲。
func (e *Engine) Note(ctx context.Context, ev events.Event) {
	ev.By = cmp.Or(ev.By, events.By(ctx))
	if err := e.Events.Add(ev); err != nil {
		fmt.Fprintln(os.Stderr, "devdomain: "+lang.T("事件寫不進去：{why}", err).In(lang.Console()))
	}
}

// Opened 記下 DevDomain 自己啟動了。
func (e *Engine) Opened(version string) {
	e.Note(context.Background(), events.Event{Kind: events.App, Say: lang.T("DevDomain {version}啟動", version)})
}

func (e *Engine) Closed() {
	e.Note(context.Background(), events.Event{Kind: events.App, Say: lang.T("DevDomain 停止")})
}

// difference 看改設定是做了哪一種事，跟哪一筆網域有關。只調整順序的是空白，不用記。
func difference(old, next config.Config) (kind, site string) {
	added := slices.DeleteFunc(slices.Clone(next.Sites), func(s config.Site) bool { return old.SiteIndex(s.ID) >= 0 })
	removed := slices.DeleteFunc(slices.Clone(old.Sites), func(s config.Site) bool { return next.SiteIndex(s.ID) >= 0 })
	one := func(sites []config.Site) string {
		if len(sites) == 1 {
			return sites[0].ID
		}
		return ""
	}
	switch {
	case len(added) > 0:
		return events.Added, one(added)
	case len(removed) > 0:
		return events.Removed, one(removed)
	case old.Paused != next.Paused:
		return pausing(next.Paused), ""
	}
	for _, s := range next.Sites {
		switch before := old.Sites[old.SiteIndex(s.ID)]; {
		case before.Paused != s.Paused:
			return pausing(s.Paused), s.ID
		case before.Rev != s.Rev:
			return events.Changed, s.ID
		}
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

const eventPart = 1000

// onComputer 讀使用者電腦上的事件。連不到時當作沒有，之後會接著讀。
// oldest 是從最舊的開始，要全部讀完時用，等久一點。平常每秒問一次，沒開的時候不能讓畫面跟著等。
func (e *Engine) onComputer(ctx context.Context, after int64, limit int, oldest bool, c lang.Code) (got control.Events, err error) {
	got.Next = after
	host := e.Host(e.settings())
	if host == nil {
		return got, nil
	}
	q, wait := url.Values{"after": {strconv.FormatInt(after, 10)}, "limit": {strconv.Itoa(limit)}}, time.Second
	if oldest {
		q.Set("oldest", "1")
		wait = 10 * time.Second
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
	computer, err := e.onComputer(ctx, at.Computer, limit, false, c)
	if err != nil {
		return nil, at, err
	}
	all := slices.Concat([]events.Entry{}, here.Entries, computer.Entries)
	slices.SortStableFunc(all, byTime)
	return all[max(0, len(all)-limit):], EventCursor{here.Next, computer.Next}, nil
}

// EachEvent 從最舊的開始，把全部的事件照時間一件一件交給 each。
func (e *Engine) EachEvent(ctx context.Context, c lang.Code, each func(events.Entry) error) error {
	sides := []*side{
		{read: func(after int64) (control.Events, error) { return e.here(after, eventPart, true, c) }},
		{read: func(after int64) (control.Events, error) { return e.onComputer(ctx, after, eventPart, true, c) }},
	}
	for {
		for _, s := range sides {
			if err := s.fill(); err != nil {
				return err
			}
		}
		sides = slices.DeleteFunc(sides, func(s *side) bool { return len(s.waiting) == 0 })
		if len(sides) == 0 {
			return nil
		}
		first := slices.MinFunc(sides, func(a, b *side) int { return byTime(a.waiting[0], b.waiting[0]) })
		if err := each(first.waiting[0]); err != nil {
			return err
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
