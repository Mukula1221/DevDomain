package mailbox

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func open(t *testing.T, dir string) *Box {
	t.Helper()
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func add(t *testing.T, b *Box, raw string, to ...string) Letter {
	t.Helper()
	l, err := b.Add("bounce@shop.test", to, strings.NewReader(raw), 100)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func hello(subject string) string {
	return "From: shop <no-reply@shop.test>\r\nTo: amy@shop.test\r\nSubject: " + subject + "\r\n\r\nYour code is 4721.\r\n"
}

func ids(list []Letter) (out []int) {
	for _, l := range list {
		out = append(out, l.ID)
	}
	return out
}

func TestKeepsMailAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	raw := hello("歡迎")
	first := add(t, b, raw, "amy@shop.test", "hidden@shop.test")
	add(t, b, hello("two"), "amy@shop.test")
	if first.ID != 1 || first.Subject != "歡迎" || first.Sender != "bounce@shop.test" || first.From != "shop <no-reply@shop.test>" || !slices.Equal(first.To, []string{"amy@shop.test", "hidden@shop.test"}) || first.Size != int64(len(raw)) || first.Read {
		t.Errorf("得到 %+v", first)
	}
	if err := b.MarkRead(1); err != nil {
		t.Fatal(err)
	}

	b = open(t, dir)
	if got := b.List(); !slices.Equal(ids(got), []int{2, 1}) || !got[1].Read || got[0].Read || got[1].To[1] != "hidden@shop.test" {
		t.Errorf("得到 %+v", got)
	}
	if unread, total := b.Count(); unread != 1 || total != 2 {
		t.Errorf("得到 %d %d", unread, total)
	}
	f, err := b.Raw(1)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got, _ := io.ReadAll(f); string(got) != raw {
		t.Errorf("要跟收到的一模一樣：%q", got)
	}
}

// 全部刪除之後接著編，不會重複。指令打 12 的時候，不能跑出另一封。
func TestNumbersAreNeverReused(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	for range 3 {
		add(t, b, hello("x"), "a@b.c")
	}
	if err := b.Delete(2); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(2); !errors.Is(err, ErrGone) {
		t.Errorf("已經刪掉的要說，得到 %v", err)
	}
	if err := b.Clear(); err != nil || len(b.List()) != 0 {
		t.Errorf("得到 %v %v", b.List(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.eml")); len(left) != 0 {
		t.Errorf("檔案沒有刪掉：%v", left)
	}
	b = open(t, dir)
	if l := add(t, b, hello("x"), "a@b.c"); l.ID != 4 {
		t.Errorf("得到 %d", l.ID)
	}
	for _, err := range []error{b.MarkRead(1), first(b.Message(1)), second(b.Raw(1))} {
		if !errors.Is(err, ErrGone) {
			t.Errorf("得到 %v", err)
		}
	}
}

func first(_ Letter, _ Message, err error) error { return err }
func second(_ *os.File, err error) error         { return err }

func TestKeepsOnlyTheNewest(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	for i := range 5 {
		if _, err := b.Add("", []string{"a@b.c"}, strings.NewReader(hello(fmt.Sprint(i))), 3); err != nil {
			t.Fatal(err)
		}
	}
	if got := ids(b.List()); !slices.Equal(got, []int{5, 4, 3}) {
		t.Errorf("得到 %v", got)
	}
	if err := b.Trim(0); err != nil || len(b.List()) != 3 {
		t.Errorf("不刪除時一封都不能少：%v %v", ids(b.List()), err)
	}
	if err := b.Trim(1); err != nil || !slices.Equal(ids(b.List()), []int{5}) {
		t.Errorf("改小之後馬上照新的：%v %v", ids(b.List()), err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.eml")); len(left) != 1 {
		t.Errorf("得到 %v", left)
	}
}

// 記錄壞掉、存到一半當掉，信都還在。
func TestRecovers(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	add(t, b, hello("one"), "amy@shop.test")
	add(t, b, hello("two"), "amy@shop.test")
	index := filepath.Join(dir, "index.json")
	old, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	add(t, b, hello("three"), "amy@shop.test")

	if err := os.WriteFile(index, old, 0o600); err != nil { // 信存好了，還沒記下來就當掉
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, ".tmp-123"), []byte("half"), 0o600)
	b = open(t, dir)
	if got := b.List(); !slices.Equal(ids(got), []int{3, 2, 1}) || got[0].Subject != "three" || got[0].To[0] != "amy@shop.test" {
		t.Errorf("得到 %+v", got)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(left) != 0 {
		t.Errorf("收到一半的要清掉：%v", left)
	}

	os.WriteFile(index, []byte("{"), 0o600)
	b = open(t, dir)
	if got := b.List(); !slices.Equal(ids(got), []int{3, 2, 1}) || add(t, b, hello("x"), "a@b.c").ID != 4 {
		t.Errorf("得到 %+v", got)
	}

	os.Remove(filepath.Join(dir, "2.eml")) // 使用者自己刪掉檔案
	b = open(t, dir)
	if got := ids(b.List()); !slices.Equal(got, []int{4, 3, 1}) {
		t.Errorf("得到 %v", got)
	}
}

// 刪不掉的檔案（例如正在下載）之後要再刪一次，不能重開就跑回來。
func TestDeletedMailDoesNotComeBack(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	add(t, b, hello("one"), "a@b.c")
	add(t, b, hello("two"), "a@b.c")
	if err := b.Delete(1); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "1.eml"), []byte(hello("one")), 0o600) // 假裝沒有刪掉
	b = open(t, dir)
	if got := ids(b.List()); !slices.Equal(got, []int{2}) {
		t.Errorf("得到 %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "1.eml")); err == nil {
		t.Error("要再刪一次")
	}
}

func TestFind(t *testing.T) {
	b := open(t, t.TempDir())
	add(t, b, hello("Welcome"), "amy@shop.test")
	add(t, b, hello("=?UTF-8?B?6YeN6Kit5a+G56K8?="), "Bob@shop.test")
	add(t, b, "Subject: long\r\n\r\n"+strings.Repeat("filler ", 200)+"needle-in-the-body", "amy@shop.test")
	add(t, b, "Subject: page\r\nContent-Type: text/html\r\n\r\n<p>Hello <b>wor</b>ld</p><a href=\"https://shop.localhost/reset?t=9\">x</a>", "carol@shop.test")
	for q, want := range map[string][]int{
		"welcome": {1}, "重設": {2}, "bob@": {2}, "4721": {2, 1}, "needle": {3}, "hello world": {4}, "reset?t=9": {4}, "nothing like this": nil, "": {4, 3, 2, 1},
		"shop.test welcome": {1}, // 每個字都要有，順序不管
	} {
		list, err := b.Find(q)
		if got := ids(list); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q 得到 %v %v，要的是 %v", q, got, err, want)
		}
	}
}

func TestReadsOneMail(t *testing.T) {
	b := open(t, t.TempDir())
	l := add(t, b, crlf(welcome), "amy@shop.test")
	got, m, err := b.Message(l.ID)
	if err != nil || got.ID != l.ID || !m.HTML || len(m.Parts) != 3 {
		t.Errorf("得到 %+v %+v %v", got, m, err)
	}
	page, charset, err := b.HTML(l.ID)
	if err != nil || charset != "utf-8" || !bytes.Contains(page, []byte("點這裡")) {
		t.Errorf("得到 %q %v", charset, err)
	}
	var out bytes.Buffer
	err = b.Part(l.ID, 4, func(name, kind string, body io.Reader) error {
		fmt.Fprintf(&out, "%s %s ", name, kind)
		_, err := io.Copy(&out, body)
		return err
	})
	if err != nil || out.String() != "發票.pdf application/pdf %PDF-1.4\n" {
		t.Errorf("得到 %q %v", out.String(), err)
	}
	if err := b.Part(l.ID, 99, nil); !errors.Is(err, ErrNoPart) {
		t.Errorf("得到 %v", err)
	}
}

func TestInterruptedMailIsNotKept(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	broken := io.MultiReader(strings.NewReader("Subject: x\r\n"), errReader{})
	if _, err := b.Add("", nil, broken, 10); err == nil || len(b.List()) != 0 {
		t.Errorf("沒有收完的不能留著：%v %v", err, b.List())
	}
	if all, _ := os.ReadDir(dir); len(all) != 0 {
		t.Errorf("暫存檔沒有清掉：%v", all)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestManyAtOnce(t *testing.T) {
	dir := t.TempDir()
	b := open(t, dir)
	var wait sync.WaitGroup
	for i := range 40 {
		wait.Go(func() {
			if _, err := b.Add("", []string{"a@b.c"}, strings.NewReader(hello(fmt.Sprint(i))), 20); err != nil {
				t.Error(err)
			}
			b.Find("code")
			b.List()
		})
	}
	wait.Wait()
	list := b.List()
	if len(list) != 20 || list[0].ID != 40 || list[19].ID != 21 {
		t.Errorf("得到 %v", ids(list))
	}
	if again := open(t, dir).List(); !slices.Equal(ids(again), ids(list)) {
		t.Errorf("得到 %v", ids(again))
	}
}
