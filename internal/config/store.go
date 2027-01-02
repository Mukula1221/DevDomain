package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

var (
	ErrBroken  = lang.T("設定檔已損毀，無法讀取。請從變更紀錄還原")
	ErrNoEntry = lang.T("找不到這筆變更紀錄")

	entryIDRE = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9]{3}-[a-z0-9]+$`)
)

// Entry 是一筆變更紀錄。
type Entry struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Label string    `json:"label"`
	Sites int       `json:"sites"`

	text *lang.Text
}

// Said 是換成某一種語言的。
func (e Entry) Said(c lang.Code) Entry {
	e.Label = e.text.In(c)
	return e
}

// What 是做了什麼。還原「還原過的紀錄」時只留最原本的，不然名稱會一層包一層。
func (e Entry) What() *lang.Text {
	t := e.text
	for t.Same(restored("", nil)) {
		inside, ok := t.Arg(1).(*lang.Text)
		if !ok {
			break
		}
		t = inside
	}
	return t
}

func restored(when string, what *lang.Text) *lang.Text {
	return lang.T("還原到{when}（{what}）", when, what)
}

// Restored 是還原到某一筆的說明。
func (e Entry) Restored() *lang.Text {
	return restored(e.At.Local().Format("01/02 15:04"), e.What())
}

// 0.13 以前只存一行字，照這些句子認回來。
var (
	oldActions = []*lang.Text{lang.T("新增 {name}", ""), lang.T("修改 {name}", ""), lang.T("刪除 {name}", ""), lang.T("暫停 {name}", ""), lang.T("啟動 {name}", "")}
	oldRestore = regexp.MustCompile("^還原到 (.+?)（(.*)）$") // i18n-ignore
)

func readLabel(label string) *lang.Text {
	if m := oldRestore.FindStringSubmatch(label); m != nil {
		return restored(m[1], readLabel(m[2]))
	}
	for _, action := range oldActions {
		if name, ok := strings.CutPrefix(label, strings.TrimSuffix(action.Source(), "{name}")); ok {
			return lang.T(action.Source(), name)
		}
	}
	return lang.T(label) // 其他的是固定的句子。認不出來時照原樣顯示
}

type entryFile struct {
	At     time.Time `json:"at"`
	Label  string    `json:"label"` // 舊版讀的
	Config Config    `json:"config"`

	Text lang.Saved `json:"text,omitzero"`
}

func (e entryFile) label() *lang.Text {
	if e.Text.Text != nil {
		return e.Text.Text
	}
	return readLabel(e.Label)
}

// Store 把設定存在一個資料夾裡：目前的設定是 config.json，每次變更另外留一份在 history。
type Store struct {
	dir string
	now func() time.Time
}

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "history"), 0o700); err != nil {
		return nil, lang.T("建立設定資料夾失敗：{why}", err)
	}
	return &Store{dir: dir, now: time.Now}, nil
}

// Path 是目前的設定檔。
func (s *Store) Path() string { return s.configPath() }

func (s *Store) configPath() string    { return filepath.Join(s.dir, "config.json") }
func (s *Store) historyDir() string    { return filepath.Join(s.dir, "history") }
func (s *Store) Lock() (func(), error) { return filesys.Lock(filepath.Join(s.dir, ".lock")) }

func (s *Store) Load() (Config, error) {
	b, err := os.ReadFile(s.configPath())
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, lang.T("{what}（{why}）", ErrBroken, err)
	}
	c.fitTimeouts()
	return c, nil
}

// Save 先寫變更紀錄再換設定檔。中間出錯時，原本的設定檔不會動到。
func (s *Store) Save(c Config, label *lang.Text) error {
	old, err := s.entryIDs()
	if err != nil {
		return err
	}
	if len(old) == 0 {
		if before, err := s.Load(); err == nil {
			if _, err := s.writeEntry(before, lang.T("初始設定")); err != nil {
				return err
			}
		}
	}
	id, err := s.writeEntry(c, label)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err == nil {
		err = filesys.WriteFile(s.configPath(), b, 0o600)
	}
	if err != nil {
		os.Remove(s.entryPath(id))
		return lang.T("無法儲存設定：{why}", err)
	}
	return s.prune(c.Settings.HistoryKeep)
}

func (s *Store) entryPath(id string) string { return filepath.Join(s.historyDir(), id+".json") }

// nextID 一定排在現有的紀錄後面。同一毫秒存了兩筆，或電腦的時間往回調過，順序都不會亂。
func nextID(at time.Time, ids []string) string {
	at = at.UTC().Truncate(time.Millisecond)
	if len(ids) > 0 {
		if last := entryAt(ids[0]); !at.After(last) {
			at = last.Add(time.Millisecond)
		}
	}
	return strings.ReplaceAll(at.Format(entryLayout), ".", "-") + "-" + NewID()[:4]
}

const entryLayout = "20060102-150405.000"

// entryAt 是一筆變更紀錄的時間，寫在編號的開頭。看不懂是零。
func entryAt(id string) time.Time {
	at, _ := time.Parse(entryLayout, id[:15]+"."+id[16:19])
	return at
}

func (s *Store) writeEntry(c Config, label *lang.Text) (string, error) {
	ids, err := s.entryIDs()
	if err != nil {
		return "", err
	}
	at := s.now()
	id := nextID(at, ids)
	b, err := json.Marshal(entryFile{At: at, Label: label.String(), Text: lang.Saved{Text: label}, Config: c})
	if err != nil {
		return "", err
	}
	if err := filesys.WriteFile(s.entryPath(id), b, 0o600); err != nil {
		return "", lang.T("無法儲存變更紀錄：{why}", err)
	}
	return id, nil
}

// entryIDs 由新到舊。檔名開頭就是時間，照字母排就是照時間排。
func (s *Store) entryIDs() ([]string, error) {
	files, err := os.ReadDir(s.historyDir())
	if err != nil {
		return nil, lang.T("無法讀取變更紀錄：{why}", err)
	}
	var ids []string
	for _, f := range files {
		if id, ok := strings.CutSuffix(f.Name(), ".json"); ok && entryIDRE.MatchString(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids, nil
}

// prune 只留最新的 keep 筆，0 是不刪除。
func (s *Store) prune(keep int) error {
	if keep == 0 {
		return nil
	}
	ids, err := s.entryIDs()
	if err != nil {
		return err
	}
	for i, id := range ids {
		if i < keep {
			continue
		}
		if err := os.Remove(s.entryPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Store) readEntry(id string) (entryFile, error) {
	if !entryIDRE.MatchString(id) {
		return entryFile{}, ErrNoEntry
	}
	b, err := os.ReadFile(s.entryPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return entryFile{}, ErrNoEntry
	}
	if err != nil {
		return entryFile{}, err
	}
	var e entryFile
	if err := json.Unmarshal(b, &e); err != nil {
		return entryFile{}, lang.T("這筆變更紀錄已損毀：{why}", err)
	}
	e.Config.fitTimeouts()
	return e, nil
}

func (s *Store) History() ([]Entry, error) {
	ids, err := s.entryIDs()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(ids))
	for _, id := range ids {
		e, err := s.readEntry(id)
		if err != nil {
			out = append(out, Entry{ID: id, Label: err.Error(), text: lang.Wrap(err)})
			continue
		}
		out = append(out, Entry{ID: id, At: e.At, Label: e.Label, Sites: len(e.Config.Sites), text: e.label()})
	}
	return out, nil
}

func (s *Store) At(id string) (Config, error) {
	e, err := s.readEntry(id)
	return e.Config, err
}
