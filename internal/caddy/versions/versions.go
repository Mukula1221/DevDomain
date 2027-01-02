// Package versions 管理 Caddy 的版本：查新版、下載、切換、退回。
package versions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"devdomain/internal/caddy/command"
	"devdomain/internal/semver"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// 換成新版之後，這段時間內又重開，就當成新版一直當掉。
const crashWindow = 30 * time.Second

// Manager 把每個版本放在 bin/<版本>/caddy，目前用哪一版記在 versions.json。
type Manager struct {
	dir    string
	seed   string // image 裡附的 Caddy
	source Source
	now    func() time.Time
}

type state struct {
	Active     string    `json:"active"`
	Previous   string    `json:"previous"`
	Latest     string    `json:"latest"`
	CheckedAt  time.Time `json:"checkedAt"`
	CheckError string    `json:"checkError"` // 舊版讀的
	Skipped    string    `json:"skipped"`

	CheckText lang.Saved `json:"checkText,omitzero"`

	// 剛換成新版、還沒確認能不能用時才有值。
	TrialFrom string    `json:"trialFrom"`
	TrialAt   time.Time `json:"trialAt"`
}

// Status 是給使用者看的版本狀況。
type Status struct {
	Current    string    `json:"current"`
	Previous   string    `json:"previous"`
	Latest     string    `json:"latest"`
	Newer      bool      `json:"newer"`
	Skipped    bool      `json:"skipped"`
	CheckedAt  time.Time `json:"checkedAt"`
	CheckError string    `json:"checkError"`
	NotesURL   string    `json:"notesUrl"`

	checkText *lang.Text
}

// Said 是換成某一種語言的。
func (s Status) Said(c lang.Code) Status {
	if s.checkText != nil {
		s.CheckError = s.checkText.In(c)
	}
	return s
}

func Open(dir, seed string, source Source) (*Manager, error) {
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		return nil, lang.T("建立 Caddy 版本資料夾失敗：{why}", err)
	}
	return &Manager{dir: dir, seed: seed, source: source, now: time.Now}, nil
}

func (m *Manager) file() string { return filepath.Join(m.dir, "versions.json") }
func (m *Manager) binary(version string) string {
	return filepath.Join(m.dir, "bin", version, "caddy")
}

func (m *Manager) installed(version string) bool {
	if !stableRE.MatchString(version) {
		return false
	}
	info, err := os.Stat(m.binary(version))
	return err == nil && info.Mode().IsRegular()
}

func (m *Manager) read() state {
	var s state
	b, err := os.ReadFile(m.file())
	if err == nil {
		// 內容壞掉時當成沒有紀錄，EnsureFirst 會重新準備一份。
		if json.Unmarshal(b, &s) != nil {
			return state{}
		}
	}
	return s
}

func (m *Manager) change(edit func(*state) error) error {
	unlock, err := filesys.Lock(filepath.Join(m.dir, ".versions.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	s := m.read()
	if err := edit(&s); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return filesys.WriteFile(m.file(), b, 0o600)
}

// Active 回傳目前使用的執行檔和版本。
func (m *Manager) Active() (bin, version string) {
	v := m.read().Active
	return m.binary(v), v
}

func (m *Manager) Status() Status {
	s := m.read()
	out := Status{Current: s.Active, Latest: s.Latest, CheckedAt: s.CheckedAt, CheckError: s.CheckError, checkText: s.CheckText.Text}
	if m.installed(s.Previous) {
		out.Previous = s.Previous
	}
	out.Newer = semver.Newer(s.Latest, s.Active)
	out.Skipped = out.Newer && s.Skipped == s.Latest
	if s.Latest != "" {
		out.NotesURL = "https://github.com/caddyserver/caddy/releases/tag/" + s.Latest
	}
	return out
}

// EnsureFirst 在第一次啟動時準備 Caddy：優先用最新穩定版，拿不到就用 image 附的。
// 之後的啟動沿用使用者選的版本，不會自己更新。
func (m *Manager) EnsureFirst(ctx context.Context, progress func(done, total int64)) error {
	m.cleanup()
	s := m.read()
	if m.installed(s.Active) {
		return nil
	}
	bundled, err := command.Version(ctx, m.seed)
	if err != nil {
		return lang.T("無法使用 image 中的 Caddy：{why}", err)
	}
	chosen := bundled
	if s.Active == "" {
		if st, err := m.Check(ctx); err == nil && semver.Newer(st.Latest, bundled) {
			if err := m.Install(ctx, st.Latest, progress); err == nil {
				chosen = st.Latest
			} else if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
	if chosen == bundled {
		if err := m.plant(bundled); err != nil {
			return err
		}
	}
	return m.change(func(s *state) error {
		s.Active, s.Previous, s.TrialFrom = chosen, "", ""
		return nil
	})
}

// plant 把 image 附的 Caddy 複製一份。之後 image 換新版時，使用者選的版本才不會跟著變。
func (m *Manager) plant(version string) error {
	if m.installed(version) {
		return nil
	}
	return m.stage(version, func(dir string) error {
		in, err := os.Open(m.seed)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(filepath.Join(dir, "caddy"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	})
}

// stage 先在暫存資料夾準備好，全部沒問題才改名成正式的版本資料夾。
func (m *Manager) stage(version string, fill func(dir string) error) error {
	tmp, err := os.MkdirTemp(filepath.Join(m.dir, "bin"), ".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	if err := fill(tmp); err != nil {
		return err
	}
	dst := filepath.Dir(m.binary(version))
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func (m *Manager) cleanup() {
	stale, _ := filepath.Glob(filepath.Join(m.dir, "bin", ".tmp-*"))
	for _, dir := range stale {
		os.RemoveAll(dir) // 上次下載到一半留下的，刪不掉也不影響使用
	}
}

// Check 查有沒有新版。查不到時保留上次的結果，並記下原因。
func (m *Manager) Check(ctx context.Context) (Status, error) {
	latest, checkErr := m.source.latest(ctx)
	err := m.change(func(s *state) error {
		s.CheckedAt, s.CheckError, s.CheckText = m.now(), "", lang.Saved{}
		if checkErr != nil {
			s.CheckError, s.CheckText.Text = checkErr.Error(), lang.Wrap(checkErr)
			return nil
		}
		s.Latest = latest
		return nil
	})
	return m.Status(), errors.Join(checkErr, err)
}

// Install 下載指定的版本，還不會切換過去。
func (m *Manager) Install(ctx context.Context, version string, progress func(done, total int64)) error {
	if !stableRE.MatchString(version) {
		return lang.T("版本號格式錯誤：「{version}」", version)
	}
	if m.installed(version) {
		return nil
	}
	return m.stage(version, func(dir string) error {
		if err := m.source.fetch(ctx, version, dir, progress); err != nil {
			return err
		}
		got, err := command.Version(ctx, filepath.Join(dir, "caddy"))
		if err != nil {
			return lang.T("無法執行下載的 Caddy：{why}", err)
		}
		if got != version {
			return lang.T("下載的 Caddy 是{got}，不是{version}", got, version)
		}
		return nil
	})
}

// Binary 回傳已經下載好的版本的執行檔。
func (m *Manager) Binary(version string) (string, error) {
	if !m.installed(version) {
		return "", lang.T("尚未下載 Caddy {version}", version)
	}
	return m.binary(version), nil
}

// Switch 換成另一個已經下載好的版本，並標記成「還沒確認」。
func (m *Manager) Switch(version string) error {
	if _, err := m.Binary(version); err != nil {
		return err
	}
	return m.change(func(s *state) error {
		if s.Active == version {
			return nil
		}
		s.TrialFrom, s.TrialAt = s.Active, time.Time{}
		s.Previous, s.Active = s.Active, version
		return nil
	})
}

// OnTrial 代表剛換版本，還沒確認能不能用。
func (m *Manager) OnTrial() bool { return m.read().TrialFrom != "" }

// Confirm 確認新版可以用，並刪掉更舊的版本。
func (m *Manager) Confirm() error {
	var keep []string
	err := m.change(func(s *state) error {
		s.TrialFrom = ""
		keep = []string{s.Active, s.Previous}
		return nil
	})
	if err != nil {
		return err
	}
	dirs, err := os.ReadDir(filepath.Join(m.dir, "bin"))
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if strings.HasPrefix(d.Name(), ".") || d.Name() == keep[0] || d.Name() == keep[1] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(m.dir, "bin", d.Name())); err != nil {
			return err
		}
	}
	return nil
}

// Revert 新版不能用時，退回原本的版本。
func (m *Manager) Revert() error {
	return m.change(func(s *state) error {
		if s.TrialFrom == "" {
			return nil
		}
		s.Active, s.Previous, s.TrialFrom = s.TrialFrom, "", ""
		return nil
	})
}

// Skip 之後不再提醒這一版。
func (m *Manager) Skip(version string) error {
	return m.change(func(s *state) error {
		s.Skipped = version
		return nil
	})
}

// Settle 給 cmd 版的指令呼叫。新版跑得夠久就當成沒問題，不用等到下次重新啟動。
func (m *Manager) Settle() error {
	s := m.read()
	if s.TrialFrom == "" || s.TrialAt.IsZero() || m.now().Sub(s.TrialAt) < crashWindow {
		return nil
	}
	return m.Confirm()
}

// BeforeExec 給 cmd 版在換成 Caddy 之前呼叫。上次換新版之後很快又重開，就退回舊版。
func (m *Manager) BeforeExec() (reverted bool, err error) {
	s := m.read()
	if s.TrialFrom == "" {
		return false, nil
	}
	if s.TrialAt.IsZero() {
		return false, m.change(func(s *state) error { s.TrialAt = m.now(); return nil })
	}
	if m.now().Sub(s.TrialAt) < crashWindow {
		return true, m.Revert()
	}
	return false, m.Confirm()
}
