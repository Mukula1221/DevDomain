package config

import (
	"testing"
	"time"
)

func TestCutHistory(t *testing.T) {
	s := openStore(t)
	clock := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	for _, label := range []string{"一", "二", "三", "四"} { // 一天一筆，最前面還有「初始設定」
		save(t, s, label, func(*Config) {})
		clock = clock.AddDate(0, 0, 1)
	}
	used, oldest, err := s.Used()
	if err != nil || used == 0 || !oldest.Equal(time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("得到 %d %v %v", used, oldest, err)
	}
	moment := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	asked, err := s.Cut(moment, false)
	if err != nil || asked.Count != 3 {
		t.Fatalf("先問得到 %+v %v", asked, err)
	}
	if done, err := s.Cut(moment, true); err != nil || done != asked {
		t.Errorf("清掉 %+v，先問的是 %+v，%v", done, asked, err)
	}
	h, err := s.History()
	if err != nil || len(h) != 2 || h[0].Label != "四" || h[1].Label != "三" {
		t.Errorf("剩下 %+v %v", h, err)
	}
	if _, err := s.Cut(time.Time{}, true); err != nil {
		t.Error(err)
	}
	if c, err := s.Load(); err != nil || c.Schema != SchemaVersion {
		t.Errorf("目前的設定不能動到：%+v %v", c, err)
	}
	save(t, s, "五", func(*Config) {})
	if h, _ := s.History(); len(h) != 2 || h[1].Label != "初始設定" {
		t.Errorf("全部清掉之後再改，要留著改之前的：%+v", h)
	}
}
