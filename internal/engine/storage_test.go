package engine

import (
	"path/filepath"
	"testing"

	"devdomain/internal/events"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

func TestDiskIsToldOnce(t *testing.T) {
	e := &Engine{Events: events.Open(filepath.Join(t.TempDir(), "events.jsonl"), false, func() events.Limits { return events.Limits{Size: 1 << 20} })}
	w := diskWatch{}
	told := func(free int64) int {
		t.Helper()
		w.look(t.Context(), e, lang.T("這台電腦的磁碟"), filesys.Disk{Free: free, Total: 100e9}, 5e9)
		list, err := e.Events.Read(0, 100, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list {
			if x.Kind != events.Disk || !x.Bad {
				t.Errorf("得到 %+v", x)
			}
		}
		return len(list)
	}
	for i, x := range []struct {
		free int64
		want int
	}{{50e9, 0}, {4e9, 1}, {3e9, 1}, {5.5e9, 1}, {4.9e9, 1}, {20e9, 1}, {4e9, 2}} {
		if got := told(x.free); got != x.want {
			t.Errorf("第 %d 次剩 %d 時說了 %d 次，要的是 %d", i+1, x.free, got, x.want)
		}
	}
	w.look(t.Context(), e, lang.T("container 的磁碟"), filesys.Disk{}, 5e9) // 問不到
	if got := told(4e9); got != 2 {
		t.Errorf("問不到時不能當成滿了，說了 %d 次", got)
	}
	if d, err := filesys.DiskOf(t.TempDir()); err != nil || d.Free <= 0 || d.Total < d.Free {
		t.Errorf("得到 %+v %v", d, err)
	}
}
