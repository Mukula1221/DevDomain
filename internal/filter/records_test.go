package filter

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func newRecords(keep int, body, memory int64) *records {
	s := &records{}
	s.limit(keep, body, memory)
	return s
}

func (s *records) ids() (out []string) {
	for _, x := range s.summaries() {
		out = append(out, x.UUID)
	}
	return out
}

func begin(s *records, id string) *record {
	return s.begin(&record{id: id, of: "site:a", started: time.Now()})
}

func finish(s *records, r *record) {
	s.update(r, func(r *record) { r.status, r.ended = 200, time.Now() })
}

// 放不下時先丟最舊的。進行中的通常是熱更新的 WebSocket，最後才丟。
func TestOldestGoesFirstButNotWhatIsStillRunning(t *testing.T) {
	s := newRecords(3, 1000, 1e6)
	begin(s, "socket")
	for i := range 5 {
		finish(s, begin(s, fmt.Sprint(i)))
	}
	if got := s.ids(); !slices.Equal(got, []string{"4", "3", "socket"}) {
		t.Errorf("新的在前面，得到 %v", got)
	}
	s.limit(1, 1000, 1e6)
	if got := s.ids(); !slices.Equal(got, []string{"4"}) {
		t.Errorf("最新的一定要留著，得到 %v", got)
	}
}

func TestContentIsCutAtTheLimit(t *testing.T) {
	s := newRecords(10, 10, 1e6)
	r := begin(s, "a")
	for range 3 {
		s.add(r, reply, []byte("12345678"))
	}
	got, ok := s.content("a", reply)
	if !ok || string(got.data) != "1234567812" || got.size != 24 {
		t.Errorf("只留前面，但是要知道全部有多大：%q %d", got.data, got.size)
	}
	s.add(r, reply, []byte("more"))
	if string(got.data) != "1234567812" {
		t.Error("拿出去的內容不能再變")
	}
	if _, ok := s.content("nope", reply); ok {
		t.Error("沒有這一筆")
	}
}

func TestTotalMemory(t *testing.T) {
	s := newRecords(1000, 10_000, 100_000)
	for i := range 50 {
		r := begin(s, fmt.Sprint(i))
		s.add(r, ask, []byte(strings.Repeat("a", 5000)))
		s.add(r, reply, []byte(strings.Repeat("b", 9000)))
		finish(s, r)
		if s.used > 100_000 {
			t.Fatalf("第 %d 筆之後用了 %d", i, s.used)
		}
	}
	if n := len(s.ids()); n < 3 || n > 10 {
		t.Errorf("還有 %d 筆", n)
	}
	gone := begin(s, "gone")
	s.clear(nil)
	s.add(gone, reply, []byte("late")) // 清掉之後才來的不能算進去
	s.update(gone, func(r *record) { r.status = 200 })
	if s.used != 0 || len(s.ids()) != 0 {
		t.Errorf("清掉之後還用 %d，有 %v", s.used, s.ids())
	}
}

func TestClearOnlySome(t *testing.T) {
	s := newRecords(10, 100, 1e6)
	begin(s, "a")
	s.begin(&record{id: "b", of: "project:x"})
	s.clear([]string{"project:x", "site:zzz"})
	if got := s.ids(); !slices.Equal(got, []string{"a"}) {
		t.Errorf("得到 %v", got)
	}
}

// 畫面每秒問一次，沒有變就不用再送一次。
func TestTickChangesOnlyWhenSomethingDoes(t *testing.T) {
	s := newRecords(10, 100, 1e6)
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
}

func TestMessagesKeepTheNewest(t *testing.T) {
	s := newRecords(10, 300, 1e6)
	r := begin(s, "socket")
	for i := range 20 {
		s.say(r, message{Sent: i%2 == 0, Kind: "text", Size: 2, data: fmt.Appendf(nil, "%02d", i)})
	}
	got, from := s.messages("socket", 0)
	if len(got) < 2 || string(got[len(got)-1].data) != "19" || from != 20-len(got) {
		t.Fatalf("要留最新的，得到 %d 則，從第 %d 則", len(got), from)
	}
	more, from := s.messages("socket", 18)
	if len(more) != 2 || from != 18 || string(more[0].data) != "18" {
		t.Errorf("只要還沒看過的，得到 %d 則，從第 %d 則", len(more), from)
	}
	s.say(r, message{Kind: "text", Size: 5000, data: []byte(strings.Repeat("x", 5000))})
	got, _ = s.messages("socket", 20)
	if len(got) != 1 || len(got[0].data) != 300 || got[0].Size != 5000 {
		t.Errorf("很長的一則也只留前面：%d %d", len(got[0].data), got[0].Size)
	}
}

func TestManyAtOnce(t *testing.T) {
	s := newRecords(20, 1000, 50_000)
	var wait sync.WaitGroup
	for i := range 40 {
		wait.Go(func() {
			r := begin(s, fmt.Sprint(i))
			for range 30 {
				s.add(r, ask, []byte("ask"))
				s.add(r, reply, []byte(strings.Repeat("r", 100)))
				s.say(r, message{Kind: "text", Size: 1, data: []byte("m")})
				s.summaries()
				s.content(r.id, reply)
				s.messages(r.id, 0)
				s.detail(r.id)
			}
			finish(s, r)
		})
	}
	wait.Wait()
	if n := len(s.ids()); n > 20 || s.used > 50_000 || s.used <= 0 {
		t.Errorf("得到 %d 筆，用了 %d", n, s.used)
	}
}
