package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/testkit"
	"devdomain/lang"
)

// happened 是記下來的事，一件一行：種類、是誰做的、做了什麼。
func happened(t *testing.T, e *engine.Engine) string {
	t.Helper()
	list, _, err := e.EventsAfter(t.Context(), engine.EventCursor{}, 100, lang.Source)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range list {
		out = append(out, strings.TrimSpace(x.Kind+" "+x.By+" "+x.Text))
	}
	return strings.Join(out, "\n")
}

func TestChangesAreRecorded(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil) // Caddy 沒開也要記
	if err := e.Caddy.Versions.EnsureFirst(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	ctx := events.With(t.Context(), events.Web)
	site := config.NewSite()
	site.Domains, site.Type, site.Body = []string{"shop"}, config.TypeRespond, "ok"
	shop, err := e.SaveSite(ctx, engine.SiteInput{Site: site})
	if err != nil {
		t.Fatal(err)
	}
	site.Domains = []string{"blog"}
	blog, err := e.SaveSite(events.With(ctx, events.Command), engine.SiteInput{Site: site})
	if err != nil {
		t.Fatal(err)
	}
	shop.Body = "new"
	settings := config.DefaultSettings()
	settings.LogKeep = 5
	_, saved := e.SaveSite(ctx, engine.SiteInput{Site: shop})
	if err := errors.Join(saved, e.PauseSite(ctx, shop.ID, true), e.PauseSite(ctx, shop.ID, false), e.Reorder(ctx, []string{blog.ID, shop.ID}), e.SaveSettings(ctx, settings),
		e.PauseAll(ctx, true), e.PauseAll(ctx, false), e.DeleteSite(ctx, blog.ID)); err != nil {
		t.Fatal(err)
	}
	if err := e.SaveSettings(ctx, config.Settings{}); err == nil {
		t.Fatal("這種設定不能存")
	}
	if err := e.ResetAll(ctx); err != nil {
		t.Fatal(err)
	}
	want := `add web 新增 shop.localhost
add command 新增 blog.localhost
change web 修改 shop.localhost
pause web 暫停 shop.localhost
resume web 啟動 shop.localhost
settings web 修改設定
pause web 全部暫停
resume web 全部啟動
remove web 刪除 blog.localhost
restore web 全部重設`
	if got := happened(t, e); got != want { // 調整順序和沒有成功的不用記
		t.Errorf("得到\n%s\n要的是\n%s", got, want)
	}
	list, _, _ := e.EventsAfter(t.Context(), engine.EventCursor{}, 100, lang.Source)
	if list[0].Site != shop.ID {
		t.Errorf("要知道是哪個網域：%+v", list[0])
	}
	if english, _, _ := e.EventsAfter(t.Context(), engine.EventCursor{}, 1, lang.English); english[0].Text != "Reset everything" {
		t.Errorf("要跟著語言換：%+v", english)
	}
}

// port 轉送和收信也要記，而且看得出是哪一種東西。
func TestForwardAndMailChangesAreRecorded(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	if err := e.Caddy.Versions.EnsureFirst(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	ctx := events.With(t.Context(), events.Web)
	f := config.NewForward()
	f.Name, f.Port, f.Targets = "測試資料庫", 5433, []string{"db.internal:5432"}
	made, err := e.SaveForward(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	made.Port = 5434
	_, err = e.SaveForward(events.With(ctx, events.Command), made)
	mail := func(change func(*config.Settings)) error {
		c, err := e.Store.Load()
		if err != nil {
			return err
		}
		change(&c.Settings)
		return e.SaveSettings(ctx, c.Settings)
	}
	other := config.NewForward()
	other.Port, other.Targets = 6380, []string{"localhost:6379"}
	file := config.Default()
	file.Forwards = []config.Forward{other}
	_, merged := e.Merge(ctx, file)
	if err := errors.Join(err, e.PauseForward(ctx, made.ID, true), e.PauseForward(ctx, made.ID, false), e.SetMail(ctx, true), e.SetMail(ctx, false),
		mail(func(s *config.Settings) { s.MailKeep = 10 }), mail(func(s *config.Settings) { s.MailOn = true }), mail(func(s *config.Settings) { s.MailKeep, s.LogKeep = 20, 5 }),
		e.DeleteForward(ctx, made.ID), merged); err != nil {
		t.Fatal(err)
	}
	want := `add web 新增 port 轉送「測試資料庫」
change command 修改 port 轉送「測試資料庫」
add web 加入匯入的設定
pause web 暫停 port 轉送「測試資料庫」
resume web 恢復 port 轉送「測試資料庫」
resume web 開始收信
pause web 停止收信
settings web 修改收信的設定
resume web 開始收信
settings web 修改設定
remove web 刪除 port 轉送「測試資料庫」`
	if got := happened(t, e); got != want {
		t.Errorf("得到\n%s\n要的是\n%s", got, want)
	}
	list, _, _ := e.EventsAfter(t.Context(), engine.EventCursor{}, 100, lang.Source)
	if list[0].Site != made.ID || list[5].Site != "" {
		t.Errorf("要知道是哪一筆：%+v", list)
	}
}

// 信在執行的那一邊，清掉之後要記在這邊。沒有清成功的不用記。
func TestClearingMailIsRecorded(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	var asked []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/mail") {
			asked = append(asked, r.Method)
		}
		w.Write([]byte("{}"))
	}))
	e.HostToken, e.HostPort = "tok", testkit.PortOf(t, s.URL)
	ctx := events.With(t.Context(), events.Web)
	if err := e.ClearMail(ctx); err != nil || strings.Join(asked, " ") != "DELETE" {
		t.Errorf("得到 %v %v", asked, err)
	}
	s.Close()
	if err := e.ClearMail(ctx); !errors.Is(err, control.ErrDown) {
		t.Errorf("得到 %v", err)
	}
	e.HostToken = ""
	if got := happened(t, e); got != "remove web 刪除全部信件" {
		t.Errorf("得到 %q", got)
	}
}

// computer 是假的 devdomain-host，at 是每一件事離 base 幾秒。
func computer(t *testing.T, e *engine.Engine, base time.Time, at ...int) (asked *[]string) {
	t.Helper()
	asked = &[]string{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.Method+" "+strings.TrimPrefix(r.URL.String(), control.Path))
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		first, last := int(after), len(at)
		if r.URL.Query().Get("oldest") != "" {
			last = min(last, first+limit)
		} else {
			first = max(first, last-limit)
		}
		out := control.Events{Entries: []events.Entry{}, Next: max(after, int64(last))}
		for _, second := range at[min(first, last):last] {
			out.Entries = append(out.Entries, events.Entry{At: base.Add(time.Duration(second) * time.Second), Kind: events.Started, Text: "電腦 " + strconv.Itoa(second)})
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(s.Close)
	e.HostToken, e.HostPort = "tok", testkit.PortOf(t, s.URL)
	return asked
}

func TestEventsFromBothSides(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	base := time.Now().Truncate(time.Second)
	for _, second := range []int{1, 3, 5} {
		e.Note(t.Context(), events.Event{At: base.Add(time.Duration(second) * time.Second), Kind: events.App, Say: lang.Wrap(errors.New("這邊 " + strconv.Itoa(second)))})
	}
	texts := func(list []events.Entry) string {
		var out []string
		for _, x := range list {
			out = append(out, x.Text)
		}
		return strings.Join(out, "、")
	}
	computer(t, e, base, 2, 4, 6)
	list, next, err := e.EventsAfter(t.Context(), engine.EventCursor{}, 100, lang.Source)
	if err != nil || texts(list) != "這邊 1、電腦 2、這邊 3、電腦 4、這邊 5、電腦 6" {
		t.Fatalf("要照時間排：%s %v", texts(list), err)
	}
	if list, _, _ := e.EventsAfter(t.Context(), engine.EventCursor{}, 2, lang.Source); texts(list) != "這邊 5、電腦 6" {
		t.Errorf("太多時留新的：%s", texts(list))
	}
	cursor, ok := engine.ParseEventCursor(next.String())
	if !ok || cursor != next {
		t.Errorf("%v 讀回來是 %v", next, cursor)
	}
	if list, again, _ := e.EventsAfter(t.Context(), cursor, 100, lang.Source); len(list) != 0 || again != cursor {
		t.Errorf("沒有新的：%s %v", texts(list), again)
	}
	for _, bad := range []string{"", "x", "1", "1.x", "-1.2"} {
		if _, ok := engine.ParseEventCursor(bad); ok {
			t.Errorf("%q 應該看不懂", bad)
		}
	}

	var all []events.Entry
	if err := e.EachEvent(t.Context(), lang.Source, func(x events.Entry) error { all = append(all, x); return nil }); err != nil || texts(all) != "這邊 1、電腦 2、這邊 3、電腦 4、這邊 5、電腦 6" {
		t.Errorf("匯出時一段一段讀，順序也要對：%s %v", texts(all), err)
	}

	e.HostPort = 1 // devdomain-host 沒開
	if list, now, err := e.EventsAfter(t.Context(), cursor, 100, lang.Source); err != nil || len(list) != 0 || now != cursor {
		t.Errorf("連不到電腦時，這邊的照樣看得到：%s %v %v", texts(list), now, err)
	}
}

func TestClearBothSides(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	asked := computer(t, e, time.Now())
	e.Note(t.Context(), events.Event{Kind: events.App, Say: lang.T("修改設定")})
	if err := e.ClearEvents(events.With(context.Background(), events.Web)); err != nil {
		t.Fatal(err)
	}
	if got := happened(t, e); got != "clear web 清除以前的事件" {
		t.Errorf("得到 %s", got)
	}
	if (*asked)[0] != "DELETE events" {
		t.Errorf("電腦那邊的也要清：%v", *asked)
	}
}

// 有些事情過了才知道，記的是發生的時間，寫進檔案時排在後面
func TestLateEventsAreInOrder(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	base := time.Now().Truncate(time.Second)
	for _, second := range []int{1, 7, 5} {
		e.Note(t.Context(), events.Event{At: base.Add(time.Duration(second) * time.Second), Kind: events.App, Say: lang.Wrap(errors.New("這邊 " + strconv.Itoa(second)))})
	}
	computer(t, e, base, 2, 8, 6)
	var all []string
	if err := e.EachEvent(t.Context(), lang.Source, func(x events.Entry) error { all = append(all, x.Text); return nil }); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(all, "、"); got != "這邊 1、電腦 2、這邊 5、電腦 6、這邊 7、電腦 8" {
		t.Errorf("得到 %s", got)
	}
}
