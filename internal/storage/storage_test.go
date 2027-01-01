package storage

import (
	"runtime"
	"testing"
	"time"
)

func TestMerge(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	got := Merge([]Item{{Logs, 50, day}, {Events, 10, day.AddDate(0, 0, 3)}, {Mail, 0, time.Time{}}}, []Item{{Servers, 900, day}, {Events, 200, day}})
	want := []Item{{Servers, 900, day}, {Events, 210, day}, {Logs, 50, day}, {Mail, 0, time.Time{}}}
	if len(got) != len(want) {
		t.Fatalf("得到 %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 個得到 %+v，要的是 %+v", i+1, got[i], want[i])
		}
	}
	if x := (Cut{2, 30}).Add(Cut{3, 4}); x != (Cut{5, 34}) {
		t.Errorf("得到 %+v", x)
	}
	if x := (Cut{2, 30}).Add(Cut{Unknown, 4}); x != (Cut{Unknown, 34}) {
		t.Errorf("有一邊沒有數，就不能寫筆數：%+v", x)
	}
}

func TestDiskOf(t *testing.T) {
	d, err := DiskOf(t.TempDir())
	if err != nil || d.Free <= 0 || d.Total < d.Free {
		t.Errorf("得到 %+v %v", d, err)
	}
	if (d.Name != "") != (runtime.GOOS == "windows") {
		t.Errorf("名稱是 %q", d.Name)
	}
	t.Logf("%+v", d)
	if _, err := DiskOf("沒有這個資料夾"); err == nil {
		t.Error("問不到要說")
	}
}
