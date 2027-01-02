package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"devdomain/lang"
)

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	return s
}

func save(t *testing.T, s *Store, label string, edit func(*Config)) Config {
	t.Helper()
	c, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	edit(&c)
	if err := s.Save(c, lang.Raw(label)); err != nil {
		t.Fatal(err)
	}
	return c
}

// 同一毫秒存了好幾次，或電腦的時間往回調過，新的還是要排在前面。
func TestHistoryOrderDoesNotDependOnTheClock(t *testing.T) {
	s := openStore(t)
	clock := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	want := []string{"初始設定"}
	for i := range 10 {
		if i == 5 {
			clock = clock.Add(-time.Hour)
		}
		label := strconv.Itoa(i)
		save(t, s, label, func(c *Config) { c.Settings.LogKeep = i + 1 })
		want = slices.Insert(want, 0, label)
	}
	h, err := s.History()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range h {
		got = append(got, e.Label)
	}
	if !slices.Equal(got, want) {
		t.Errorf("得到 %v\n要的 %v", got, want)
	}
	if !h[0].At.Equal(clock) {
		t.Errorf("顯示的時間要是真的時間，得到 %v", h[0].At)
	}
}

func TestLoadWithoutFileReturnsDefault(t *testing.T) {
	c, err := openStore(t).Load()
	if err != nil || len(c.Sites) != 0 || c.Settings.CAName == "" {
		t.Errorf("得到 %+v, %v", c, err)
	}
}

func TestSaveThenLoad(t *testing.T) {
	s := openStore(t)
	save(t, s, "新增 shop.localhost", func(c *Config) { c.Sites = append(c.Sites, site("shop.localhost", "localhost:5173")) })
	got, err := s.Load()
	if err != nil || len(got.Sites) != 1 || got.Sites[0].Domains[0] != "shop.localhost" || !got.Sites[0].Options.Compress {
		t.Errorf("得到 %+v, %v", got.Sites, err)
	}
}

func TestOldFileGetsDefaultsForNewFields(t *testing.T) {
	s := openStore(t)
	old := `{"schema":1,"sites":[{"id":"a","domains":["shop.localhost"],"type":"proxy","targets":["localhost:5173"],"options":{"compress":false}}]}`
	if err := os.WriteFile(filepath.Join(s.dir, "config.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	o := c.Sites[0].Options
	if o.Compress || o.DialTimeout != "3s" || o.HTTPS != HTTPSRedirect || c.Settings.HistoryKeep != 50 || c.Settings.StatsDays != 30 || c.Settings.StatsPaths != 100 || c.Settings.EventMaxSize != "1MB" || c.Settings.EventKeep != 3 {
		t.Errorf("得到 %+v / %+v", o, c.Settings)
	}
}

func TestBrokenFileIsNotTreatedAsEmpty(t *testing.T) {
	s := openStore(t)
	path := filepath.Join(s.dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"sites": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); !errors.Is(err, ErrBroken) {
		t.Errorf("得到 %v", err)
	}
}

func TestSaveFailureKeepsOldFile(t *testing.T) {
	s := openStore(t)
	save(t, s, "第一次", func(c *Config) { c.Paused = true })
	history := filepath.Join(s.dir, "history")
	if err := os.RemoveAll(history); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(history, nil, 0o600); err != nil { // 資料夾變成檔案，變更紀錄寫不進去
		t.Fatal(err)
	}
	if err := s.Save(Default(), lang.Raw("第二次")); err == nil {
		t.Fatal("應該報錯")
	}
	c, err := s.Load()
	if err != nil || !c.Paused {
		t.Errorf("原本的設定應該還在：%+v, %v", c, err)
	}
}

func TestHistoryKeepsNewestAndCanGoBack(t *testing.T) {
	s := openStore(t)
	labels := []string{"一", "二", "三", "四", "五"}
	for i, l := range labels {
		save(t, s, l, func(c *Config) {
			c.Settings.HistoryKeep = 3
			c.Settings.LogKeep = i + 1
		})
	}
	h, err := s.History()
	if err != nil || len(h) != 3 || h[0].Label != "五" || h[2].Label != "三" {
		t.Fatalf("得到 %+v, %v", h, err)
	}
	c, err := s.At(h[1].ID)
	if err != nil || c.Settings.LogKeep != 4 {
		t.Errorf("得到 LogKeep=%d, %v", c.Settings.LogKeep, err)
	}
	if _, err := s.At("../config"); !errors.Is(err, ErrNoEntry) {
		t.Errorf("不能讀到別的檔案：%v", err)
	}
}

func TestHistoryIsKeptForever(t *testing.T) {
	s := openStore(t)
	for i := range 60 { // 預設只留 50 筆
		save(t, s, fmt.Sprint(i), func(c *Config) { c.Settings.HistoryKeep = 0 })
	}
	if h, err := s.History(); err != nil || len(h) != 61 { // 多一筆「初始設定」
		t.Errorf("不刪除時得到 %d 筆，%v", len(h), err)
	}
	save(t, s, "改回來", func(c *Config) { c.Settings.HistoryKeep = 2 })
	if h, err := s.History(); err != nil || len(h) != 2 || h[0].Label != "改回來" {
		t.Errorf("改回數字之後得到 %+v，%v", h, err)
	}
}

func TestFirstChangeRecordsWhatWasThereBefore(t *testing.T) {
	s := openStore(t)
	save(t, s, "新增", func(c *Config) { c.Paused = true })
	h, _ := s.History()
	if len(h) != 2 || h[0].Label != "新增" {
		t.Fatalf("得到 %+v", h)
	}
	c, err := s.At(h[1].ID)
	if err != nil || c.Paused {
		t.Errorf("第一筆應該是改之前的設定：%+v, %v", c, err)
	}
}

// 0.14 以前的變更紀錄只有一句中文，換了語言也要翻得出來。
func TestOldLabels(t *testing.T) {
	for label, want := range map[string]string{
		"新增 shop.localhost":                      "Added shop.localhost",
		"還原到 12/28 15:04（刪除 購物網站）":               "Restored to 12/28 15:04 (Deleted 購物網站)",
		"還原到 12/28 15:04（還原到 12/27 09:00（初始設定））": "Restored to 12/28 15:04 (Restored to 12/27 09:00 (Initial settings))",
		"修改設定":   "Changed settings",
		"沒看過的說法": "沒看過的說法",
	} {
		text := readLabel(label)
		if got := text.In("en"); got != want {
			t.Errorf("%q 翻成 %q，要是 %q", label, got, want)
		}
		if got := text.String(); got != label {
			t.Errorf("%q 用原文說變成 %q", label, got)
		}
	}
}

// 0.26.0 開始有上下限。以前存得進去的值不換的話，每次存檔都會被擋下來，連別的網域也不能改
func TestOldTimeoutsStillSave(t *testing.T) {
	for _, x := range []struct{ dial, retry, wantDial, wantRetry string }{
		{"48h", "2s", "24h", "2s"},
		{"0s", "30d", "3s", "24h"}, // Caddy 把 0 當成預設的 3 秒
		{"", "0.5ms", "3s", "1ms"},
		{"1ms", "24h", "1ms", "24h"},
	} {
		s := openStore(t)
		old := NewSite()
		old.ID, old.Domains, old.Targets = "old", []string{"old.localhost"}, []string{"localhost:1"}
		old.Options.DialTimeout, old.Options.RetryAfter = x.dial, x.retry
		save(t, s, "舊版存的", func(c *Config) { c.Sites = []Site{old} })
		c, err := s.Load()
		if err != nil {
			t.Fatal(err)
		}
		entries, err := s.History()
		if err != nil {
			t.Fatal(err)
		}
		past, err := s.At(entries[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(Config{Schema: SchemaVersion, Settings: DefaultSettings(), Sites: []Site{old}})
		if err != nil {
			t.Fatal(err)
		}
		shared, err := Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		for from, got := range map[string]Config{"設定檔": c, "變更紀錄": past, "匯入的檔案": shared} {
			if o := got.Sites[0].Options; o.DialTimeout != x.wantDial || o.RetryAfter != x.wantRetry {
				t.Errorf("%s 的 %s、%s 變成 %s、%s", from, x.dial, x.retry, o.DialTimeout, o.RetryAfter)
			}
			if ps := Validate(got, Ports{HTTP: 80, HTTPS: 443}); len(ps) > 0 {
				t.Errorf("%s：%v", from, ps)
			}
		}
	}
}
