package bench

import (
	"path/filepath"
	"testing"
	"time"
)

func TestCutByTime(t *testing.T) {
	b := Book{filepath.Join(t.TempDir(), "bench.json")}
	if used, oldest, err := b.Used(); used != 0 || !oldest.IsZero() || err != nil {
		t.Errorf("還沒量過得到 %d %v %v", used, oldest, err)
	}
	for i := range 5 {
		if _, err := b.Add(Result{Plan: Plan{Host: "a"}, Sent: int64(i), At: time.Unix(int64(100*i+100), 0)}, 0); err != nil {
			t.Fatal(err)
		}
	}
	if used, oldest, err := b.Used(); used == 0 || oldest.Unix() != 100 || err != nil {
		t.Errorf("得到 %d %v %v", used, oldest, err)
	}
	asked, err := b.Cut(time.Unix(250, 0), false)
	if err != nil || asked.Count != 2 {
		t.Fatalf("先問得到 %+v %v", asked, err)
	}
	if done, err := b.Cut(time.Unix(250, 0), true); err != nil || done != asked {
		t.Errorf("清掉 %+v %v", done, err)
	}
	if list, _ := b.List(); len(list) != 3 || list[2].Sent != 2 {
		t.Errorf("剩下 %+v", list)
	}
}
