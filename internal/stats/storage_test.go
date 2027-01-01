package stats

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 磁碟全滿時存不進去，用量還是要看得到，不然沒有地方可以清。
func TestUsedWhenItCannotBeSaved(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "access.log")
	s := Open(filepath.Join(dir, "stats.json.gz"), log, func() Options { return Options{Days: 30, Paths: 10} })
	if err := s.Read(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.file, 0o700); err != nil { // 這個位置是資料夾，就寫不進去
		t.Fatal(err)
	}
	s.dirty = true
	if s.Save() == nil {
		t.Fatal("要存不進去才測得到")
	}
	if _, _, err := s.Used(); err != nil {
		t.Errorf("得到 %v", err)
	}
}

func TestCutByTime(t *testing.T) {
	k := open(t)
	day := 24 * time.Hour
	for _, ago := range []time.Duration{20 * day, 10 * day, 3 * day, time.Minute} {
		k.visit(ago, "shop.localhost", "/a", 200, 5)
	}
	k.want("30d", 4)
	if err := k.Save(); err != nil {
		t.Fatal(err)
	}
	used, oldest, err := k.Used()
	if err != nil || used == 0 || k.at.Sub(oldest) < 19*day {
		t.Fatalf("得到 %d %v %v", used, oldest, err)
	}
	moment := k.at.Add(-7 * day)
	asked, err := k.Cut(moment, false)
	if err != nil || asked.Bytes == 0 || asked.Bytes >= used {
		t.Fatalf("先問得到 %+v %v", asked, err)
	}
	k.want("30d", 4)
	if done, err := k.Cut(moment, true); err != nil || done != asked {
		t.Errorf("清掉 %+v %v", done, err)
	}
	k.want("30d", 2)
	k.reopen()
	k.want("30d", 2) // 存起來了，重開也不會從記錄檔再算一次
	if _, err := k.Cut(time.Time{}, true); err != nil {
		t.Error(err)
	}
	k.want("30d", 0)
}
