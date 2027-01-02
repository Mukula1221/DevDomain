package engine

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"devdomain/internal/host/view"
	"github.com/Mukula1221/Gokula/filesys"
)

// Watched 是正在記錄完整內容的網域，或整個專案。
type Watched struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`           // 零是一直記到有人關掉
	Hosts []string  `json:"hosts,omitempty"` // 專案自動的網域有哪些。存過的網域看設定就知道
}

// Over 是時間到了沒有。
func (x Watched) Over(now time.Time) bool { return !x.Until.IsZero() && !x.Until.After(now) }

// Watching 是現在正在記哪些，用 SiteKey 和 ProjectKey 找。
type Watching map[string]Watched

const siteKey, projectKey = view.SiteKey, view.ProjectKey

func SiteKey(id string) string    { return siteKey + id }
func ProjectKey(id string) string { return projectKey + id }

// ProjectOf 是 ProjectKey 的反向。
func ProjectOf(key string) (id string, ok bool) { return strings.CutPrefix(key, projectKey) }

// Find 找出一個請求是在哪裡打開記錄的。site 是網域的編號，專案自動的網域沒有編號，要看 host。
func (w Watching) Find(site, host string) (key string, x Watched, ok bool) {
	if x, found := w[SiteKey(site)]; found {
		return SiteKey(site), x, true
	}
	for key, x := range w {
		if slices.Contains(x.Hosts, host) {
			return key, x, true
		}
	}
	return "", Watched{}, false
}

func (w Watching) targets() (sites, hosts []string) {
	for _, key := range slices.Sorted(maps.Keys(w)) {
		if id, ok := strings.CutPrefix(key, siteKey); ok {
			sites = append(sites, id)
		}
		hosts = append(hosts, w[key].Hosts...)
	}
	return sites, hosts
}

// WatchFile 記著現在正在記哪些網域。放在 volume 裡，container 重開之後接著記到原本的時間。
// 指令是另外一個程式，改設定時也要看得到，所以不能只放在變數裡。
func (e *Engine) WatchFile() string { return filepath.Join(e.DataDir, "devdomain", "watching.json") }

// CaptureDir 放記下的完整內容。裡面有 cookie 和密碼。
func (e *Engine) CaptureDir() string { return filepath.Join(e.DataDir, "devdomain", "captures") }

// Watching 是現在正在記的，時間到的不算。
func (e *Engine) Watching() Watching {
	out := e.readWatching()
	maps.DeleteFunc(out, expired)
	return out
}

func (e *Engine) readWatching() Watching {
	out := Watching{}
	b, err := os.ReadFile(e.WatchFile())
	if err != nil || json.Unmarshal(b, &out) != nil {
		return Watching{} // 沒有打開過就沒有這個檔
	}
	return out
}

func expired(_ string, x Watched) bool { return x.Over(time.Now()) }

// WatchExpired 是有時間到的，Caddyfile 還沒換回來。
func (e *Engine) WatchExpired() bool {
	for key, x := range e.readWatching() {
		if expired(key, x) {
			return true
		}
	}
	return false
}

// Watch 改要記哪些，並重新產生 Caddyfile。Caddy 不接受的話什麼都不會變。
func (e *Engine) Watch(ctx context.Context, edit func(Watching)) error {
	unlock, err := e.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	before := e.Watching()
	after := maps.Clone(before)
	edit(after)
	if err := e.saveWatching(after); err != nil {
		return err
	}
	if err := e.reapply(ctx); err != nil {
		return errors.Join(err, e.saveWatching(before))
	}
	return nil
}

func (e *Engine) saveWatching(w Watching) error {
	b, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return filesys.WriteFile(e.WatchFile(), b, 0o600)
}
