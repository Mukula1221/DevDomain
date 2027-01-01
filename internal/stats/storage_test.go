package stats

import (
	"testing"
	"time"
)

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
