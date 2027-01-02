package accesslog

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"devdomain/internal/storage"
)

func TestCutByTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	if used, oldest, err := Used(path); used != 0 || !oldest.IsZero() || err != nil {
		t.Errorf("還沒有記錄時得到 %d %v %v", used, oldest, err)
	}
	write(t, path, at(1, "/1")+at(2, "/2"))
	first := roll(t, path, 3, true)
	write(t, path, at(11, "/11")+at(12, "/12")+at(29, "/29")+at(30, "/30"))
	roll(t, path, 31, true)
	write(t, path, at(41, "/41"))
	last := roll(t, path, 42, false)
	write(t, path, at(51, "/51")+at(52, "/52"))
	// 完全在之前的那個檔案壞掉了也要清得掉，在之後的不能動到
	if err := os.WriteFile(first+".gz", []byte("壞掉了"), 0o600); err != nil {
		t.Fatal(err)
	}
	untouched, _ := os.Stat(last)
	moment := time.Unix(1798235020, 0)

	asked, err := Cut(path, moment, false)
	if err != nil || asked.Count != storage.Unknown || asked.Bytes == 0 {
		t.Fatalf("先問得到 %+v %v", asked, err)
	}
	page := func() string {
		t.Helper()
		got, err := Requests(path, here, "", Filter{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		return uris(got.Entries)
	}
	if got := page(); got != "/11 /12 /29 /30 /41 /51 /52" {
		t.Fatalf("只問的時候不能清掉：%s", got)
	}
	before, _, _ := Used(path)
	done, err := Cut(path, moment, true)
	if err != nil || done != asked {
		t.Fatalf("清掉 %+v，先問的是 %+v，%v", done, asked, err)
	}
	if got := page(); got != "/29 /30 /41 /51 /52" {
		t.Errorf("清掉之後剩 %s", got)
	}
	after, oldest, err := Used(path)
	if err != nil || after >= before || oldest.Unix() != 1798235029 {
		t.Errorf("用量從 %d 變成 %d，最舊的是 %v，%v", before, after, oldest, err)
	}
	if now, err := os.Stat(last); err != nil || now.ModTime() != untouched.ModTime() {
		t.Errorf("都在之後的檔案不用重寫：%v", err)
	}

	if _, err := Cut(path, time.Time{}, true); err != nil || page() != "" {
		t.Errorf("全部清掉之後剩 %q，%v", page(), err)
	}
	if used, oldest, err := Used(path); used != 0 || !oldest.IsZero() || err != nil {
		t.Errorf("全部清掉之後還用了 %d，最舊的是 %v，%v", used, oldest, err)
	}
}
