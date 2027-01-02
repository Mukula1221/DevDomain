package filter

import (
	"testing"
	"time"

	"devdomain/internal/filter/journal"
)

func TestCutByTime(t *testing.T) {
	f := &Filter{}
	f.records.body = 1 << 10
	f.records.journal = journal.Open(journal.Options{Dir: t.TempDir(), Limits: roomy, Interrupted: interrupted})
	t.Cleanup(func() { f.records.journal.Close() })
	if used, oldest := f.Used(); used != 0 || !oldest.IsZero() {
		t.Errorf("還沒記過得到 %d %v", used, oldest)
	}
	s := &f.records
	add := func(id string) {
		r := s.begin(&record{id: id, of: "site:a", method: "GET", host: "shop.localhost", uri: "/" + id, started: time.Now()})
		s.add(r, Reply, []byte("0123456789"))
		finish(s, r)
	}
	add("old1")
	add("old2")
	time.Sleep(20 * time.Millisecond)
	moment := time.Now()
	time.Sleep(20 * time.Millisecond)
	add("new")
	asked, err := f.Cut(moment, false)
	if used, _ := f.Used(); err != nil || asked.Count != 2 || asked.Bytes < 20 || asked.Bytes >= used {
		t.Fatalf("先問得到 %+v，一共 %d，%v", asked, used, err)
	}
	if done, err := f.Cut(moment, true); err != nil || done != asked {
		t.Errorf("清掉 %+v %v", done, err)
	}
	left := 0
	for x := range f.Newest() {
		if left++; x.UUID != "new" {
			t.Errorf("還留著 %s", x.UUID)
		}
	}
	if left != 1 {
		t.Errorf("剩 %d 筆", left)
	}
	if _, err := f.Cut(time.Time{}, true); err != nil {
		t.Error(err)
	}
	if used, oldest := f.Used(); !oldest.IsZero() || used > 100 {
		t.Errorf("全部清掉之後還用了 %d，最舊的是 %v", used, oldest)
	}
}
