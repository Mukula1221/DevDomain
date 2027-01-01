package journal

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const ask, reply = First, First + 1

// roomy 是測試裡不會碰到的上限。
var roomy = Limits{File: 1 << 30, Hold: 24 * time.Hour, Sync: 20 * time.Millisecond, Wait: 5 * time.Second}

func id(n int) (out ID) {
	binary.BigEndian.PutUint64(out[8:], uint64(n))
	return out
}

func interrupted(state []byte, _ time.Time, kept func(Kind) (int, int64)) []byte {
	if n, size := kept(ask); n > 1 || size > 10 {
		return fmt.Appendf(nil, "cut:%s %d %d", state, n, size)
	}
	return append([]byte("cut:"), state...)
}

func open(t *testing.T, dir string, l Limits, change ...func(*Journal)) *Journal {
	t.Helper()
	j := prepare(Options{Dir: dir, Limits: l, Interrupted: interrupted, Report: func(err error) { t.Error(err) }})
	for _, c := range change {
		c(j)
	}
	j.start()
	t.Cleanup(func() { j.Close() })
	<-j.loaded
	return j
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// add 寫完整的一筆。
func add(t *testing.T, j *Journal, n int, body string) {
	t.Helper()
	i, err := j.Begin(id(n), fmt.Appendf(nil, "begin %d", n))
	must(t, err)
	must(t, i.Add(ask, []byte(body)))
	must(t, i.Seal(time.Now(), fmt.Appendf(nil, "end %d", n)))
}

func states(j *Journal) (out []string) {
	for e := range j.Newest(time.Time{}) {
		out = append(out, string(e.State))
	}
	return out
}

func text(parts [][]byte, err error) string {
	if err != nil {
		return "錯誤：" + err.Error()
	}
	return string(bytes.Join(parts, nil))
}

func body(t *testing.T, j *Journal, n int, kind Kind) string {
	t.Helper()
	e, ok := j.Find(id(n), time.Time{})
	if !ok {
		t.Fatalf("找不到 %d", n)
	}
	return text(e.Read(kind))
}

func files(t *testing.T, dir, ext string) (out []string) {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(dir, "*"+ext))
	must(t, err)
	for _, p := range all {
		out = append(out, filepath.Base(p))
	}
	return out
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 1000 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等不到：%s", what)
}

func TestWriteAndReadBack(t *testing.T) {
	dir := t.TempDir()
	j := open(t, dir, roomy)
	if len(files(t, dir, "*")) != 0 {
		t.Error("還沒有東西要寫時，不用開檔案")
	}
	i, err := j.Begin(id(1), []byte("begin"))
	must(t, err)
	must(t, i.Add(ask, []byte("two ")))
	must(t, i.Add(reply, []byte("yes")))
	must(t, i.Add(ask, []byte("apples")))
	must(t, i.State([]byte("answered")))
	if got := text(i.Read(ask)); got != "two apples" {
		t.Errorf("進行中的也要讀得到，得到 %q", got)
	}
	if _, ok := j.Find(id(1), time.Time{}); ok || len(states(j)) != 0 {
		t.Error("還沒結束的不在清單裡")
	}
	at := time.Now().Truncate(time.Microsecond)
	must(t, i.Seal(at, []byte("done")))
	must(t, i.Add(reply, []byte("late")))
	e, ok := j.Find(id(1), time.Time{})
	if !ok || string(e.State) != "done" || !e.At.Equal(at) || e.ID != id(1) || text(e.Read(ask)) != "two apples" || text(e.Read(reply)) != "yes" {
		t.Errorf("得到 %+v", e)
	}
	add(t, j, 2, "second")
	if got := states(j); !slices.Equal(got, []string{"end 2", "done"}) {
		t.Errorf("新的在前面，得到 %v", got)
	}
	if n, size := j.Usage(); n != 2 || size <= 0 {
		t.Errorf("得到 %d 筆 %d", n, size)
	}
}

// 訊息太多時只留最後幾則。
func TestReplaceDropsTheOldest(t *testing.T) {
	j := open(t, t.TempDir(), roomy)
	i, err := j.Begin(id(1), nil)
	must(t, err)
	for n := range 5 {
		must(t, i.Replace(reply, fmt.Append(nil, n), max(0, min(1, n-1))))
	}
	must(t, i.Seal(time.Now(), nil))
	if got := body(t, j, 1, reply); got != "34" {
		t.Errorf("得到 %q", got)
	}
}

func TestManyTogether(t *testing.T) {
	l := roomy
	l.File = 200_000 // 一邊寫一邊換檔案
	dir := t.TempDir()
	j := open(t, dir, l)
	var wait sync.WaitGroup
	for w := range 20 {
		wait.Go(func() {
			for k := range 50 {
				n := w*1000 + k
				i, err := j.Begin(id(n), []byte("x"))
				if err != nil {
					t.Error(err)
					return
				}
				for part := range 3 {
					if err := i.Add(ask, fmt.Appendf(nil, "%d.%d ", n, part)); err != nil {
						t.Error(err)
					}
				}
				i.Read(ask)
				if err := i.Seal(time.Now(), fmt.Appendf(nil, "%d", n)); err != nil {
					t.Error(err)
				}
				j.Find(id(n), time.Now())
			}
		})
	}
	wait.Wait()
	check := func(j *Journal) {
		t.Helper()
		if n := len(states(j)); n != 1000 {
			t.Errorf("得到 %d 筆", n)
		}
		for _, n := range []int{0, 49, 7_013, 19_049} {
			if got, want := body(t, j, n, ask), fmt.Sprintf("%d.0 %d.1 %d.2 ", n, n, n); got != want {
				t.Errorf("得到 %q，要的是 %q", got, want)
			}
		}
	}
	check(j)
	must(t, j.Close())
	if n := len(files(t, dir, ".log")); n < 2 || n != len(files(t, dir, ".idx")) {
		t.Errorf("每個檔案都要有索引：%v", files(t, dir, "*"))
	}
	check(open(t, dir, l))
}

// 太大時換下一個檔案。還沒結束的搬過去，舊檔案刪掉之後還讀得到。
func TestNextFile(t *testing.T) {
	l := roomy
	l.File = 10_000
	dir := t.TempDir()
	j := open(t, dir, l)
	i, err := j.Begin(id(1), []byte("socket"))
	must(t, err)
	must(t, i.Add(ask, []byte("hello ")))
	for n := range 10 {
		add(t, j, 100+n, strings.Repeat("x", 3000))
	}
	must(t, i.Add(ask, []byte("world")))
	all := files(t, dir, ".log")
	if len(all) < 3 {
		t.Fatalf("要換檔案，只有 %v", all)
	}
	for _, name := range all {
		if info, _ := os.Stat(filepath.Join(dir, name)); info.Size() > l.File {
			t.Errorf("%s 有 %d，超過上限", name, info.Size())
		}
	}
	for _, name := range all[:len(all)-1] {
		must(t, os.Remove(filepath.Join(dir, name)))
	}
	if got := text(i.Read(ask)); got != "hello world" {
		t.Errorf("得到 %q", got)
	}
	must(t, i.Seal(time.Now(), []byte("end")))
	if got := body(t, j, 1, ask); got != "hello world" {
		t.Errorf("得到 %q", got)
	}
}

// 一筆就比一個檔案還大時，也要寫得完，不能一直換檔案。
func TestBiggerThanOneFile(t *testing.T) {
	l := roomy
	l.File = 2000
	dir := t.TempDir()
	j := open(t, dir, l)
	i, err := j.Begin(id(1), nil)
	must(t, err)
	for range 50 {
		must(t, i.Add(ask, bytes.Repeat([]byte("y"), 500)))
	}
	must(t, i.Seal(time.Now(), nil))
	if got := len(body(t, j, 1, ask)); got != 25_000 {
		t.Errorf("得到 %d", got)
	}
	if n := j.next; n > 60 {
		t.Errorf("換了 %d 次檔案", n)
	}
}

func TestReopen(t *testing.T) {
	dir := t.TempDir()
	j := open(t, dir, roomy)
	add(t, j, 1, "one")
	must(t, j.Close())
	j = open(t, dir, roomy)
	add(t, j, 2, "two")
	if got := states(j); !slices.Equal(got, []string{"end 2", "end 1"}) || body(t, j, 1, ask) != "one" || body(t, j, 2, ask) != "two" {
		t.Errorf("得到 %v", got)
	}
	var old []string
	for e := range j.Oldest(time.Time{}) {
		old = append(old, string(e.State))
	}
	if !slices.Equal(old, []string{"end 1", "end 2"}) {
		t.Errorf("得到 %v", old)
	}
	if len(files(t, dir, ".log")) != 2 {
		t.Errorf("每次打開都用新的檔案：%v", files(t, dir, "*"))
	}
}

// crash 是沒有正常關掉：不寫索引，也不補結束。
func crash(j *Journal) {
	j.mu.Lock()
	j.err = errors.New("測試：當掉")
	j.mu.Unlock()
	j.Close()
}

func TestInterrupted(t *testing.T) {
	dir := t.TempDir()
	j := open(t, dir, roomy)
	add(t, j, 1, "one")
	i, err := j.Begin(id(2), []byte("begin"))
	must(t, err)
	must(t, i.Add(ask, []byte("half")))
	must(t, i.State([]byte("answered")))
	crash(j)
	for range 2 { // 第二次打開時已經補好了，不能再補一次
		j = open(t, dir, roomy)
		if got := states(j); !slices.Equal(got, []string{"cut:answered", "end 1"}) || body(t, j, 2, ask) != "half" {
			t.Errorf("得到 %v", got)
		}
		must(t, j.Close())
	}
}

// 換了檔案才當掉的，只能補一次。索引還沒寫好的舊檔案裡也有它的前半段。
func TestInterruptedAfterNextFile(t *testing.T) {
	l := roomy
	l.File = 5000
	dir := t.TempDir()
	j := open(t, dir, l)
	i, err := j.Begin(id(1), []byte("socket"))
	must(t, err)
	must(t, i.Add(ask, []byte("hello")))
	for n := range 4 {
		add(t, j, 100+n, strings.Repeat("x", 2000))
	}
	crash(j)
	for _, name := range files(t, dir, ".idx") {
		must(t, os.Remove(filepath.Join(dir, name)))
	}
	j = open(t, dir, l)
	got := states(j)
	if n := len(slices.DeleteFunc(slices.Clone(got), func(s string) bool { return s != "cut:socket" })); n != 1 || len(got) != 5 || body(t, j, 1, ask) != "hello" {
		t.Errorf("得到 %v", got)
	}
}

// 檔案壞掉時，只少掉壞掉的地方和同一個檔案後面的。
func TestDamage(t *testing.T) {
	for name, damage := range map[string]func(b []byte) []byte{
		"最後一段切掉一半":  func(b []byte) []byte { return b[:len(b)-10] },
		"後面都是 0":    func(b []byte) []byte { clear(b[len(b)-30:]); return append(b, make([]byte, 5000)...) },
		"改了一個 byte": func(b []byte) []byte { b[len(b)-5] ^= 1; return b },
		"長度大得離譜":    func(b []byte) []byte { return append(b, 0xff, 0xff, 0xff, 0xff, 1, 2, 3, 4, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			j := open(t, dir, roomy)
			add(t, j, 1, "one")
			add(t, j, 2, "two")
			crash(j)
			path := filepath.Join(dir, files(t, dir, ".log")[0])
			b, err := os.ReadFile(path)
			must(t, err)
			must(t, os.WriteFile(path, damage(b), 0o600))
			j = open(t, dir, roomy)
			got := states(j)
			if len(got) != 2 || got[1] != "end 1" || body(t, j, 1, ask) != "one" || body(t, j, 2, ask) != "two" {
				t.Errorf("得到 %v", got)
			}
			if want := name == "長度大得離譜"; (got[0] == "end 2") != want {
				t.Errorf("得到 %q", got[0])
			}
		})
	}
}

func TestIndexIsRebuilt(t *testing.T) {
	for name, damage := range map[string]func(path string) error{
		"不見了": os.Remove,
		"空的":  func(p string) error { return os.Truncate(p, 0) },
		"少一半": func(p string) error { return os.Truncate(p, 60) },
		"是別的檔案的": func(p string) error {
			b, err := os.ReadFile(p)
			b[8]++
			return errors.Join(err, os.WriteFile(p, b, 0o600))
		},
		"看不懂的舊格式": func(p string) error {
			b, err := os.ReadFile(p)
			b[0]++
			return errors.Join(err, os.WriteFile(p, b, 0o600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			j := open(t, dir, roomy)
			for n := range 300 {
				add(t, j, n, fmt.Sprint(n))
			}
			must(t, j.Close())
			path := filepath.Join(dir, files(t, dir, ".idx")[0])
			before, err := os.ReadFile(path)
			must(t, err)
			must(t, damage(path))
			j = open(t, dir, roomy)
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Errorf("要重新做出一樣的：%v", err)
			}
			if len(states(j)) != 300 || body(t, j, 0, ask) != "0" || body(t, j, 299, ask) != "299" {
				t.Error("讀到的不一樣")
			}
			if _, ok := j.Find(id(300), time.Time{}); ok {
				t.Error("沒有這一筆")
			}
		})
	}
}

// 找的時候知道大概是什麼時候，就不用每個檔案都看。
func TestFindNear(t *testing.T) {
	dir := t.TempDir()
	j := open(t, dir, roomy)
	add(t, j, 1, "one")
	must(t, j.Close())
	j = open(t, dir, roomy)
	if _, ok := j.Find(id(1), time.Now()); !ok {
		t.Error("時間差不多的要找得到")
	}
	if _, ok := j.Find(id(1), time.Now().Add(-time.Hour)); ok {
		t.Error("時間差很多的不用找")
	}
}

func TestOldFilesAreRemoved(t *testing.T) {
	dir := t.TempDir()
	j := open(t, dir, roomy)
	add(t, j, 1, "one")
	must(t, j.Close())
	l := roomy
	l.Hold = time.Hour
	j = open(t, dir, l)
	add(t, j, 2, "two")
	before := j.Generation()
	j.tidy(time.Now().Add(30 * time.Minute)) // 還沒過期，但是放了 1/14 的時間，要換檔案
	if got := states(j); len(got) != 2 {
		t.Errorf("還沒過期，得到 %v", got)
	}
	add(t, j, 3, "three")
	if n := len(files(t, dir, ".log")); n != 3 {
		t.Errorf("得到 %v", files(t, dir, "*"))
	}
	if j.Generation() != before {
		t.Error("沒有少掉東西")
	}
	l.Hold = 0
	j.SetLimits(l)
	j.tidy(time.Now().Add(1000 * time.Hour))
	if got := states(j); len(got) != 3 {
		t.Errorf("選了不刪除，得到 %v", got)
	}
	l.Hold = time.Hour
	j.SetLimits(l)
	j.tidy(time.Now().Add(2 * time.Hour))
	if got := states(j); len(got) != 0 || j.Generation() == before {
		t.Errorf("過期了，得到 %v", got)
	}
	until(t, "檔案刪掉", func() bool { return len(files(t, dir, "*")) == 0 })
}

func TestTotal(t *testing.T) {
	dir := t.TempDir()
	l := roomy
	l.Total = 100_000
	j := open(t, dir, l)
	for n := range 100 {
		add(t, j, n, strings.Repeat("x", 3000))
		if _, size := j.Usage(); size > l.Total {
			t.Fatalf("第 %d 筆之後用了 %d", n, size)
		}
	}
	got := states(j)
	if got[0] != "end 99" || len(got) < 20 || len(got) > 33 {
		t.Errorf("還有 %d 筆，最新的是 %s", len(got), got[0])
	}
}

// 選了不刪除時，滿了就停下來，原本的一筆都不能少。
func TestFullWithoutRemoving(t *testing.T) {
	l := roomy
	l.Total, l.Hold = 50_000, 0
	said := make(chan error, 10)
	j := open(t, t.TempDir(), l, func(j *Journal) { j.o.Failed = func(err error) { said <- err } })
	running, err := j.Begin(id(5000), nil) // 換檔案時會搬過去，也會佔空間
	must(t, err)
	must(t, running.Add(ask, make([]byte, 10_000)))
	wrote := 0
	for n := range 100 {
		i, err := j.Begin(id(n), nil)
		if err == nil {
			err = errors.Join(i.Add(ask, make([]byte, 3000)), i.Seal(time.Now(), nil))
		}
		if err != nil {
			if !errors.Is(err, ErrFull) {
				t.Errorf("得到 %v", err)
			}
			break
		}
		wrote++
	}
	until(t, "說滿了", func() bool { return len(said) == 1 })
	if err := <-said; !errors.Is(err, ErrFull) {
		t.Errorf("得到 %v", err)
	}
	if got := len(states(j)); got != wrote || wrote < 4 || wrote > 17 {
		t.Errorf("寫了 %d 筆，剩下 %d 筆", wrote, got)
	}
	l.Total = 0
	j.SetLimits(l)
	j.Resume()
	add(t, j, 1000, "more")
	if got := len(states(j)); got != wrote+1 || len(said) != 0 {
		t.Errorf("改成不限之後要能繼續，得到 %d 筆", got)
	}
}

func contains(t *testing.T, dir, text string) bool {
	t.Helper()
	for _, name := range files(t, dir, "*") {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) { // 剛好刪掉
			continue
		}
		must(t, err)
		if bytes.Contains(b, []byte(text)) {
			return true
		}
	}
	return false
}

func TestRemoveSome(t *testing.T) {
	dir := t.TempDir()
	l := roomy
	l.File = 20_000
	j := open(t, dir, l)
	running, err := j.Begin(id(1), []byte("socket"))
	must(t, err)
	must(t, running.Add(ask, []byte("still here")))
	for n := range 40 {
		word := "keep"
		if n%4 == 0 {
			word = "secret"
		}
		add(t, j, 100+n, strings.Repeat(word, 500))
	}
	before := j.Generation()
	stop := make(chan struct{})
	var wait sync.WaitGroup
	wait.Go(func() { // 一邊清一邊還在寫和讀
		for n := 1000; ; n++ {
			select {
			case <-stop:
				return
			default:
				add(t, j, n, "new")
				for e := range j.Newest(time.Time{}) {
					if got := text(e.Read(ask)); got == "" {
						t.Errorf("讀到一半壞掉：%s %q", e.State, got)
					}
				}
			}
		}
	})
	n, err := j.Remove(func(e *Entry) bool { return strings.HasPrefix(text(e.Read(ask)), "secret") })
	close(stop)
	wait.Wait()
	if err != nil || n != 10 {
		t.Errorf("清掉 %d 筆，%v", n, err)
	}
	until(t, "舊的檔案刪掉", func() bool { return !contains(t, dir, "secret") })
	if j.Generation() == before {
		t.Error("少了東西要看得出來")
	}
	for n := range 40 {
		e, ok := j.Find(id(100+n), time.Time{})
		if ok != (n%4 != 0) || (ok && text(e.Read(ask)) != strings.Repeat("keep", 500)) {
			t.Errorf("第 %d 筆得到 %v", n, ok)
		}
	}
	must(t, running.Seal(time.Now(), []byte("socket end")))
	total := len(states(j))
	must(t, j.Close())
	j = open(t, dir, l)
	if len(states(j)) != total || body(t, j, 1, ask) != "still here" {
		t.Errorf("重開之後得到 %d 筆，要有 %d 筆", len(states(j)), total)
	}
}

func TestClear(t *testing.T) {
	dir := t.TempDir()
	j := open(t, dir, roomy)
	add(t, j, 1, "secret one")
	i, err := j.Begin(id(2), nil)
	must(t, err)
	must(t, i.Add(ask, []byte("secret two")))
	i.Drop()
	must(t, j.Clear())
	must(t, i.Add(ask, []byte("secret late")))
	must(t, i.Seal(time.Now(), nil))
	if n, size := j.Usage(); n != 0 || size != 0 || len(states(j)) != 0 {
		t.Errorf("還有 %d 筆 %d", n, size)
	}
	until(t, "檔案刪掉", func() bool { return !contains(t, dir, "secret") })
	add(t, j, 3, "three")
	if got := states(j); !slices.Equal(got, []string{"end 3"}) {
		t.Errorf("得到 %v", got)
	}
}

// 還沒結束的會在好幾個檔案裡各有一份，清掉時每一份都要拿掉。別的內容不能少。
func TestRemoveLeavesNoCopies(t *testing.T) {
	l := roomy
	l.File = 8000
	match := func(e *Entry) bool { return string(e.State) == "secret end" }
	for name, c := range map[string]struct {
		more   int // 之後再寫幾筆，讓它換幾次檔案
		finish func(j *Journal, i *Item) error
		keep   int
	}{
		"結束之後清掉": {10, func(j *Journal, i *Item) error {
			return errors.Join(i.Seal(time.Now(), []byte("secret end")), third(j.Remove(match)))
		}, 10},
		"還沒結束就不要了":    {10, func(j *Journal, i *Item) error { i.Drop(); return third(j.Remove(match)) }, 10},
		"沒有換過檔案":      {1, func(j *Journal, i *Item) error { i.Drop(); return third(j.Remove(match)) }, 1},
		"全部清掉":        {10, func(j *Journal, i *Item) error { i.Drop(); return j.Clear() }, 0},
		"剛換檔案還沒寫別的":   {2, func(j *Journal, i *Item) error { j.do(&op{roll: true}); i.Drop(); return j.Clear() }, 0},
		"重開之後才清掉":     {10, nil, 10},
		"重開之後才清掉，正常關": {10, nil, 10},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			j := open(t, dir, l)
			i, err := j.Begin(id(1), []byte("secret state"))
			must(t, err)
			must(t, i.Add(ask, []byte("secret words")))
			for n := range c.more {
				add(t, j, 100+n, strings.Repeat("x", 3000))
			}
			if c.finish != nil {
				must(t, c.finish(j, i))
			} else {
				if name == "重開之後才清掉" {
					crash(j)
				} else {
					must(t, i.Seal(time.Now(), []byte("secret state")))
					must(t, j.Close())
				}
				j = open(t, dir, l)
				must(t, third(j.Remove(func(e *Entry) bool { return strings.Contains(string(e.State), "secret state") })))
			}
			until(t, "檔案裡都沒有", func() bool { return !contains(t, dir, "secret") })
			if got := states(j); len(got) != c.keep {
				t.Errorf("別的要留著，得到 %v", got)
			}
			for n := range c.keep {
				if got := body(t, j, 100+n, ask); len(got) != 3000 {
					t.Errorf("第 %d 筆得到 %d", n, len(got))
				}
			}
		})
	}
}

func third(_ int, err error) error { return err }

// 清到一半當掉：新的還沒寫好就用舊的，新的寫好了就用新的。
func TestRemoveWasInterrupted(t *testing.T) {
	dir := t.TempDir()
	j := open(t, dir, roomy)
	add(t, j, 1, "one")
	add(t, j, 2, "two")
	must(t, j.Close())
	old := filepath.Join(dir, files(t, dir, ".log")[0])
	log, err := os.ReadFile(old)
	must(t, err)
	index, err := os.ReadFile(strings.TrimSuffix(old, ".log") + ".idx")
	must(t, err)

	half := strings.TrimSuffix(old, ".log") + "-1.log"
	must(t, os.WriteFile(half, log[:len(log)/2], 0o600))
	j = open(t, dir, roomy)
	if got := states(j); len(got) != 2 {
		t.Errorf("新的還沒寫好，得到 %v", got)
	}
	if _, err := os.Stat(half); !errors.Is(err, os.ErrNotExist) {
		t.Error("寫到一半的要刪掉")
	}

	if _, err := j.Remove(func(e *Entry) bool { return string(e.State) == "end 1" }); err != nil {
		t.Fatal(err)
	}
	must(t, j.Close())
	must(t, os.WriteFile(old, log, 0o600)) // 舊的還沒刪掉
	must(t, os.WriteFile(strings.TrimSuffix(old, ".log")+".idx", index, 0o600))
	j = open(t, dir, roomy)
	if got := states(j); !slices.Equal(got, []string{"end 2"}) {
		t.Errorf("清掉的不能再出現，得到 %v", got)
	}
}

// failing 讓寫檔照 how 出錯，heal 之後恢復。
func failing(t *testing.T, how func(j *Journal, bad *atomic.Bool)) (j *Journal, bad *atomic.Bool, said chan error) {
	l := roomy
	l.Wait, l.Sync = 200*time.Millisecond, 10*time.Millisecond
	bad, said = &atomic.Bool{}, make(chan error, 10)
	j = open(t, t.TempDir(), l, func(j *Journal) {
		how(j, bad)
		j.o.Failed = func(err error) { said <- err }
	})
	return j, bad, said
}

func TestCannotWrite(t *testing.T) {
	stuck := make(chan struct{})
	for name, c := range map[string]struct {
		how  func(j *Journal, bad *atomic.Bool)
		want error
	}{
		"磁碟滿了": {func(j *Journal, bad *atomic.Bool) {
			j.write = func(f *os.File, b []byte) (int, error) {
				if bad.Load() {
					n, _ := f.Write(b[:len(b)/2]) // 真的滿的時候會先寫進去一部分
					return n, syscall.ENOSPC
				}
				return f.Write(b)
			}
		}, syscall.ENOSPC},
		"卡住": {func(j *Journal, bad *atomic.Bool) {
			j.write = func(f *os.File, b []byte) (int, error) {
				if bad.Load() {
					<-stuck
				}
				return f.Write(b)
			}
		}, ErrSlow},
		"存不進磁碟": {func(j *Journal, bad *atomic.Bool) {
			j.sync = func(f *os.File) error {
				if bad.Load() {
					return syscall.EIO
				}
				return f.Sync()
			}
		}, syscall.EIO},
	} {
		t.Run(name, func(t *testing.T) {
			j, bad, said := failing(t, c.how)
			add(t, j, 1, "one")
			running, err := j.Begin(id(2), []byte("running"))
			must(t, err)
			must(t, running.Add(ask, []byte("before")))
			bad.Store(true)
			running.Add(ask, []byte("after"))
			if err := <-said; !errors.Is(err, c.want) {
				t.Errorf("得到 %v", err)
			}
			began := time.Now()
			if _, err := j.Begin(id(3), nil); !errors.Is(err, c.want) {
				t.Errorf("之後的馬上說寫不進去，得到 %v", err)
			}
			if err := running.Add(ask, nil); err == nil || time.Since(began) > 100*time.Millisecond {
				t.Errorf("不能再等，得到 %v，花 %v", err, time.Since(began))
			}
			if got := states(j); !slices.Equal(got, []string{"end 1"}) || body(t, j, 1, ask) != "one" {
				t.Errorf("之前的還要看得到，得到 %v", got)
			}
			bad.Store(false)
			if name == "卡住" {
				close(stuck)
			}
			j.Resume()
			until(t, "恢復", func() bool { _, err := j.Begin(id(4), nil); return err == nil })
			add(t, j, 5, "five")
			if got := states(j); !slices.Equal(got, []string{"end 5", "end 1"}) || len(said) != 0 {
				t.Errorf("得到 %v", got)
			}
			if err := running.Add(ask, []byte("x")); err == nil {
				t.Error("停掉之前的那一筆已經斷了，不能接著寫")
			}
			must(t, j.Close())
			again := open(t, j.o.Dir, roomy)
			if got := states(again); !slices.Contains(got, "end 1") || !slices.Contains(got, "end 5") || !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "cut:running") }) {
				t.Errorf("重開之後得到 %v", got)
			}
		})
	}
}

// 真的把程式強制結束。說寫好的，一筆都不能少。
func TestKilled(t *testing.T) {
	if dir := os.Getenv("JOURNAL_CHILD"); dir != "" {
		child(dir)
	}
	l := roomy
	l.File = 300_000
	total := 0
	for round := range 10 {
		dir := t.TempDir()
		c := exec.Command(os.Args[0], "-test.run=^TestKilled$")
		c.Env = append(os.Environ(), "JOURNAL_CHILD="+dir)
		out, err := c.StdoutPipe()
		must(t, err)
		must(t, c.Start())
		time.AfterFunc(time.Duration(40+round*7)*time.Millisecond, func() { c.Process.Kill() })
		var told []int
		for s := bufio.NewScanner(out); s.Scan(); {
			var n int
			if _, err := fmt.Sscanf(s.Text(), "wrote %d.", &n); err == nil {
				told = append(told, n)
			}
		}
		c.Wait()
		j := open(t, dir, l)
		found := map[ID]string{}
		for e := range j.Newest(time.Time{}) {
			found[e.ID] = text(e.Read(ask))
		}
		for _, n := range told {
			if got := found[id(n)]; got != strings.Repeat(fmt.Sprint(n, " "), 100) {
				t.Fatalf("第 %d 筆得到 %.40q", n, got)
			}
		}
		j.Close()
		total += len(told)
	}
	if total < 1000 {
		t.Errorf("只寫了 %d 筆，測不出來", total)
	}
}

func child(dir string) {
	l := roomy
	l.File = 300_000
	j := Open(Options{Dir: dir, Limits: l, Interrupted: interrupted, Report: func(err error) { panic(err) }})
	var mu sync.Mutex
	for w := range 10 {
		go func() {
			for n := w * 1_000_000; ; n++ {
				i, err := j.Begin(id(n), nil)
				if err == nil {
					err = errors.Join(i.Add(ask, []byte(strings.Repeat(fmt.Sprint(n, " "), 100))), i.Seal(time.Now(), nil))
				}
				if err != nil {
					panic(err)
				}
				mu.Lock()
				fmt.Printf("wrote %d.\n", n)
				mu.Unlock()
			}
		}()
	}
	select {}
}
