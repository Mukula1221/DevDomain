// Package mailbox 存收到的信，也解開信的內容。
package mailbox

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// Letter 是清單上的一封信。
type Letter struct {
	ID      int       `json:"id"`
	At      time.Time `json:"at"`
	From    string    `json:"from"` // 信裡寫的寄件人
	Subject string    `json:"subject"`
	Preview string    `json:"preview"` // 內容的開頭
	Sender  string    `json:"sender"`  // 寄信的時候說的寄件人，跟信裡寫的可以不一樣
	To      []string  `json:"to"`      // 真的寄給誰，密件副本也在裡面
	Size    int64     `json:"size"`
	Files   int       `json:"files"`
	Read    bool      `json:"read"`
}

var (
	ErrGone   = lang.T("這封信已刪除")
	ErrNoPart = lang.T("信件中沒有這個內容")
)

// Box 是一個資料夾的信。一封一個檔案，內容跟收到的一模一樣。其他的記在 index.json。
type Box struct {
	dir string

	mu      sync.Mutex
	next    int
	letters []Letter // 舊的在前面
	stale   []int    // 還沒刪掉的檔案。Windows 上正在讀的檔案刪不掉
	changes int
	found   found
}

// index 是存在 index.json 裡的。
type index struct {
	Next    int      `json:"next"`
	Letters []Letter `json:"letters"`
}

// Open 讀出之前收到的信。
func Open(dir string) (*Box, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	b := &Box{dir: dir, next: 1}
	x, known, err := b.load()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	here := map[int]bool{}
	for _, f := range files {
		if strings.HasPrefix(f.Name(), ".tmp-") { // 上次收到一半
			os.Remove(filepath.Join(dir, f.Name()))
			continue
		}
		id, err := strconv.Atoi(strings.TrimSuffix(f.Name(), ".eml"))
		if err != nil || f.Name() != strconv.Itoa(id)+".eml" {
			continue
		}
		here[id] = true
		if known && id < x.Next {
			if !slices.ContainsFunc(x.Letters, func(l Letter) bool { return l.ID == id }) {
				b.stale = append(b.stale, id) // 上次刪不掉的
			}
			continue
		}
		l, err := b.recover(id)
		if err != nil {
			return nil, err
		}
		x.Letters = append(x.Letters, l)
	}
	b.letters = slices.DeleteFunc(x.Letters, func(l Letter) bool { return !here[l.ID] })
	slices.SortFunc(b.letters, func(a, c Letter) int { return a.ID - c.ID })
	b.next = max(b.next, x.Next)
	if n := len(b.letters); n > 0 {
		b.next = max(b.next, b.letters[n-1].ID+1)
	}
	b.sweep()
	return b, nil
}

func (b *Box) load() (x index, known bool, err error) {
	raw, err := os.ReadFile(b.indexFile())
	if errors.Is(err, fs.ErrNotExist) {
		return x, false, nil
	}
	if err != nil {
		return x, false, err
	}
	if json.Unmarshal(raw, &x) != nil {
		return index{}, false, nil // 壞掉的話從信件的檔案重新整理
	}
	return x, true, nil
}

// recover 整理一封沒有記錄的信。真的寄給誰已經不知道了，用信裡寫的。
func (b *Box) recover(id int) (Letter, error) {
	f, err := os.Open(b.file(id))
	if err != nil {
		return Letter{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Letter{}, err
	}
	l, err := summarize(f)
	l.ID, l.Size, l.At = id, info.Size(), info.ModTime()
	return l, err
}

func (b *Box) indexFile() string  { return filepath.Join(b.dir, "index.json") }
func (b *Box) file(id int) string { return filepath.Join(b.dir, strconv.Itoa(id)+".eml") }

// save 存下記錄，順便把留太多的刪掉。要先拿到鎖。
func (b *Box) save(keep int) error {
	if extra := len(b.letters) - keep; keep > 0 && extra > 0 {
		for _, l := range b.letters[:extra] {
			b.stale = append(b.stale, l.ID)
		}
		b.letters = slices.Delete(b.letters, 0, extra)
	}
	b.changes++
	raw, err := json.Marshal(index{b.next, b.letters})
	if err == nil {
		err = filesys.WriteFile(b.indexFile(), raw, 0o600)
	}
	if err != nil {
		return err
	}
	b.sweep()
	return nil
}

// sweep 刪掉檔案。這次刪不掉的，下次再試。
func (b *Box) sweep() {
	b.stale = slices.DeleteFunc(b.stale, func(id int) bool {
		err := os.Remove(b.file(id))
		return err == nil || errors.Is(err, fs.ErrNotExist)
	})
}

// Add 收下一封信，超過 keep 封就刪掉最舊的。0 是不限。
func (b *Box) Add(sender string, to []string, body io.Reader, keep int) (Letter, error) {
	tmp, err := os.CreateTemp(b.dir, ".tmp-*")
	if err != nil {
		return Letter{}, err
	}
	defer os.Remove(tmp.Name()) // 已經改名的話，刪不到也沒關係
	defer tmp.Close()
	size, err := io.Copy(tmp, body)
	if err != nil {
		return Letter{}, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return Letter{}, err
	}
	l, err := summarize(tmp)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return Letter{}, err
	}
	l.At, l.Size, l.Sender = time.Now(), size, sender
	if len(to) > 0 {
		l.To = to
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	l.ID = b.next
	if err := os.Rename(tmp.Name(), b.file(l.ID)); err != nil {
		return Letter{}, err
	}
	b.next++
	b.letters = append(b.letters, l)
	return l, b.save(keep)
}

// Trim 只留最新的 keep 封，0 是不限。
func (b *Box) Trim(keep int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if keep == 0 || len(b.letters) <= keep {
		return nil
	}
	return b.save(keep)
}

// List 是全部的信，新的在前面。
func (b *Box) List() []Letter {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := slices.Clone(b.letters)
	slices.Reverse(out)
	return out
}

// Count 是有幾封沒讀過、總共幾封。
func (b *Box) Count() (unread, total int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range b.letters {
		if !l.Read {
			unread++
		}
	}
	return unread, len(b.letters)
}

func (b *Box) at(id int) int {
	return slices.IndexFunc(b.letters, func(l Letter) bool { return l.ID == id })
}

func (b *Box) MarkRead(id int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.at(id)
	if i < 0 {
		return ErrGone
	}
	if b.letters[i].Read {
		return nil
	}
	b.letters[i].Read = true
	return b.save(0)
}

func (b *Box) Delete(id int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.at(id)
	if i < 0 {
		return ErrGone
	}
	b.letters = slices.Delete(b.letters, i, i+1)
	b.stale = append(b.stale, id)
	return b.save(0)
}

// Clear 刪掉全部的信。
func (b *Box) Clear() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range b.letters {
		b.stale = append(b.stale, l.ID)
	}
	b.letters = nil
	b.sweep() // 磁碟全滿時，先刪掉才寫得進去
	return b.save(0)
}

// Raw 打開原始的內容，用完要關掉。
func (b *Box) Raw(id int) (*os.File, error) {
	b.mu.Lock()
	known := b.at(id) >= 0
	b.mu.Unlock()
	if !known {
		return nil, ErrGone
	}
	f, err := os.Open(b.file(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrGone
	}
	return f, err
}

// Message 是解開的一封信。
func (b *Box) Message(id int) (Letter, Message, error) {
	f, err := b.Raw(id)
	if err != nil {
		return Letter{}, Message{}, err
	}
	defer f.Close()
	m, err := read(f)
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.at(id)
	if i < 0 {
		return Letter{}, Message{}, ErrGone
	}
	return b.letters[i], m, err
}

// HTML 是網頁格式的內容，信裡附的圖片已經放進去了。charset 是空白的話，看不出是哪一種編碼。
func (b *Box) HTML(id int) (page []byte, charset string, err error) {
	f, err := b.Raw(id)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	return html(f)
}

// Part 把第 n 個附件交給 use。
func (b *Box) Part(id, n int, use func(name, kind string, body io.Reader) error) error {
	f, err := b.Raw(id)
	if err != nil {
		return err
	}
	defer f.Close()
	return part(f, n, use)
}

// found 是上次搜尋的結果。畫面每隔幾秒問一次，信沒有變就不用再找一次。
type found struct {
	words   string
	changes int
	ids     map[int]bool
}

// Find 找出每個字都有的信，新的在前面。大小寫不管。
func (b *Box) Find(text string) ([]Letter, error) {
	wanted := strings.Fields(strings.ToLower(text))
	list := b.List()
	if len(wanted) == 0 {
		return list, nil
	}
	key := strings.Join(wanted, " ")
	b.mu.Lock()
	last, changes := b.found, b.changes
	b.mu.Unlock()
	if last.words != key || last.changes != changes {
		last = found{key, changes, map[int]bool{}}
		for _, l := range list {
			ok, err := b.has(l, wanted)
			if err != nil {
				return nil, err
			}
			last.ids[l.ID] = ok
		}
		b.mu.Lock()
		b.found = last
		b.mu.Unlock()
	}
	return slices.DeleteFunc(list, func(l Letter) bool { return !last.ids[l.ID] }), nil
}

func (b *Box) has(l Letter, wanted []string) (bool, error) {
	left := without(wanted, l.Subject, l.From, l.Sender, strings.Join(l.To, " "), l.Preview)
	if len(left) == 0 {
		return true, nil
	}
	f, err := b.Raw(l.ID)
	if errors.Is(err, ErrGone) { // 剛好被刪掉
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	text, err := words(f)
	return len(without(left, text)) == 0, err
}

// without 拿掉 texts 裡找得到的字。
func without(wanted []string, texts ...string) []string {
	all := strings.ToLower(strings.Join(texts, "\n"))
	return slices.DeleteFunc(slices.Clone(wanted), func(w string) bool { return strings.Contains(all, w) })
}
