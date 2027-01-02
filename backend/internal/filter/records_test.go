package filter

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/filter/journal"
)

var roomy = journal.Limits{File: 1 << 30, Hold: time.Hour, Sync: 50 * time.Millisecond, Wait: 5 * time.Second}

// openFilter 只有記錄的那一部分。同一個資料夾再開一次，就是重開 DevDomain。
func openFilter(t *testing.T, dir string, body int64, l journal.Limits) *Filter {
	t.Helper()
	f := &Filter{}
	f.records.body = body
	f.records.journal = journal.Open(journal.Options{Dir: dir, Limits: l, Interrupted: interrupted, Report: func(err error) { t.Error(err) }})
	t.Cleanup(func() { f.records.journal.Close() })
	return f
}

func newRecords(t *testing.T, body int64) (*records, *Filter) {
	f := openFilter(t, t.TempDir(), body, roomy)
	return &f.records, f
}

func (f *Filter) ids() (out []string) {
	for x := range f.Newest() {
		out = append(out, x.UUID)
	}
	return out
}

func begin(s *records, id string) *record {
	return s.begin(&record{id: id, of: "site:a", started: time.Now()})
}

func finish(s *records, r *record) {
	s.end(r, func(r *record) { r.status, r.ended = 200, time.Now() })
}

func bodyOf(t *testing.T, s *records, id string, which Side) (string, int64) {
	t.Helper()
	all, from, ok := s.find(id, time.Time{})
	if !ok {
		t.Fatalf("沒有 %s", id)
	}
	b, size, err := contentOf(all, from, which)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), size
}

// 結束之前和之後看到的要一樣，重開之後也是。
func TestSameBeforeAndAfter(t *testing.T) {
	dir := t.TempDir()
	f := openFilter(t, dir, 1000, roomy)
	s := &f.records
	odd := "na\xefve" // 不是 UTF-8 的標頭，重送時要一模一樣
	r := s.begin(&record{
		id: "0b36c1a2-5f0e-4e0a-9f0b-1c2d3e4f5a6b", of: "project:x", method: "POST", host: "shop.localhost:8443", uri: "/a?b=1", proto: "HTTP/2.0", tls: "tls1.3", ip: "127.0.0.1", started: time.Now(),
		asked: http.Header{"Cookie": {"sid=1", "b=2"}, "X-Odd": {odd}, "Host": {"shop.localhost:8443"}}, replay: &Origin{UUID: "old", Status: 404},
	})
	s.add(r, ask, []byte("apple"))
	s.answered(r, 201, http.Header{"Content-Type": {"text/plain"}, "Content-Encoding": {"GZIP"}})
	s.add(r, reply, []byte("pear"))
	s.say(r, message{At: time.Now(), Sent: true, Kind: "text", Size: 2, data: []byte("hi")})
	s.update(r, func(r *record) {
		r.mock, r.network, r.cache, r.replaced = &MockUse{"GET", "/x"}, &NetworkUse{Delay: 3, Failed: true}, "hit", 7
	})
	s.write(r)
	before, _ := f.Detail(r.id)
	if before.Status != 201 || before.Messages != 1 || before.Port != 8443 || before.Response.Encoding != "gzip" || before.Response.Kept != 4 || !before.Ended.IsZero() {
		t.Errorf("得到 %+v", before)
	}
	s.end(r, func(r *record) { r.ended, r.trailers = time.Now(), http.Header{"X-Sum": {"1"}} })
	same := func(f *Filter) {
		t.Helper()
		after, ok := f.Detail(r.id)
		if !ok || after.Millis <= 0 || len(after.Trailers) != 1 {
			t.Fatalf("得到 %+v", after)
		}
		for _, x := range [][2]any{{before.RequestHeaders, after.RequestHeaders}, {before.ResponseHeaders, after.ResponseHeaders}, {*before.Mock, *after.Mock}, {*before.Network, *after.Network}, {before.Cache, after.Cache}, {before.Replaced, after.Replaced}, {before.Request, after.Request}, {before.Response, after.Response}, {before.Origin.Status, after.Origin.Status}, {before.Messages, after.Messages}, {before.Of, after.Of}} {
			if fmt.Sprintf("%#v", x[0]) != fmt.Sprintf("%#v", x[1]) {
				t.Errorf("結束之前是 %#v，之後是 %#v", x[0], x[1])
			}
		}
		if value := after.RequestHeaders[len(after.RequestHeaders)-1]; value.Value != odd {
			t.Errorf("得到 %q", value.Value)
		}
		if body, size := bodyOf(t, &f.records, r.id, ask); body != "apple" || size != 5 {
			t.Errorf("得到 %q %d", body, size)
		}
		said, from := f.Messages(r.id, 0)
		if len(said) != 1 || from != 0 || string(said[0].Data) != "hi" || !said[0].Sent || said[0].Kind != "text" || said[0].Size != 2 || time.Since(said[0].At) > time.Minute {
			t.Errorf("得到 %+v", said)
		}
		if id, ok := f.Starting("0b36c1a2"); !ok || id != r.id {
			t.Errorf("用前面幾個字找，得到 %q", id)
		}
		if _, ok := f.Starting("0b36c1a3"); ok {
			t.Error("沒有這一筆")
		}
	}
	same(f)
	f.records.journal.Close()
	again := openFilter(t, dir, 1000, roomy)
	until(t, func() bool { return len(again.ids()) == 1 })
	same(again)
}

func until(t *testing.T, ok func() bool) {
	t.Helper()
	for range 1000 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("等不到")
}

func TestContentIsCutAtTheLimit(t *testing.T) {
	s, _ := newRecords(t, 10)
	r := begin(s, "a")
	for range 3 {
		s.add(r, reply, []byte("12345678"))
	}
	if got, size := bodyOf(t, s, "a", reply); got != "1234567812" || size != 24 {
		t.Errorf("只留前面，但是要知道全部有多大：%q %d", got, size)
	}
	finish(s, r)
	if got, size := bodyOf(t, s, "a", reply); got != "1234567812" || size != 24 {
		t.Errorf("結束之後得到 %q %d", got, size)
	}
	if _, _, ok := s.find("nope", time.Time{}); ok {
		t.Error("沒有這一筆")
	}
}

func TestClearOnlySome(t *testing.T) {
	s, f := newRecords(t, 100)
	begin(s, "a")
	gone := s.begin(&record{id: "b", of: "project:x"})
	finish(s, begin(s, "c"))
	s.end(s.begin(&record{id: "d", of: "project:x"}), func(r *record) { r.ended = time.Now() })
	if n, _ := f.Usage([]string{"project:x"}); n != 1 {
		t.Errorf("得到 %d", n)
	}
	if err := s.clear([]string{"project:x", "site:zzz"}); err != nil {
		t.Fatal(err)
	}
	s.add(gone, reply, []byte("late")) // 清掉之後才來的不能算進去
	finish(s, gone)
	if got := f.ids(); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("得到 %v", got)
	}
	if err := s.clear(nil); err != nil || len(f.ids()) != 0 {
		t.Errorf("得到 %v %v", f.ids(), err)
	}
}

// 照條件清掉時，還在進行中的留著，畫面上還在跑。
func TestRemoveKeepsRunning(t *testing.T) {
	s, f := newRecords(t, 100)
	begin(s, "running")
	waiting := begin(s, "waiting")
	s.hold(waiting)
	finish(s, waiting)
	finish(s, begin(s, "done"))
	if err := s.remove(func(accesslog.Request) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if got := f.ids(); !slices.Equal(got, []string{"running"}) {
		t.Errorf("得到 %v", got)
	}
}

// 畫面每秒問一次，沒有變就不用再送一次。
func TestTickChangesOnlyWhenSomethingDoes(t *testing.T) {
	s, _ := newRecords(t, 100)
	before := s.now()
	r := begin(s, "a")
	if s.now() == before {
		t.Error("多了一筆要看得出來")
	}
	before = s.now()
	s.add(r, reply, []byte("abc"))
	if s.now() != before {
		t.Error("內容一直在變，清單上看不到，不用重畫")
	}
	if finish(s, r); s.now() == before {
		t.Error("結束了要看得出來")
	}
	before = s.now()
	if s.clear([]string{"site:none"}); s.now() != before {
		t.Error("什麼都沒清掉")
	}
	if s.clear(nil); s.now() == before {
		t.Error("清掉了要看得出來")
	}
}

func TestMessagesKeepTheNewest(t *testing.T) {
	s, _ := newRecords(t, 300)
	r := begin(s, "socket")
	for i := range 20 {
		s.say(r, message{Sent: i%2 == 0, Kind: "text", Size: 2, data: fmt.Appendf(nil, "%02d", i)})
	}
	check := func() {
		t.Helper()
		got, from := s.messages("socket", 0)
		if len(got) < 2 || string(got[len(got)-1].data) != "19" || from != 20-len(got) {
			t.Fatalf("要留最新的，得到 %d 則，從第 %d 則", len(got), from)
		}
		more, from := s.messages("socket", 18)
		if len(more) != 2 || from != 18 || string(more[0].data) != "18" {
			t.Errorf("只要還沒看過的，得到 %d 則，從第 %d 則", len(more), from)
		}
	}
	check()
	copy := begin(s, "other")
	s.say(copy, message{Kind: "text", Size: 5000, data: []byte(strings.Repeat("x", 5000))})
	if got, _ := s.messages("other", 0); len(got) != 1 || len(got[0].data) != 300 || got[0].Size != 5000 {
		t.Errorf("很長的一則也只留前面：%d %d", len(got[0].data), got[0].Size)
	}
	finish(s, r)
	check()
}

func TestManyAtOnce(t *testing.T) {
	l := roomy
	l.File = 200_000
	f := openFilter(t, t.TempDir(), 1000, l)
	s := &f.records
	var wait sync.WaitGroup
	for i := range 40 {
		wait.Go(func() {
			r := begin(s, fmt.Sprint(i))
			for range 30 {
				s.add(r, ask, []byte("ask"))
				s.add(r, reply, []byte(strings.Repeat("r", 100)))
				s.say(r, message{Kind: "text", Size: 1, data: []byte("m")})
				s.running()
				s.messages(r.id, 0)
				f.Detail(r.id)
				f.Content(r.id, reply)
				f.Page(accesslog.Filter{}, time.Time{}, 10)
			}
			finish(s, r)
		})
	}
	wait.Wait()
	if n := len(f.ids()); n != 40 {
		t.Errorf("得到 %d 筆", n)
	}
	for i := range 40 {
		if got, size := bodyOf(t, s, fmt.Sprint(i), ask); got != strings.Repeat("ask", 30) || size != 90 {
			t.Errorf("第 %d 筆得到 %q", i, got)
		}
	}
}

// 在等別的結果時還不算寫完，但是清單上已經結束了。
func TestWaitsForTheRest(t *testing.T) {
	s, f := newRecords(t, 100)
	r := begin(s, "a")
	s.hold(r)
	finish(s, r)
	if n, _ := f.Usage(nil); n != 0 {
		t.Error("還沒等到結果")
	}
	if d, _ := f.Detail("a"); d.Ended.IsZero() || d.Mirror != nil {
		t.Errorf("得到 %+v", d)
	}
	s.release(r, func(r *record) { r.mirror = &MirrorUse{Status: 201, Done: true} })
	if d, _ := f.Detail("a"); d.Mirror == nil || d.Mirror.Status != 201 {
		t.Errorf("得到 %+v", d)
	}
	if n, _ := f.Usage(nil); n != 1 {
		t.Errorf("得到 %d 筆", n)
	}
}

// DevDomain 當掉之後，做到一半的要看得到，也看得出來是中途停掉的。
func TestInterruptedRequests(t *testing.T) {
	dir := t.TempDir()
	f := openFilter(t, dir, 1000, roomy)
	s := &f.records
	half := s.begin(&record{id: "half", of: "site:a", method: "GET", uri: "/half", started: time.Now(), asked: http.Header{}})
	s.answered(half, 200, http.Header{"Content-Type": {"text/plain"}})
	s.add(half, reply, []byte("first "))
	s.add(half, reply, []byte("second"))
	s.say(half, message{Kind: "text", Size: 1, data: []byte("m")})
	waiting := begin(s, "waiting")
	s.hold(waiting)
	s.update(waiting, func(r *record) { r.mirror = &MirrorUse{Target: "x"} })
	finish(s, waiting)
	begin(s, "asked")
	s.journal.Close() // 沒有先結束手上的，跟當掉一樣

	f = openFilter(t, dir, 1000, roomy)
	until(t, func() bool { return len(f.ids()) == 3 })
	d, _ := f.Detail("half")
	if d.Broken != Stopped || d.Ended.IsZero() || d.Status != 200 || d.Size != 12 || d.Response.Kept != 12 || d.Messages != 1 || d.Millis != 0 {
		t.Errorf("得到 %+v", d)
	}
	if got, _ := bodyOf(t, &f.records, "half", reply); got != "first second" {
		t.Errorf("得到 %q", got)
	}
	if d, _ := f.Detail("waiting"); d.Broken != "" || d.Status != 200 || d.Mirror.Error != MirrorTimeout || !d.Mirror.Done {
		t.Errorf("已經結束的不算中途停掉：%+v %+v", d.Summary, d.Mirror)
	}
	if d, _ := f.Detail("asked"); d.Broken != Stopped || d.Status != 0 {
		t.Errorf("得到 %+v", d)
	}
}

func TestStopFinishesEverything(t *testing.T) {
	dir := t.TempDir()
	f := openFilter(t, dir, 1000, roomy)
	begin(&f.records, "socket")
	f.records.stop()
	if d, _ := f.Detail("socket"); d.Broken != Stopped || d.Ended.IsZero() {
		t.Errorf("得到 %+v", d)
	}
}

func TestPage(t *testing.T) {
	s, f := newRecords(t, 100)
	logged := time.Now()
	add := func(id, uri string, change func(*record)) {
		r := s.begin(&record{id: id, of: "site:a", method: "GET", host: "shop.localhost", uri: uri, started: time.Now(), asked: http.Header{}})
		s.end(r, func(r *record) {
			r.status, r.ended = 200, logged.Add(time.Minute)
			if change != nil {
				change(r)
			}
		})
	}
	early := func(r *record) { r.ended = logged.Add(-time.Minute) } // 連線記錄已經刪掉的那一段
	for i := range 5 {
		add(fmt.Sprint("old", i), "/old", early)
	}
	for i := range 5 {
		add(fmt.Sprint("new", i), "/new", nil)
	}
	look := func(q accesslog.Filter, limit int) (ids []string, older int) {
		t.Helper()
		p := f.Page(q, logged, limit)
		for _, x := range p.Entries {
			ids = append(ids, x.UUID)
		}
		if p.More {
			t.Error("這麼少一定算得完")
		}
		return ids, p.Older
	}
	expect := func(q accesslog.Filter, limit int, want string, older int) {
		t.Helper()
		if ids, n := look(q, limit); strings.Join(ids, " ") != want || n != older {
			t.Errorf("得到 %v，後面還有 %d，要的是 %s %d", ids, n, want, older)
		}
	}
	all := accesslog.Filter{}
	expect(all, 3, "new4 new3 new2", 5) // new1 和 new0 在連線記錄裡，那邊會算
	expect(all, 7, "new4 new3 new2 new1 new0 old4 old3", 3)
	expect(accesslog.Filter{Search: "OLD"}, 2, "old4 old3", 3)
	expect(accesslog.Filter{Until: logged}, 10, "old4 old3 old2 old1 old0", 0)
	expect(accesslog.Filter{Since: logged}, 10, "new4 new3 new2 new1 new0", 0)

	// 連線記錄全部清掉之後，每一筆都只有這裡有
	if p := f.Page(all, time.Time{}, 3); len(p.Entries) != 3 || p.Older != 7 {
		t.Errorf("得到 %d 筆，後面還有 %d", len(p.Entries), p.Older)
	}

	// 接著來的要加在前面，不用從頭找
	add("again", "/new", func(r *record) { r.replay = &Origin{} })
	running := begin(s, "running")
	expect(all, 3, "running again new4 new3", 5)
	add("new5", "/new", nil)
	add("new6", "/new", nil)
	add("new7", "/new", nil)
	expect(all, 3, "running new7 new6 new5", 6) // 重送的那一筆不在連線記錄裡
	if ids, _ := look(accesslog.Filter{Status: accesslog.Problems}, 10); len(ids) != 0 {
		t.Errorf("還沒有回應的不算錯誤：%v", ids)
	}
	finish(s, running)
	expect(all, 3, "running new7 new6", 6)
	if err := s.remove(func(r accesslog.Request) bool { return r.URI == "/new" }); err != nil {
		t.Fatal(err)
	}
	expect(all, 3, "running old4 old3", 3)
	f.queries.tidy(time.Now())
	if len(f.queries.list) != mostQueries {
		t.Errorf("還在看的要留著，剩下 %d", len(f.queries.list))
	}
	f.queries.tidy(time.Now().Add(2 * idle))
	if len(f.queries.list) != 0 {
		t.Errorf("沒有人在看了，剩下 %d", len(f.queries.list))
	}
	expect(all, 3, "running old4 old3", 3)
}

// 一秒內寫完太多，記不住的那些要從檔案找。
func TestPageAfterABurst(t *testing.T) {
	s, f := newRecords(t, 100)
	finish(s, begin(s, "first"))
	f.Page(accesslog.Filter{}, time.Time{}, 10)
	var wait sync.WaitGroup
	for w := range 8 {
		wait.Go(func() {
			for i := range 700 {
				finish(s, begin(s, fmt.Sprintf("%d-%d", w, i)))
			}
		})
	}
	wait.Wait()
	finish(s, begin(s, "last"))
	p := f.Page(accesslog.Filter{}, time.Now().Add(time.Hour), 10)
	if len(p.Entries) != 10 || p.Entries[0].UUID != "last" || p.Older != 5592 {
		t.Errorf("得到 %d 筆，後面 %d", len(p.Entries), p.Older)
	}
}

func TestHeadersSurvive(t *testing.T) {
	h := headers{"A": {"x", "\xff\xfe", rawMark + "not ours"}, "B": {""}}
	b, err := h.MarshalJSON()
	var back headers
	if err = errors.Join(err, back.UnmarshalJSON(b)); err != nil || fmt.Sprint(back["A"][:2], back["B"]) != fmt.Sprint(h["A"][:2], h["B"]) || !bytes.Contains(b, []byte(`"x"`)) {
		t.Errorf("得到 %q %v", back, err)
	}
	if h["A"][1] != "\xff\xfe" {
		t.Error("原本的不能改到")
	}
}
