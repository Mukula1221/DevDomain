package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/internal/fsutil"
)

var (
	ErrBroken  = errors.New("設定檔壞了，讀不出來。請從變更紀錄還原")
	ErrNoEntry = errors.New("找不到這筆變更紀錄")

	entryIDRE = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9]{3}-[a-z0-9]+$`)
)

// Entry 是一筆變更紀錄。
type Entry struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Label string    `json:"label"`
	Sites int       `json:"sites"`
}

type entryFile struct {
	At     time.Time `json:"at"`
	Label  string    `json:"label"`
	Config Config    `json:"config"`
}

// Store 把設定存在一個資料夾裡：目前的設定是 config.json，每次變更另外留一份在 history。
type Store struct {
	dir string
	now func() time.Time
}

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "history"), 0o700); err != nil {
		return nil, fmt.Errorf("建立設定資料夾失敗：%w", err)
	}
	return &Store{dir: dir, now: time.Now}, nil
}

func (s *Store) configPath() string    { return filepath.Join(s.dir, "config.json") }
func (s *Store) historyDir() string    { return filepath.Join(s.dir, "history") }
func (s *Store) Lock() (func(), error) { return fsutil.Lock(filepath.Join(s.dir, ".lock")) }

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
		return Config{}, fmt.Errorf("%w（%v）", ErrBroken, err)
	}
	return c, nil
}

// Save 先寫變更紀錄再換設定檔。中間出錯時，原本的設定檔不會動到。
func (s *Store) Save(c Config, label string) error {
	old, err := s.entryIDs()
	if err != nil {
		return err
	}
	if len(old) == 0 {
		if before, err := s.Load(); err == nil {
			if _, err := s.writeEntry(before, "一開始的設定"); err != nil {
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
		err = fsutil.WriteFile(s.configPath(), b, 0o600)
	}
	if err != nil {
		os.Remove(s.entryPath(id))
		return fmt.Errorf("設定存不進去：%w", err)
	}
	return s.prune(c.Settings.HistoryKeep)
}

func (s *Store) entryPath(id string) string { return filepath.Join(s.historyDir(), id+".json") }

// nextID 一定排在現有的紀錄後面。同一毫秒存了兩筆，或電腦的時間往回調過，順序都不會亂。
func nextID(at time.Time, ids []string) string {
	const layout = "20060102-150405.000"
	at = at.UTC().Truncate(time.Millisecond)
	if len(ids) > 0 {
		newest := ids[0]
		if last, err := time.Parse(layout, newest[:15]+"."+newest[16:19]); err == nil && !at.After(last) {
			at = last.Add(time.Millisecond)
		}
	}
	return strings.ReplaceAll(at.Format(layout), ".", "-") + "-" + NewID()[:4]
}

func (s *Store) writeEntry(c Config, label string) (string, error) {
	ids, err := s.entryIDs()
	if err != nil {
		return "", err
	}
	at := s.now()
	id := nextID(at, ids)
	b, err := json.Marshal(entryFile{At: at, Label: label, Config: c})
	if err != nil {
		return "", err
	}
	if err := fsutil.WriteFile(s.entryPath(id), b, 0o600); err != nil {
		return "", fmt.Errorf("變更紀錄存不進去：%w", err)
	}
	return id, nil
}

// entryIDs 由新到舊。檔名開頭就是時間，照字母排就是照時間排。
func (s *Store) entryIDs() ([]string, error) {
	files, err := os.ReadDir(s.historyDir())
	if err != nil {
		return nil, fmt.Errorf("讀不到變更紀錄：%w", err)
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

func (s *Store) prune(keep int) error {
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
		return entryFile{}, fmt.Errorf("這筆變更紀錄壞了：%w", err)
	}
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
			out = append(out, Entry{ID: id, Label: err.Error()})
			continue
		}
		out = append(out, Entry{ID: id, At: e.At, Label: e.Label, Sites: len(e.Config.Sites)})
	}
	return out, nil
}

func (s *Store) At(id string) (Config, error) {
	e, err := s.readEntry(id)
	return e.Config, err
}
