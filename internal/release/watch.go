package release

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"devdomain/internal/semver"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// Watcher 記住最近一次查到的新版。
type Watcher struct {
	Source
	current string
	file    string
	now     func() time.Time
	mu      sync.Mutex
}

type remembered struct {
	Latest    string     `json:"latest"`
	Notes     []Note     `json:"notes"`
	CheckedAt time.Time  `json:"checkedAt"`
	Why       lang.Saved `json:"why,omitzero"` // 查不到的原因
	Skipped   string     `json:"skipped"`
}

// Status 是給使用者看的版本狀況。
type Status struct {
	Current    string    `json:"current"`
	Latest     string    `json:"latest"`
	Newer      bool      `json:"newer"`
	Skipped    bool      `json:"skipped"`
	Notes      []Note    `json:"notes"` // 目前這一版之後改了什麼
	NotesURL   string    `json:"notesUrl"`
	CheckedAt  time.Time `json:"checkedAt"`
	CheckError string    `json:"checkError"`

	why *lang.Text
}

// Said 是換成某一種語言的。
func (s Status) Said(c lang.Code) Status {
	if s.why != nil {
		s.CheckError = s.why.In(c)
	}
	return s
}

// Watch 的 file 是記住結果的地方。current 是現在的版本。
func Watch(source Source, current, file string) *Watcher {
	return &Watcher{Source: source, current: current, file: file, now: time.Now}
}

// read 讀不懂就當成還沒查過，下次檢查會重寫。
func (w *Watcher) read() (r remembered) {
	if b, err := os.ReadFile(w.file); err == nil && json.Unmarshal(b, &r) != nil {
		return remembered{}
	}
	return r
}

func (w *Watcher) change(edit func(*remembered)) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.read()
	edit(&r)
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return filesys.WriteFile(w.file, b, 0o600)
}

func (w *Watcher) Status() Status {
	r := w.read()
	out := Status{Current: w.current, Latest: r.Latest, CheckedAt: r.CheckedAt, Notes: Manifest{Notes: r.Notes}.Since(w.current), why: r.Why.Text}
	if out.why != nil {
		out.CheckError = out.why.String()
	}
	out.Newer = semver.Newer(r.Latest, w.current)
	out.Skipped = out.Newer && r.Skipped == r.Latest
	if r.Latest != "" {
		out.NotesURL = w.PageURL(r.Latest)
	}
	return out
}

// Due 是不是該再查一次了。自己編的版本沒有版本號，不用查。
func (w *Watcher) Due(every time.Duration) bool {
	return every > 0 && semver.Stable(w.current) && w.now().Sub(w.read().CheckedAt) > every
}

// Check 查有沒有新版。查不到時保留上次的結果，並記下原因。
func (w *Watcher) Check(ctx context.Context) (Status, error) {
	m, checkErr := w.Latest(ctx)
	err := w.change(func(r *remembered) {
		r.CheckedAt, r.Why = w.now(), lang.Saved{}
		if checkErr != nil {
			r.Why.Text = lang.Wrap(checkErr)
			return
		}
		r.Latest, r.Notes = m.Version, m.Notes
	})
	return w.Status(), errors.Join(checkErr, err)
}

// Skip 之後不再提醒這一版。
func (w *Watcher) Skip(version string) error {
	return w.change(func(r *remembered) { r.Skipped = version })
}
