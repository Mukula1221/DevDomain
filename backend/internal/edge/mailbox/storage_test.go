package mailbox

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCutByTime(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	if x := b.Used(); x.Bytes != 0 || !x.Oldest.IsZero() {
		t.Errorf("還沒有信時得到 %+v", x)
	}
	for i := range 4 {
		add(t, b, hello(fmt.Sprint(i)), "a@b.c")
	}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := range b.letters {
		b.letters[i].At = day.AddDate(0, 0, i)
	}
	if x := b.Used(); x.Bytes == 0 || !x.Oldest.Equal(day) {
		t.Errorf("得到 %+v", x)
	}
	moment := day.AddDate(0, 0, 2)
	asked, err := b.Cut(moment, false)
	if err != nil || asked.Count != 2 || len(b.List()) != 4 {
		t.Fatalf("先問得到 %+v %v", asked, err)
	}
	if done, err := b.Cut(moment, true); err != nil || done != asked || !slices.Equal(ids(b.List()), []int{4, 3}) {
		t.Errorf("清掉 %+v，剩 %v，%v", done, ids(b.List()), err)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.eml")); len(files) != 2 {
		t.Errorf("信的檔案也要刪掉：%v", files)
	}
	if again := ids(open(t, dir).List()); !slices.Equal(again, []int{4, 3}) {
		t.Errorf("重開之後是 %v", again)
	}
}
