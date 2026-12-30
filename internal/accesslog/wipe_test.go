package accesslog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	settleEvery = time.Millisecond // 測試的舊檔有的不壓縮，不用真的等
	os.Exit(m.Run())
}

func remove(t *testing.T, path string, f Filter) {
	t.Helper()
	if err := Remove(path, here, f); err != nil {
		t.Fatal(err)
	}
}

func everything(t *testing.T, path string) string {
	t.Helper()
	page, err := Requests(path, here, "", Filter{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return uris(page.Entries)
}

func TestRemoveSome(t *testing.T) {
	for _, zip := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "access.log")
		write(t, path, at(1, "/a1")+at(2, "/b1"))
		whole := roll(t, path, 3, zip)
		write(t, path, at(4, "/b2"))
		untouched := roll(t, path, 5, zip)
		write(t, path, at(6, "/a2")+"壞掉的一行\n"+at(7, "/b3")+at(8, "/a3"))
		r := &reader{t: t, path: path}
		r.want("/a1 /b1 /b2 /a2 /b3 /a3")
		size := func(name string) int64 {
			info, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			return info.Size()
		}
		before := size(path)

		remove(t, path, Filter{Search: "/a"})
		if got := everything(t, path); got != "/b1 /b2 /b3" {
			t.Errorf("壓縮=%v 剩下 %s", zip, got)
		}
		if size(path) != before {
			t.Error("Caddy 還在寫的檔案不能縮短")
		}
		if b, _ := os.ReadFile(path); strings.Contains(string(b), "/a2") || !strings.Contains(string(b), "壞掉的一行") {
			t.Errorf("內容要真的不見，別的要留著：%s", b)
		}
		r.want("") // 統計已經讀過的，不能再算一次
		write(t, path, at(9, "/a4"))
		r.want("/a4")

		remove(t, path, Filter{Until: time.Unix(1798235003, 0)})
		if got := everything(t, path); got != "/b2 /b3 /a4" {
			t.Errorf("壓縮=%v 清掉以前的，剩下 %s", zip, got)
		}
		for _, name := range []string{whole, whole + ".gz"} {
			if _, err := os.Stat(name); err == nil {
				t.Errorf("整個檔案都清掉的要刪除：%s", name)
			}
		}
		if _, first := os.Stat(untouched); zip != os.IsNotExist(first) {
			t.Error("沒有要清的舊檔不使用重寫")
		}
	}
}

// Caddy 換過檔之後，是記著自己寫到哪裡，不是接在最後面。用同樣的方式寫，看清掉之後讀不讀得到。
func TestClearWhileCaddyWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	caddy, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer caddy.Close()
	say := func(text string) {
		if _, err := caddy.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	say(at(1, "/1") + at(2, "/2") + at(3, "/3")[:30])
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if got := everything(t, path); got != "" {
		t.Errorf("清掉之後還有 %s", got)
	}
	say(at(3, "/3")[30:] + at(4, "/4"))
	if got := everything(t, path); got != "/3 /4" {
		t.Errorf("之後寫的得到 %s", got)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "\x00") {
		t.Error("中間不能有一段空的")
	}
}

// 正在壓縮的要等壓完再改，不然壓好的那個還是原本的內容。
func TestRemoveWaitsForCompression(t *testing.T) {
	settleEvery = 20 * time.Millisecond
	defer func() { settleEvery = time.Millisecond }()
	path := filepath.Join(t.TempDir(), "access.log")
	write(t, path, at(1, "/a")+at(2, "/b"))
	old := roll(t, path, 3, false)
	write(t, path, at(4, "/c"))
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(60 * time.Millisecond)
		compress(t, old)
	}()
	remove(t, path, Filter{Search: "/a"})
	<-done
	if got := everything(t, path); got != "/b /c" {
		t.Errorf("剩下 %s", got)
	}
}

func TestRemoveDropsBlankOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	write(t, path, at(1, "/a1"))
	remove(t, path, Filter{Search: "/a"}) // 抹成空白，還留在目前的檔案
	old := roll(t, path, 2, true)
	write(t, path, at(3, "/b1"))
	remove(t, path, Filter{Search: "/a"})
	if _, err := os.Stat(old + ".gz"); !os.IsNotExist(err) {
		t.Errorf("整個都空白的舊檔不用留著：%v", err)
	}
}
