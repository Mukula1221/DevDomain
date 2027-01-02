package accesslog

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// at 是某個時間點的一行。
func at(second int, uri string) string {
	return fmt.Sprintf(`{"ts":%d.5,"request":{"method":"GET","host":"shop.localhost","uri":%q},"duration":0.01,"size":1,"status":200}`+"\n", 1798235000+second, uri)
}

// reader 接著上次的位置一直讀，跟統計一樣。
type reader struct {
	t    *testing.T
	path string
	mark Mark
}

func (r *reader) more() string {
	r.t.Helper()
	var got []Request
	next, err := Follow(r.path, here, r.mark, func(x Request) { got = append(got, x) })
	if err != nil {
		r.t.Fatal(err)
	}
	r.mark = next
	return uris(got)
}

func (r *reader) want(text string) {
	r.t.Helper()
	if got := r.more(); got != text {
		r.t.Errorf("得到 %q，要的是 %q", got, text)
	}
}

// roll 跟 Caddy 一樣，把目前的檔案換成舊檔。zip 是已經壓縮好了。
func roll(t *testing.T, path string, second int, zip bool) string {
	t.Helper()
	old := strings.TrimSuffix(path, ".log") + time.Unix(1798235000+int64(second), 0).UTC().Format("-2006-01-02T15-04-05.000") + "-size.log"
	if err := os.Rename(path, old); err != nil {
		t.Fatal(err)
	}
	if zip {
		compress(t, old)
	}
	return old
}

func compress(t *testing.T, old string) {
	t.Helper()
	b, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	if _, err := z.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(z.Close(), os.WriteFile(old+".gz", out.Bytes(), 0o600), os.Remove(old)); err != nil {
		t.Fatal(err)
	}
}

func TestFollowAcrossFiles(t *testing.T) {
	for _, zip := range []bool{false, true} {
		t.Run(fmt.Sprintf("壓縮=%v", zip), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "access.log")
			r := &reader{t: t, path: path}
			r.want("") // 還沒有任何記錄
			write(t, path, at(1, "/1")+"壞掉的一行\n"+at(2, "/2"))
			r.want("/1 /2")
			r.want("")
			half := at(3, "/3")
			write(t, path, half[:30])
			r.want("") // 還沒寫完的不能算
			write(t, path, half[30:]+at(4, "/4"))
			roll(t, path, 5, zip)
			write(t, path, at(6, "/6"))
			r.want("/3 /4 /6") // 換檔之前還沒讀到的也要讀
			write(t, path, at(7, "/7"))
			roll(t, path, 8, zip)
			write(t, path, at(9, "/9"))
			roll(t, path, 10, zip)
			write(t, path, at(11, "/11"))
			r.want("/7 /9 /11") // 停了很久，換過兩次
			r.want("")
		})
	}
}

// 同時結束的兩筆，寫進去的順序可能跟時間差一點點，不能因為這樣就漏掉或重複算。
func TestFollowOutOfOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	r := &reader{t: t, path: path}
	write(t, path, at(5, "/5")+at(4, "/4"))
	r.want("/5 /4")
	r.want("")
	write(t, path, at(3, "/3"))
	r.want("/3")
	old := roll(t, path, 6, false)
	write(t, path, "") // 剛換的新檔，還沒有人連
	r.want("")
	compress(t, old)
	write(t, path, at(2, "/2"))
	r.want("/2")
	r.want("")
}

// 重開之後從存起來的位置接著讀，不能重複算。
func TestFollowStartsWithOldFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	write(t, path, at(1, "/1"))
	roll(t, path, 2, true)
	write(t, path, at(3, "/3"))
	roll(t, path, 4, false)
	write(t, path, at(5, "/5"))
	first := &reader{t: t, path: path}
	first.want("/1 /3 /5")
	again := &reader{t: t, path: path, mark: first.mark}
	again.want("")
}

func TestFollowAfterClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	r := &reader{t: t, path: path}
	write(t, path, at(1, "/1")+at(2, "/2"))
	r.want("/1 /2")
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	r.want("")
	// 清空之後又寫到跟原本一樣長，不能當成是接著寫的
	write(t, path, at(3, "/3")+at(4, "/4")+at(5, "/5"))
	r.want("/3 /4 /5")

	// 清空的時候剛好也換了檔，舊檔已經不在
	write(t, path, at(6, "/6"))
	if err := os.Remove(roll(t, path, 7, false)); err != nil {
		t.Fatal(err)
	}
	write(t, path, at(8, "/8"))
	r.want("/8")
}

// 舊檔壓縮到一半時，原本的檔案還在，讀原本的就好，不能算兩次。
func TestFollowWhileCompressing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	r := &reader{t: t, path: path}
	write(t, path, at(1, "/1"))
	r.want("/1")
	write(t, path, at(2, "/2"))
	old := roll(t, path, 3, false)
	write(t, old+".gz", "壓到一半")
	write(t, path, at(4, "/4"))
	r.want("/2 /4")
}

func TestEachSince(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	write(t, path, at(1, "/1")+at(2, "/2"))
	roll(t, path, 3, true)
	write(t, path, at(4, "/4"))
	roll(t, path, 5, false)
	write(t, path, at(6, "/6")+at(7, "/7"))
	each := func(since time.Time, stop string) string {
		var got []Request
		if err := Each(path, here, since, func(r Request) error {
			got = append(got, r)
			if r.URI == stop {
				return errStop
			}
			return nil
		}); err != nil && !errors.Is(err, errStop) {
			t.Fatal(err)
		}
		return uris(got)
	}
	if got := each(time.Time{}, ""); got != "/1 /2 /4 /6 /7" {
		t.Errorf("全部是 %s", got)
	}
	if got := each(time.Unix(1798235002, 0), ""); got != "/2 /4 /6 /7" {
		t.Errorf("從第 2 秒開始是 %s", got)
	}
	if got := each(time.Time{}, "/4"); got != "/1 /2 /4" {
		t.Errorf("說不要了就停：%s", got)
	}
}

var errStop = errors.New("停")

func TestClearRemovesOldFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	write(t, path, at(1, "/1"))
	roll(t, path, 2, true)
	write(t, path, at(3, "/3"))
	roll(t, path, 4, false)
	write(t, path, at(5, "/5"))
	write(t, filepath.Join(dir, "caddy.log"), "別的記錄\n")
	write(t, filepath.Join(dir, "access-notes.txt"), "不是換下來的\n")
	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	(&reader{t: t, path: path}).want("")
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	for i, name := range left {
		left[i] = filepath.Base(name)
	}
	if got := strings.Join(left, " "); got != "access-notes.txt access.log caddy.log" {
		t.Errorf("剩下 %s", got)
	}
}

// 有壓縮過的舊檔時，讀完也要剛好是全部。
func TestMeter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	for i := range 3 {
		if err := os.WriteFile(path, []byte(strings.Repeat(at(i, "/page"), 2000)), 0o600); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			roll(t, path, i, i == 1)
		}
	}
	var m Meter
	seen, last := 0, int64(0)
	if err := m.Each(path, here, time.Time{}, func(Request) error {
		done, total := m.At()
		if done < last || done > total || total == 0 {
			t.Errorf("讀到 %d，共 %d", done, total)
		}
		last = done
		seen++
		return nil
	}); err != nil || seen != 6000 {
		t.Fatalf("讀到 %d 筆 %v", seen, err)
	}
	if done, total := m.At(); done != total || total == 0 {
		t.Errorf("讀完是 %d，共 %d", done, total)
	}
}

// 畫面每秒接著讀一次。每次都從頭看的話，記錄檔越大越慢。
func TestFollowReadsOnlyTheEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log")
	var all strings.Builder
	const count = 20_000
	for i := range count {
		all.WriteString(at(i, "/a"))
	}
	if err := os.WriteFile(path, []byte(all.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	mark, err := Follow(path, here, Mark{}, func(Request) {})
	if err != nil {
		t.Fatal(err)
	}
	if !holds(path, mark) {
		t.Fatal("找不到上次讀到的位置")
	}
	if n := testing.AllocsPerRun(1, func() { holds(path, mark) }); n > count {
		t.Errorf("接著讀一次配置了 %.0f 次記憶體，是從頭讀的", n)
	}
}
