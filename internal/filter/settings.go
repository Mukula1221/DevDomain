package filter

import (
	"io/fs"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/filter/journal"
)

// settings 是目前的設定，整理成處理請求時要用的樣子。
type settings struct {
	config   config.Settings
	sites    map[string]*site
	watching engine.Watching
	here     accesslog.Here // 哪些位址是這台電腦
	stamps   [2]fs.FileInfo
}

// siteFor 是這個請求要照哪個網域的設定做。沒有設定可以照的是 nil。
func (s *settings) siteFor(id string, r *http.Request) *site {
	if strings.HasPrefix(r.URL.Path, ownPath) {
		return nil
	}
	return s.sites[id]
}

// site 是一個網域要做的事。設定沒有改的話會一直用同一個，算到一半的次數才不會不見。
type site struct {
	config.Site
	mocks      []*mock
	network    *network
	limiter    *limiter
	cacheFor   time.Duration
	cachePaths paths
	mirror     *mirror
	replace    []*swap
	errors     []*errorPage
}

func newSite(s config.Site) *site {
	o := s.Options
	return &site{Site: s, mocks: newMocks(o.Mocks), network: newNetwork(o), limiter: newLimiter(o), cacheFor: length(o.CacheFor), cachePaths: newPaths(o.CachePaths), mirror: newMirror(o), replace: newSwaps(o.Replace), errors: newErrorPages(o.ErrorPages)}
}

// look 是目前的設定。檔案換過才重新讀。網頁和 devdomain 指令是兩個程式，都會改設定檔，
// 每個請求看一次檔案有沒有換過，就不用互相通知。
func (f *Filter) look() *settings {
	stamps := [2]fs.FileInfo{stat(f.engine.Store.Path()), stat(f.engine.WatchFile())}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.now != nil && same(f.now.stamps[0], stamps[0]) && same(f.now.stamps[1], stamps[1]) {
		return f.now
	}
	next := &settings{config: config.DefaultSettings(), sites: map[string]*site{}, watching: f.engine.Watching(), here: f.engine.Here(), stamps: stamps}
	c, err := f.engine.Store.Load()
	switch {
	case err == nil:
		next.config = c.Settings
		for _, s := range c.Sites {
			if f.now != nil && f.now.sites[s.ID] != nil && reflect.DeepEqual(f.now.sites[s.ID].Site, s) {
				next.sites[s.ID] = f.now.sites[s.ID] // 沒有改過，算到一半的次數和快取要留著
				continue
			}
			next.sites[s.ID] = newSite(s)
		}
	case f.now != nil: // 設定檔壞掉時照原本的做，Caddy 也是
		next.config, next.sites = f.now.config, f.now.sites
	}
	if f.now != nil {
		for id, old := range f.now.sites {
			if next.sites[id] != old { // 目標可能換了，存過的都不能再用
				f.cache.clear(id)
			}
		}
	}
	f.now = next
	f.records.limit(size(next.config.InspectBody))
	if err == nil { // 設定檔壞掉時不知道要留多久，不能照預設值刪
		f.records.journal.SetLimits(limitsOf(next.config))
	}
	f.cache.limit(size(next.config.CacheSize))
	return next
}

// limitsOf 裡留空的是 0，不限總量和不刪除都是這樣寫。
func limitsOf(s config.Settings) journal.Limits {
	return journal.Limits{File: size(s.InspectFile), Total: size(s.InspectDisk), Hold: length(s.InspectHold), Sync: length(s.InspectSync), Wait: length(s.InspectWait)}
}

// size 的內容存檔時檢查過了。
func size(text string) int64 {
	n, err := config.ParseSize(text)
	if err != nil {
		return 0
	}
	return n
}

func length(text string) time.Duration {
	d, err := config.ParseDuration(text)
	if err != nil {
		return 0
	}
	return d
}

// stat 沒有這個檔案時是 nil，例如還沒有存過任何設定。
func stat(path string) fs.FileInfo {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return info
}

func same(a, b fs.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}
