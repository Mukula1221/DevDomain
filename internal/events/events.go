// Package events 記下發生過的事，例如伺服器啟動、自己停掉、改設定。
// container 和使用者的電腦各存各的，管理程式再合起來看。
package events

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/mask"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// 發生哪一種事，畫面用它選圖示。
const (
	Started   = "start"
	Ready     = "ready"
	Restarted = "restart"
	Stopped   = "stop"
	Crashed   = "crash" // 自己停掉
	Failed    = "fail"  // 沒有啟動成功
	Switched  = "switch"
	Added     = "add"
	Changed   = "change"
	Removed   = "remove"
	Paused    = "pause"
	Resumed   = "resume"
	Settings  = "settings"
	Restored  = "restore" // 還原、匯入、全部重設
	Caddy     = "caddy"
	App       = "app" // DevDomain 自己啟動和停止
	Cleared   = "clear"
	Shared    = "share" // 開始和停止分享給手機看
	Down      = "down"  // 目標壞掉
	Up        = "up"
	Alert     = "alert" // 通知送不出去
	Disk      = "disk"  // 磁碟快滿了
)

// 是誰做的。
const (
	Self    = "" // DevDomain 自己
	Web     = "web"
	Command = "command"
	Tray    = "tray"
	Visit   = "visit"   // 有人打開網址
	Outside = "outside" // 不是從 DevDomain 做的，例如 Visual Studio

	tool = "ai:"
)

// AI 是哪一個 AI 工具做的。
func AI(name string) string { return tool + name }

// Who 是怎麼稱呼做的人。DevDomain 自己做的是空白。
func Who(by string) *lang.Text {
	switch by {
	case Web:
		return lang.T("網頁")
	case Command:
		return lang.T("指令")
	case Tray:
		return lang.T("系統匣圖示")
	case Visit:
		return lang.T("開啟網址")
	case Outside:
		return lang.T("其他地方")
	}
	return lang.Raw(strings.TrimPrefix(by, tool))
}

type byKey struct{}

// With 記住接下來的事是誰做的。
func With(ctx context.Context, by string) context.Context { return context.WithValue(ctx, byKey{}, by) }

func By(ctx context.Context) string {
	by, _ := ctx.Value(byKey{}).(string) // 沒說就是 DevDomain 自己
	return by
}

// Event 是一件事。Project 和 Site 是跟哪個專案、哪個網域或哪一筆 port 轉送有關，畫面點了會打開。
type Event struct {
	N       int64
	At      time.Time
	Kind    string
	Say     *lang.Text
	By      string
	Bad     bool // 需要注意的
	Project string
	Site    string
	Server  string // 哪個 server 失敗了，用 path 找
	Run     string // 失敗的是哪一次啟動，看得到那一次的 log。還沒執行就失敗的是空白
	Crate   string // 哪個 container，寫法是 docker-shop-db
}

// stored 是檔案裡的一行。留著原文和內容，換語言才看得懂。
type stored struct {
	N       int64      `json:"n"`
	At      time.Time  `json:"at"`
	Kind    string     `json:"kind"`
	Say     lang.Saved `json:"say"`
	By      string     `json:"by,omitempty"`
	Bad     bool       `json:"bad,omitempty"`
	Project string     `json:"project,omitempty"`
	Site    string     `json:"site,omitempty"`
	Server  string     `json:"server,omitempty"`
	Run     string     `json:"run,omitempty"`
	Crate   string     `json:"crate,omitempty"`
}

// Entry 是已經換成某一種語言的，給畫面、指令和匯出用。
type Entry struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Text    string    `json:"text"`
	By      string    `json:"by,omitempty"`
	Bad     bool      `json:"bad,omitempty"`
	Project string    `json:"project,omitempty"`
	Site    string    `json:"site,omitempty"`
	Server  string    `json:"server,omitempty"`
	Run     string    `json:"run,omitempty"`
	Crate   string    `json:"crate,omitempty"`
}

// Said 是換成某一種語言的。
func (e Event) Said(c lang.Code) Entry {
	return Entry{e.At, e.Kind, e.Say.In(c), e.By, e.Bad, e.Project, e.Site, e.Server, e.Run, e.Crate}
}

// Filter 是只要哪些事件。沒寫的就不限制。
type Filter struct {
	Since, Until    time.Time
	Bad             bool   // 只要需要注意的
	Search          string // 不分大小寫，找內容和誰做的
	Projects, Sites []string
}

// Match 的 c 是 e 用哪一種語言寫的。
func (f Filter) Match(e Entry, c lang.Code) bool {
	return !e.At.Before(f.Since) && (f.Until.IsZero() || e.At.Before(f.Until)) && (e.Bad || !f.Bad) &&
		(len(f.Projects)+len(f.Sites) == 0 || (e.Project != "" && slices.Contains(f.Projects, e.Project)) || (e.Site != "" && slices.Contains(f.Sites, e.Site))) &&
		(f.Search == "" || strings.Contains(strings.ToLower(e.Text+" "+Who(e.By).In(c)), strings.ToLower(f.Search)))
}

// Limits 是最多留多少。
type Limits struct {
	Size int64 // 一個檔案最大幾個 byte
	Keep int   // 舊檔案留幾份，0 是不刪除
}

// Log 把事件存成檔案，一行一個 JSON。
type Log struct {
	path   string
	shared bool
	limits func() Limits
	now    func() time.Time
	mu     sync.Mutex
}

// Open 的 shared 是別的程式也會寫同一個檔案，例如 container 裡的指令。limits 跟著設定變，每次要用的時候才問。
func Open(path string, shared bool, limits func() Limits) *Log {
	return &Log{path: path, shared: shared, limits: limits, now: time.Now}
}

func (l *Log) lock() (unlock func(), err error) {
	l.mu.Lock()
	if !l.shared {
		return l.mu.Unlock, nil
	}
	release, err := filesys.Lock(l.path + ".lock")
	if err != nil {
		l.mu.Unlock()
		return nil, err
	}
	return func() { release(); l.mu.Unlock() }, nil
}

// old 是第幾份舊檔案，1 是最新的，0 是還在寫的。
func (l *Log) old(i int) string {
	if i == 0 {
		return l.path
	}
	return fmt.Sprintf("%s-%d.jsonl", strings.TrimSuffix(l.path, ".jsonl"), i)
}

// Add 記一件事。時間沒寫就是現在。
func (l *Log) Add(e Event) error {
	unlock, err := l.lock()
	if err != nil {
		return err
	}
	defer unlock()
	last, err := l.newest()
	if err != nil {
		return err
	}
	return l.add(e, last)
}

// add 的 last 是上一筆的編號。
func (l *Log) add(e Event, last int64) error {
	now := l.now()
	if e.At.IsZero() {
		e.At = now
	}
	// 用時間當編號，清掉之後也接得下去。同時發生的，或電腦的時間往回調過，就接在上一筆後面
	n := max(now.UnixMicro(), last+1)
	if said := e.Say.String(); mask.Text(said) != said {
		e.Say = lang.T("{what}", mask.Text(said)) // 有要遮的就不能留著原本的內容，也就換不了語言
	}
	b, err := json.Marshal(stored{n, e.At, e.Kind, lang.Saved{Text: e.Say}, e.By, e.Bad, e.Project, e.Site, e.Server, e.Run, e.Crate})
	if err != nil {
		return err
	}
	if err := l.roll(int64(len(b) + 1)); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := closeLine(f); err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

// closeLine 上一次寫到一半就當掉時，先換行，不然新的這筆也會壞掉。
func closeLine(f *os.File) error {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, info.Size()-1); err != nil || last[0] == '\n' {
		return err
	}
	_, err = f.Write([]byte{'\n'})
	return err
}

// roll 再寫 more 個 byte 會太大時，換一個新的檔案。
func (l *Log) roll(more int64) error {
	info, err := os.Stat(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	limits := l.limits()
	if err != nil || info.Size() == 0 || info.Size()+more <= limits.Size {
		return err
	}
	last := limits.Keep - 1
	if limits.Keep == 0 {
		last = l.olds()
	}
	for i := limits.Keep; i > 0; i++ { // 最舊的，還有改小保留份數之後多出來的
		if err := os.Remove(l.old(i)); errors.Is(err, fs.ErrNotExist) && i > limits.Keep {
			break
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for i := last; i >= 1; i-- {
		if err := os.Rename(l.old(i), l.old(i+1)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Rename(l.path, l.old(1))
}

// olds 是有幾個舊檔案。
func (l *Log) olds() int {
	for i := 1; ; i++ {
		if _, err := os.Stat(l.old(i)); err != nil {
			return i - 1
		}
	}
}

// newest 是最後一筆的編號，沒有是 0。
func (l *Log) newest() (int64, error) {
	list, err := l.collect(0, 1)
	if err != nil || len(list) == 0 {
		return 0, err
	}
	return list[len(list)-1].N, nil
}

// Read 讀編號比 after 大的，舊的在前面。超過 limit 筆時留新的。oldest 是留舊的，要一段一段讀完全部時用。
func (l *Log) Read(after int64, limit int, oldest bool) ([]Event, error) {
	unlock, err := l.lock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // 還沒寫過
	}
	if err != nil {
		return nil, err
	}
	defer unlock()
	if oldest {
		return l.forward(after, limit)
	}
	list, err := l.collect(after, limit)
	return list[max(0, len(list)-limit):], err
}

// forward 從讀過的地方往後找 limit 筆。舊檔案很多時，一段一段讀也不用每次都從最新的找回來。
func (l *Log) forward(after int64, limit int) (out []Event, err error) {
	from := 0
	for last := l.olds(); from < last && beginsWith(l.old(from)) > after; from++ { // 從讀過的那個檔案開始
	}
	for i := from; i >= 0 && len(out) < limit; i-- {
		list, _, err := newer(l.old(i), after)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		out = append(out, list...)
	}
	return out[:min(len(out), limit)], nil
}

// beginsWith 是檔案裡第一筆的編號。讀不出來時當成很新，再往前找。
func beginsWith(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return math.MaxInt64
	}
	defer f.Close()
	b := make([]byte, tail)
	n, _ := io.ReadFull(f, b)
	if list := parse(b[:n]); len(list) > 0 {
		return list[0].N
	}
	return math.MaxInt64
}

// collect 從新的檔案往回找，直到找到讀過的，或已經有 enough 筆。
func (l *Log) collect(after int64, enough int) ([]Event, error) {
	var out []Event
	for i := 0; ; i++ {
		list, more, err := newer(l.old(i), after)
		if errors.Is(err, fs.ErrNotExist) {
			if i > 0 {
				return out, nil
			}
			continue // 剛換檔，還沒有新的
		}
		if err != nil {
			return nil, err
		}
		out = append(list, out...)
		if !more || len(out) >= enough {
			return out, nil
		}
	}
}

// tail 是先看檔案最後多長。每秒問一次的時候，新的通常都在這裡面。
const tail = 32 << 10

// newer 讀一個檔案裡編號比 after 大的。more 是更舊的檔案裡可能還有。
func newer(path string, after int64) (list []Event, more bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	for _, from := range []int64{max(0, info.Size()-tail), 0} {
		if _, err := f.Seek(from, io.SeekStart); err != nil {
			return nil, false, err
		}
		b, err := io.ReadAll(f)
		if err != nil {
			return nil, false, err
		}
		if from > 0 {
			_, b, _ = bytes.Cut(b, []byte{'\n'}) // 第一行不完整
		}
		list = parse(b)
		if from == 0 || (len(list) > 0 && list[0].N <= after) {
			break
		}
	}
	more = len(list) == 0 || list[0].N > after
	return slices.DeleteFunc(list, func(e Event) bool { return e.N <= after }), more, nil
}

func parse(b []byte) (out []Event) {
	for line := range bytes.Lines(b) {
		var s stored
		if !bytes.HasSuffix(line, []byte{'\n'}) || json.Unmarshal(line, &s) != nil || s.Say.Text == nil {
			continue // 還沒寫完，或壞掉了
		}
		out = append(out, Event{s.N, s.At, s.Kind, s.Say.Text, s.By, s.Bad, s.Project, s.Site, s.Server, s.Run, s.Crate})
	}
	return out
}

// Clear 全部刪掉，只留一筆說是誰清的。
func (l *Log) Clear(by string) error {
	unlock, err := l.lock()
	if err != nil {
		return err
	}
	defer unlock()
	last, err := l.newest()
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		if err := os.Remove(l.old(i)); errors.Is(err, fs.ErrNotExist) && i > 0 {
			break
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return l.add(Event{Kind: Cleared, By: by, Say: lang.T("清除以前的事件")}, last)
}
