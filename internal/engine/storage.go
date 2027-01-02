package engine

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/storage"
	"devdomain/internal/term"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// keeper 是管一種資料的：用了多少，和清掉某個時間之前的。
type keeper struct {
	used func() (bytes int64, oldest time.Time, err error)
	cut  func(before time.Time, really bool) (storage.Cut, error)
}

// keepers 是放在 container 裡的。記錄的完整內容由中間層管，不在這裡。
func (e *Engine) keepers(ctx context.Context) map[string]keeper {
	logs := func(path string) keeper {
		return keeper{
			func() (int64, time.Time, error) { return accesslog.Used(path) },
			func(before time.Time, really bool) (storage.Cut, error) { return accesslog.Cut(path, before, really) },
		}
	}
	access := logs(e.AccessLog())
	requests := access.cut
	access.cut = func(before time.Time, really bool) (storage.Cut, error) {
		if really { // 還沒算進統計的先算，清掉就讀不到了
			if err := e.Stats.Read(); err != nil {
				return storage.Cut{}, err
			}
		}
		return requests(before, really)
	}
	results := e.benchBook()
	return map[string]keeper{
		storage.Logs: access, storage.Messages: logs(e.RuntimeLog()),
		storage.Events: {e.Events.Used, func(before time.Time, really bool) (storage.Cut, error) {
			return e.Events.Cut(before, really, events.By(ctx))
		}},
		storage.History: {e.Store.Used, e.Store.Cut}, storage.Bench: {results.Used, results.Cut}, storage.Stats: {e.Stats.Used, e.Stats.Cut},
	}
}

// Storage 是每一種資料用了多少，用最多的在前面。more 是中間層的。這台電腦問不到時，只有 container 裡的。
func (e *Engine) Storage(ctx context.Context, more ...storage.Item) ([]storage.Item, error) {
	here := more
	for kind, k := range e.keepers(ctx) {
		x := storage.Item{Kind: kind}
		var err error
		if x.Bytes, x.Oldest, err = k.used(); err != nil {
			return nil, err
		}
		here = append(here, x)
	}
	s := e.settings()
	var computer []storage.Item
	if host := e.Host(s); host != nil {
		if err := host.Call(ctx, http.MethodGet, "storage", nil, &computer); err != nil && !errors.Is(err, control.ErrDown) {
			return nil, err
		}
	}
	if edge := e.Edge(s); edge != nil {
		var mail storage.Item
		err := edge.Call(ctx, http.MethodGet, "mail/storage", nil, &mail)
		if err == nil {
			computer = append(computer, mail)
		} else if !errors.Is(err, control.ErrDown) {
			return nil, err
		}
	}
	return storage.Merge(here, computer), nil
}

// ErrNoKind 是沒有這一種資料。
var ErrNoKind = lang.T("不支援這個功能")

// CutStorage 清掉一種資料在 before 之前的，零是全部。really 是 false 時只算會清掉多少。
func (e *Engine) CutStorage(ctx context.Context, kind string, before time.Time, really bool) (out storage.Cut, err error) {
	method, query, s := http.MethodGet, "", e.settings()
	if really {
		method = http.MethodDelete
	}
	if !before.IsZero() {
		query = "?" + url.Values{"before": {before.Format(time.RFC3339Nano)}}.Encode()
	}
	if k, ok := e.keepers(ctx)[kind]; ok {
		if out, err = k.cut(before, really); err != nil {
			return out, err
		}
	} else if kind != storage.Servers && kind != storage.Mail {
		return out, ErrNoKind
	}
	client, action := e.Host(s), "storage/"+kind
	if kind == storage.Mail {
		client, action = e.Edge(s), "mail/storage/cut"
	}
	if client == nil || (kind != storage.Servers && kind != storage.Mail && kind != storage.Events) {
		return out, nil
	}
	var there storage.Cut
	err = client.Call(ctx, method, action+query, nil, &there)
	if kind == storage.Events && errors.Is(err, control.ErrDown) { // 背景程式沒開時，先清 container 裡的
		err = nil
	}
	return out.Add(there), err
}

// Disk 是放 container 資料的磁碟。問不到是零。
func (e *Engine) Disk() filesys.Disk {
	d, _ := filesys.DiskOf(e.DataDir)
	return d
}

// diskLook 是多久看一次磁碟。
const diskLook = time.Minute

// WatchDisks 定時看磁碟剩多少，不到設定的就記成事件，直到 ctx 結束。
func (e *Engine) WatchDisks(ctx context.Context) {
	w := diskWatch{}
	for {
		s := e.settings()
		least, _ := config.ParseSize(s.DiskWarn) // 存進來時檢查過了，0 是不提醒
		here := e.Disk()
		w.look(ctx, e, lang.T("container 的磁碟"), here, least)
		if host := e.Host(s); host != nil && least > 0 {
			// Linux 上兩邊通常是同一個磁碟，說一次就好
			if state, err := host.State(ctx); err == nil && (state.Disk.Name != "" || state.Disk.Total != here.Total) {
				w.look(ctx, e, lang.T("這台電腦的磁碟"), state.Disk, least)
			}
		}
		if !rest(ctx, diskLook) {
			return
		}
	}
}

// diskWatch 是哪些磁碟已經說過了。
type diskWatch map[string]bool

// look 剛掉到 least 以下時說一次，多出兩成才算恢復，不然在附近上上下下會一直說。
func (w diskWatch) look(ctx context.Context, e *Engine, where *lang.Text, d filesys.Disk, least int64) {
	name := where.Source()
	switch {
	case d.Total == 0: // 問不到
	case d.Free >= least+least/5:
		delete(w, name)
	case d.Free < least && !w[name]:
		w[name] = true
		e.Note(ctx, events.Event{Kind: events.Disk, Bad: true, Say: lang.T("{where}剩{size}", where, term.Size(d.Free))})
	}
}
