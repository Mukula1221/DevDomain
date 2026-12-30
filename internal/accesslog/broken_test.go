package accesslog

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 電腦突然斷電時，剛壓縮好的舊檔可能是空的，或只有一半
func spoil(t *testing.T, old string, how func(b []byte) []byte) {
	t.Helper()
	b, err := os.ReadFile(old + ".gz")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old+".gz", how(b), 0o600); err != nil {
		t.Fatal(err)
	}
}

var broken = map[string]func(b []byte) []byte{
	"空的":     func([]byte) []byte { return nil },
	"不是壓縮檔":  func([]byte) []byte { return []byte("壞掉了") },
	"檢查碼不對":  func(b []byte) []byte { b[len(b)-8] ^= 0xff; return b },
	"後面一半不見": func(b []byte) []byte { return b[:len(b)/2] },
}

func quiet(t *testing.T) *bytes.Buffer {
	t.Helper()
	var said bytes.Buffer
	old := log.Writer()
	log.SetOutput(&said)
	t.Cleanup(func() { log.SetOutput(old) })
	return &said
}

func TestBrokenOldFile(t *testing.T) {
	for name, how := range broken {
		t.Run(name, func(t *testing.T) {
			said := quiet(t)
			path := filepath.Join(t.TempDir(), "access.log")
			write(t, path, at(1, "/a1"))
			roll(t, path, 2, true)
			var many strings.Builder
			for i := range 3000 { // 夠多，切一半時前面的還讀得到
				many.WriteString(at(3, "/x"+strconv.Itoa(i*7919%100_000)))
			}
			write(t, path, many.String())
			bad := roll(t, path, 4, true)
			spoil(t, bad, how)
			write(t, path, at(5, "/a3")+at(6, "/b3"))

			list := func() string {
				page, err := Requests(path, here, "", Filter{Search: "3"}, 0)
				if err != nil {
					t.Fatalf("其他的還是要看得到：%v", err)
				}
				return uris(page.Entries)
			}
			if got := list(); !strings.HasSuffix(got, "/a3 /b3") {
				t.Errorf("得到 %s", got)
			}
			first := ""
			if err := Each(path, here, time.Time{}, func(r Request) error {
				if first == "" {
					first = r.URI
				}
				return nil
			}); err != nil || first != "/a1" {
				t.Errorf("匯出也要跳過壞的：%q %v", first, err)
			}
			r := &reader{t: t, path: path}
			r.more()
			write(t, path, at(7, "/c3"))
			r.want("/c3")
			if n := strings.Count(said.String(), filepath.Base(bad)); n != 1 {
				t.Errorf("要說是哪個檔案，而且每秒讀一次不能一直說，說了 %d 次：%s", n, said)
			}

			remove(t, path, Filter{Search: "/a"})
			if got := list(); strings.Contains(got, "/a") || !strings.HasSuffix(got, "/b3 /c3") {
				t.Errorf("清除一部分：剩下 %s", got)
			}
			if err := Clear(path); err != nil {
				t.Fatal(err)
			}
			if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "access-*")); len(left) != 0 || everything(t, path) != "" {
				t.Errorf("全部清除之後壞的也不能留著：%v", left)
			}
		})
	}
}

// 讀不出任何一筆的檔案，清除一部分時分不出裡面有什麼，不能刪
func TestRemoveKeepsUnreadable(t *testing.T) {
	quiet(t)
	path := filepath.Join(t.TempDir(), "access.log")
	write(t, path, at(1, "/a1"))
	bad := roll(t, path, 2, true)
	spoil(t, bad, broken["不是壓縮檔"])
	write(t, path, at(3, "/a3"))
	remove(t, path, Filter{Search: "/a"})
	if _, err := os.Stat(bad + ".gz"); err != nil {
		t.Error(err)
	}
}

func TestUnreadableIsStillAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	if err := os.Mkdir(path, 0o700); err != nil { // 打得開，但是讀不出來
		t.Fatal(err)
	}
	if _, err := Requests(path, here, "", Filter{}, 0); err == nil {
		t.Error("不是檔案內容壞掉的錯誤要說出來")
	}
}
