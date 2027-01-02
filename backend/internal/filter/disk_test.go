package filter_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/filter"
	"devdomain/internal/testkit"
	"devdomain/lang"
)

// 重開 DevDomain 之後，錄到的還在，也接著錄到原本的時間。
func TestRecordingSurvivesRestart(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") }, nil)
	b.ask("POST /before", "apple")
	first := b.newest()
	if err := b.f.Close(); err != nil {
		t.Fatal(err)
	}
	b.f = filter.New(b.e)
	t.Cleanup(func() { b.f.Close() })
	eventually(t, "讀回來", func() bool { return len(b.f.List()) == 1 })
	got, _ := b.f.Detail(first.UUID)
	body, _ := b.f.Content(first.UUID, filter.Ask)
	if got.URI != "/before" || string(body.Data) != "apple" || got.Millis != first.Millis || !got.Ended.Equal(first.Ended) {
		t.Errorf("得到 %+v %q", got, body.Data)
	}
	if left := b.e.Watching(); len(left) != 1 {
		t.Errorf("還沒到時間，要接著錄：%v", left)
	}
	id, err := b.f.Replay(first.UUID, nil) // 重開之前錄的也能重送
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "重送", func() bool { d, _ := b.f.Detail(id); return !d.Ended.IsZero() && d.Origin.Same != nil })
}

// 選了不刪除，空間用完就停下來並說明原因。網站照常，之前錄的都在。改了設定再按一次就能繼續。
func TestStopsWhenFull(t *testing.T) {
	w := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat("x", 200_000)) }))
	limits := func(disk string) {
		s := config.DefaultSettings()
		s.InspectFile, s.InspectDisk, s.InspectHold = "1MB", disk, ""
		if err := w.e.SaveSettings(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	limits("1MB")
	shop := w.add("shop", nil)
	w.watch(shop)
	w.tend()
	get := func() {
		t.Helper()
		if res, got := w.send(w.h2, "GET", "shop", "/big", nil); res.StatusCode != 200 || len(got) != 200_000 {
			t.Fatalf("網站要照常，得到 %d %d", res.StatusCode, len(got))
		}
	}
	for range 12 {
		get()
	}
	eventually(t, "停下來", func() bool { return w.f.Stopped() != nil && len(w.e.Watching()) == 0 })
	if why := w.f.Stopped().In(lang.Source); why != "已達總大小上限" {
		t.Errorf("得到 %q", why)
	}
	eventually(t, "換回直接接", func() bool { return !strings.Contains(testkit.Caddyfile(t, w.e), "filter.sock") })
	said, err := w.e.Events.Read(0, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	for _, x := range said {
		if x.Bad && x.Kind == events.App && strings.Contains(x.Say.In(lang.Source), "已停止記錄完整內容：已達總大小上限") {
			told++
		}
	}
	if told != 1 {
		t.Errorf("事件要有一筆，得到 %d", told)
	}
	if n := len(w.f.List()); n < 2 || n > 5 {
		t.Errorf("之前錄的要在，得到 %d 筆", n)
	}
	limits("10MB")
	before := len(w.f.List())
	w.f.Resume()
	w.watching(func(all engine.Watching) {
		all[engine.SiteKey(shop.ID)] = engine.Watched{Until: time.Now().Add(time.Hour)}
	})
	eventually(t, "接著錄", func() bool { get(); return len(w.f.List()) > before })
	if w.f.Stopped() != nil {
		t.Errorf("得到 %v", w.f.Stopped())
	}
}

// 進行中的排在最前面，結束之後換到寫完的那一份，不能少也不能重複。
func TestPageWhileRecording(t *testing.T) {
	more := make(chan struct{})
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			w.(http.Flusher).Flush()
			<-more
		}
	}, nil)
	b.ask("/a", "")
	go b.try("/wait", "")
	eventually(t, "進行中", func() bool { return len(b.f.Page(accesslog.Filter{}, time.Time{}, 10).Entries) == 2 })
	if p := b.f.Page(accesslog.Filter{}, time.Time{}, 1); len(p.Entries) != 2 || !p.Entries[0].Ended.IsZero() || p.Entries[1].URI != "/a" {
		t.Errorf("進行中的不算在筆數裡：%+v", p)
	}
	close(more)
	eventually(t, "結束", func() bool {
		p := b.f.Page(accesslog.Filter{}, time.Time{}, 1)
		return len(p.Entries) == 1 && p.Entries[0].URI == "/wait"
	})
}
