package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 安裝套件時印了很多，前面的已經丟掉了，也要分得出哪裡開始是 server 印的。
func TestTailSkipsWhatCameBefore(t *testing.T) {
	l, err := create(t.TempDir(), "main", Limits{Runs: 5, Size: 2000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer l.finish("") // Windows 不能刪還開著的檔案
	for i := range 100 {
		l.print(fmt.Sprintf("installing %d of 100 packages\n", i))
	}
	l.note("在 web 執行 npm run dev")
	l.started()
	if got := l.tail(5); len(got) != 0 {
		t.Errorf("server 還沒印東西，得到 %q", got)
	}
	l.print("ready\n")
	if got := l.tail(5); !slices.Equal(got, []string{"ready"}) {
		t.Errorf("得到 %q", got)
	}
}

func TestCleaner(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"\x1b[32m✓\x1b[0m 好了\r\n", "✓ 好了\n"},
		{"\x1b]0;標題\x07開始\x1b]8;;http://a\x1b\\連結", "開始連結"},
		{"10%\r20%\r\n完成", "10%\n20%\n完成"},
		{"a\x1b(Bb\x00c\td\be", "abc\tde"},
		{"\x1b[?25l\x1b[2J\x1b[1;31m紅\x1b[39m", "紅"},
	} {
		var whole cleaner
		if got := string(whole.clean([]byte(c.in))); got != c.want {
			t.Errorf("%q 得到 %q，要的是 %q", c.in, got, c.want)
		}
		var piece cleaner
		var got strings.Builder
		for i := range []byte(c.in) {
			got.Write(piece.clean([]byte(c.in)[i : i+1]))
		}
		if got.String() != c.want {
			t.Errorf("一次送一個 byte：%q 得到 %q", c.in, got.String())
		}
	}
}

func TestLogLimit(t *testing.T) {
	dir := t.TempDir()
	l, err := create(dir, "main", Limits{Runs: 5, Size: 2000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	at := int64(0)
	for i := range 400 {
		fmt.Fprintf(l, "第 %03d 行\n", i)
		if i%7 == 0 { // 邊寫邊讀，跟畫面一樣
			c := l.read(at, 1<<20)
			if at != 0 && c.From != at {
				t.Fatalf("第 %d 行：接著 %d 讀，得到從 %d 開始", i, at, c.From)
			}
			seen.WriteString(c.Text)
			at = c.Next
		}
		if info, err := os.Stat(l.path); err != nil || info.Size() > 2000 {
			t.Fatalf("檔案有 %d bytes，超過上限：%v", info.Size(), err)
		}
	}
	seen.WriteString(l.read(at, 1<<20).Text)
	for i := range 400 {
		if want := fmt.Sprintf("第 %03d 行\n", i); strings.Count(seen.String(), want) != 1 {
			t.Fatalf("%q 出現 %d 次", want, strings.Count(seen.String(), want))
		}
	}
	all := l.read(0, 1<<20)
	if !strings.HasSuffix(all.Text, "第 399 行\n") || !strings.HasPrefix(all.Text, "第 ") || all.From == 0 {
		t.Errorf("要留下後面的，而且從完整的一行開始：%d %.40q", all.From, all.Text)
	}
	// 只要最後一段時，也從完整的一行開始
	if c := l.read(0, 50); len(c.Text) > 50 || !strings.HasPrefix(c.Text, "第 ") || c.Next != all.Next {
		t.Errorf("最後一段不對：%q", c.Text)
	}
	// 位置對不上時重新給，不能給錯的內容
	if c := l.read(all.Next+100, 1<<20); c.From != all.From {
		t.Errorf("得到從 %d 開始", c.From)
	}
	l.finish("")
	if _, err := l.Write([]byte("還有")); err == nil {
		t.Error("結束之後不能再寫")
	}
}

func TestCutsBetweenCharacters(t *testing.T) {
	l, err := create(t.TempDir(), "main", Limits{Runs: 1, Size: 1 << 20}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer l.finish("")
	word := []byte("好")
	l.Write(word[:2])
	first := l.read(0, 100)
	l.Write(word[2:])
	if second := l.read(first.Next, 100); first.Text+second.Text != "好" || strings.ContainsRune(first.Text, '\ufffd') {
		t.Errorf("一個字分兩次寫，得到 %q %q", first.Text, second.Text)
	}
}

func TestKeepAllRuns(t *testing.T) {
	dir := t.TempDir()
	add := func(keep int) int {
		l, err := create(dir, "main", Limits{Runs: keep, Size: 1000}, nil)
		if err != nil {
			t.Fatal(err)
		}
		l.finish("")
		return len(Runs(dir))
	}
	for i := range 12 {
		if got := add(0); got != i+1 {
			t.Fatalf("第 %d 次之後剩 %d 個", i+1, got)
		}
	}
	if got := add(3); got != 3 {
		t.Errorf("改回數字之後剩 %d 個", got)
	}
}

func TestKeepRuns(t *testing.T) {
	dir := t.TempDir()
	limit := Limits{Runs: 2, Size: 1000}
	first, err := create(dir, "main", limit, nil)
	if err != nil {
		t.Fatal(err)
	}
	busy := func(path string) bool { return path == first.path } // 還在跑的
	for _, copy := range []string{"fix-cart", "main", "pay"} {
		l, err := create(dir, copy, limit, busy)
		if err != nil {
			t.Fatal(err)
		}
		l.finish("")
	}
	runs := Runs(dir)
	var names []string
	for _, r := range runs {
		names = append(names, r.Copy)
		if r.Started.IsZero() {
			t.Errorf("沒有時間：%+v", r)
		}
	}
	if got := strings.Join(names, " "); got != "pay main" {
		t.Errorf("得到 %s，要最新的在前面，而且只留兩次加上還在跑的", got)
	}
	if _, err := os.Stat(first.path); err != nil {
		t.Error("還在跑的不能刪")
	}
	first.finish("")
	if len(Runs(filepath.Join(dir, "nope"))) != 0 {
		t.Error("沒有資料夾時是空的")
	}
}
