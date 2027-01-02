// Package engine 把設定、Caddy 和版本管理串起來。網頁和指令都只呼叫這裡，兩邊的結果才會一樣。
package engine

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/filesys"
	"devdomain/internal/host/control"
	"devdomain/internal/hostaddr"
	"devdomain/internal/login"
	"devdomain/internal/relay"
	"devdomain/internal/release"
	"devdomain/internal/stats"
	"devdomain/lang"
)

var (
	ErrStale = lang.T("這筆網域已在其他地方修改，請重試")
	ErrGone  = lang.T("找不到這筆網域，可能已刪除")
)

type Options struct {
	DataDir    string // 使用者的資料，放在 volume
	RunDir     string // 執行時才有的 socket
	PagesDir   string
	SitesDir   string
	InstallDir string // 安裝用的腳本
	SeedCaddy  string // image 裡附的 Caddy

	HTTPPort  int
	HTTPSPort int
	UIPort    int
	UI        bool

	HostOverride string
	HostPort     int    // devdomain-host 開在哪個 port
	HostToken    string // 跟 devdomain-host 說話要帶的密碼。空白代表沒有自動偵測的功能
	HostOS       string // 使用者電腦的系統，請使用者執行指令時，寫法不一樣
	Source       caddy.Source
	Releases     release.Source // DevDomain 自己的新版從哪裡來
	Version      string         // DevDomain 的版本
	Lang         lang.Code      // 使用者沒有選語言時，記錄和給程式看的文字用哪一種

	// 給 AI 工具用的功能
	MCPWait    time.Duration // 啟動 server 最多等多久才先回答
	MCPMaxText int           // 看 log 時一次最多給幾個字

	// 網域頁的 sites 資料夾
	SitesMax   int           // 最多列幾個資料夾
	SitesDepth int           // 資料夾最多幾層，1 代表只列最上層
	ReachTTL   time.Duration // 網域連得到不到的結果，多久內不重新檢查
}

// Command 是請使用者在 DevDomain 的資料夾執行的指令，照著打就能用。rest 例如 up。
func (o Options) Command(rest string) string {
	switch o.HostOS {
	case "windows":
		return `.\devdomain ` + rest
	case "": // 直接用 docker compose 開的，不知道是哪個系統
		return "devdomain " + rest
	}
	return "./devdomain.sh " + rest
}

type Engine struct {
	Options
	Store   *config.Store
	Release *release.Watcher
	Caddy   *caddy.Server
	Stats   *stats.Stats
	Events  *events.Log  // container 這邊的。使用者電腦的由 devdomain-host 記
	Login   *login.Login // 管理畫面的密碼

	benchToken string
	passing    passing

	// BeforeApply 在 Caddy 換上新設定之前執行。指令沒有
	BeforeApply func(ctx context.Context, next config.Config) error
	// NextStart 從現在開始算，回傳的函式等到 Caddy 下一次開好。指令沒有
	NextStart func() (wait func(ctx context.Context) error)
}

func Open(o Options) (*Engine, error) {
	store, err := config.OpenStore(filepath.Join(o.DataDir, "devdomain"))
	if err != nil {
		return nil, err
	}
	token, err := benchToken(filepath.Join(o.DataDir, "devdomain", "bench-token"))
	if err != nil {
		return nil, err
	}
	server, err := caddy.Open(caddy.Options{DataDir: o.DataDir, RunDir: o.RunDir, Seed: o.SeedCaddy, Source: o.Source, BenchToken: token})
	if err != nil {
		return nil, err
	}
	e := &Engine{Options: o, Store: store, benchToken: token, Caddy: server, Release: release.Watch(o.Releases, o.Version, filepath.Join(o.DataDir, "devdomain", "release.json")), Login: login.Open(filepath.Join(o.DataDir, "devdomain", "login.json"))}
	if err := os.MkdirAll(e.LogDir(), 0o700); err != nil {
		return nil, lang.T("建立記錄檔資料夾失敗：{why}", err)
	}
	e.Stats = stats.Open(filepath.Join(o.DataDir, "devdomain", "stats.json.gz"), e.AccessLog(), func() stats.Options {
		s := e.settings()
		return stats.Options{Here: e.Here(), Days: s.StatsDays, Paths: s.StatsPaths}
	})
	e.Events = events.Open(filepath.Join(o.DataDir, "devdomain", "events.jsonl"), true, func() events.Limits {
		s := e.settings()
		size, _ := config.ParseSize(s.EventMaxSize) // 存進來時檢查過了
		return events.Limits{Size: size, Keep: s.EventKeep}
	})
	return e, nil
}

func (e *Engine) LogDir() string { return filepath.Join(e.DataDir, "devdomain", "logs") }

// settings 是目前的設定。設定檔壞掉時用預設的，照樣看得到記錄和統計。
func (e *Engine) settings() config.Settings {
	c, err := e.Store.Load()
	if err != nil {
		return config.DefaultSettings()
	}
	return c.Settings
}

// Here 說明連線記錄裡的位址，哪些代表使用者的電腦。
func (e *Engine) Here() accesslog.Here {
	addr, _ := e.HostAddress(e.settings())
	return accesslog.Here{Addrs: append([]string{addr}, hostaddr.Candidates...), Host: e.hostPort(), Gateway: hostaddr.Gateway()}
}

// AccessLog 是連線記錄，RuntimeLog 是 Caddy 自己的訊息。
func (e *Engine) AccessLog() string  { return filepath.Join(e.LogDir(), "access.log") }
func (e *Engine) RuntimeLog() string { return filepath.Join(e.LogDir(), "caddy.log") }

// FilterSocket 是中間層收請求的地方，InnerSocket 是中間層做完交回 Caddy 的地方。
func (e *Engine) FilterSocket() string { return filepath.Join(e.RunDir, "filter.sock") }
func (e *Engine) InnerSocket() string  { return filepath.Join(e.RunDir, "inner.sock") }

func (e *Engine) hostFile() string { return filepath.Join(e.DataDir, "devdomain", "host-address") }
func (e *Engine) langFile() string { return filepath.Join(e.DataDir, "devdomain", "language") }

// Chosen 是使用者在「外觀和語言」選的。沒有選，要跟著瀏覽器時是空白。
func (e *Engine) Chosen() lang.Code { return lang.ReadChoice(e.langFile()) }

// Speaks 是沒有瀏覽器可以問時要用的語言。
func (e *Engine) Speaks() lang.Code { return cmp.Or(e.Chosen(), e.Lang) }

// Choose 換語言。空白是跟著瀏覽器。提示頁的語言寫在 Caddyfile 裡，要重新套用。
func (e *Engine) Choose(ctx context.Context, c lang.Code) error {
	old := e.Chosen()
	if c == old {
		return nil
	}
	save := func(c lang.Code) error { return filesys.WriteFile(e.langFile(), []byte(c+"\n"), 0o600) }
	if err := save(c); err != nil {
		return err
	}
	err := e.Reapply(ctx)
	if errors.Is(err, config.ErrBroken) {
		return nil // 設定檔壞掉時沒辦法重新套用，還原的時候會一起換
	}
	if err != nil {
		return errors.Join(err, save(old)) // 不改回來的話，再選一次會以為已經換好了
	}
	return nil
}

func (e *Engine) ports() config.Ports {
	return config.Ports{HTTP: e.HTTPPort, HTTPS: e.HTTPSPort, UI: e.UIPort}
}

// HostAddress 是連回使用者電腦的位址。順序：設定裡自己填的、啟動時指定的、自動偵測到的。
func (e *Engine) HostAddress(s config.Settings) (addr string, detected bool) {
	if s.HostAddress != "" {
		return s.HostAddress, false
	}
	if e.HostOverride != "" {
		return e.HostOverride, false
	}
	b, err := os.ReadFile(e.hostFile())
	if addr := strings.TrimSpace(string(b)); err == nil && addr != "" {
		return addr, true
	}
	return hostaddr.Fallback, false
}

// RelayDir 是替每個目標開的 socket 放在哪裡。
func (e *Engine) RelayDir() string { return filepath.Join(e.RunDir, "to") }

// Host 是使用者電腦上的 devdomain-host。沒有自動偵測的功能時是 nil。
func (e *Engine) Host(s config.Settings) *control.Client {
	if e.HostToken == "" {
		return nil
	}
	addr, _ := e.HostAddress(s)
	newer := e.NewRelease()
	return &control.Client{Address: net.JoinHostPort(addr, strconv.Itoa(e.HostPort)), Token: e.HostToken, HTTP: http.DefaultClient, Lang: e.Speaks(), Chosen: cmp.Or(e.Chosen(), control.NoChoice), Newer: &newer}
}

// NewRelease 是要提醒使用者的 DevDomain 新版。沒有，或使用者略過了，是空白。
func (e *Engine) NewRelease() string {
	if s := e.Release.Status(); s.Newer && !s.Skipped {
		return s.Latest
	}
	return ""
}

// RememberHost 記住偵測到的位址。跟原本不一樣時回傳 true，要重新套用設定才會生效。
func (e *Engine) RememberHost(addr string) (changed bool, err error) {
	old, err := os.ReadFile(e.hostFile())
	if err == nil && strings.TrimSpace(string(old)) == addr {
		return false, nil
	}
	return true, filesys.WriteFile(e.hostFile(), []byte(addr+"\n"), 0o600)
}

// hostPort 是 devdomain-host 開在哪個 port，沒有自動偵測的功能時是 0。
func (e *Engine) hostPort() int {
	if e.HostToken == "" {
		return 0
	}
	return e.HostPort
}

func (e *Engine) env(s config.Settings) caddy.Env {
	addr, detected := e.HostAddress(s)
	out := caddy.Env{
		HostPort: e.hostPort(), Lang: e.Speaks(), Chosen: e.Chosen(),
		HostAddr: addr, ListenHint: hostaddr.ListenHint(detected), HTTPPort: e.HTTPPort, HTTPSPort: e.HTTPSPort, UIPort: e.UIPort, UI: e.UI,
		LogDir: e.LogDir(), PagesDir: e.PagesDir, SitesDir: e.SitesDir,
	}
	if e.UI { // cmd 版沒有常駐的管理程式，沒有人可以當中間層，也沒有人可以替每個目標開 socket
		out.FilterSocket, out.InnerSocket = e.FilterSocket(), e.InnerSocket()
		out.Watched, out.WatchedHosts = e.Watching().targets()
		if e.hostPort() > 0 {
			out.RelayDir = e.RelayDir()
		}
	}
	return out
}

// Targets 是每個目標現在怎樣，用網域的編號和目標找。
func (e *Engine) Targets(ctx context.Context, c config.Config) (map[string]map[string]caddy.Target, error) {
	return e.Caddy.Targets(ctx, c, e.env(c.Settings))
}

func (e *Engine) Render(c config.Config) caddy.Output {
	env := e.env(c.Settings)
	env.Certs = e.certFiles(c)
	return e.Caddy.Render(c, env)
}

// PreviewSite 回傳這筆網域會產生的 Caddyfile，還不會儲存。
func (e *Engine) PreviewSite(c config.Config, site config.Site) string {
	one := config.Config{Settings: c.Settings, Sites: []config.Site{site}}
	config.Normalize(&one)
	env := e.env(c.Settings)
	env.Certs = e.certFiles(one)
	return e.Caddy.RenderSite(one.Sites[0], c.Paused, env)
}

// PrepareCaddyfile 寫出 Caddy 啟動時要讀的檔案。
// 設定檔壞掉時沿用上次的檔案，網域才不會跟著全部斷掉，使用者也還進得去還原。
func (e *Engine) PrepareCaddyfile() error {
	c, err := e.Store.Load()
	if errors.Is(err, config.ErrBroken) {
		if e.Caddy.Saved() {
			return nil
		}
		c, err = config.Default(), nil
	}
	if err != nil {
		return err
	}
	return e.Caddy.Save(e.renderToApply(c))
}

// Change 改設定並馬上套用。Caddy 不接受的話什麼都不會變。
func (e *Engine) Change(ctx context.Context, label *lang.Text, edit func(*config.Config) error) error {
	unlock, err := e.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	old, err := e.Store.Load()
	if err != nil {
		return err
	}
	next := old.Clone()
	if err := edit(&next); err != nil {
		return err
	}
	if err := e.commit(ctx, old, next, label); err != nil {
		return err
	}
	if kind, site := difference(old, next); kind != "" {
		e.Note(ctx, events.Event{Kind: kind, Say: label, Site: site})
	}
	return nil
}

func (e *Engine) commit(ctx context.Context, old, next config.Config, label *lang.Text) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	config.Normalize(&next)
	if ps := append(config.Validate(next, e.ports()), e.ownPort(next)...); len(ps) > 0 {
		return ps
	}
	if e.BeforeApply != nil {
		if err := e.BeforeApply(ctx, next); err != nil {
			return err
		}
	}
	out := e.renderToApply(next)
	running, err := e.Caddy.Apply(ctx, out)
	if err != nil {
		return err
	}
	err = e.Store.Save(next, label)
	if err == nil {
		err = e.Caddy.Save(out)
	}
	if err != nil {
		if running {
			_, back := e.Caddy.Apply(ctx, e.renderToApply(old))
			err = errors.Join(err, back)
		}
		return err
	}
	if usesEdge(old) || usesEdge(next) || !slices.Equal(linked(old), linked(next)) {
		e.tellEdge(ctx, next) // 送不到也算存好了：KeepEdge 會再送，畫面和指令會說還沒生效
	}
	e.unshare(ctx, old, next)
	if running {
		if dir := e.env(next.Settings).RelayDir; dir != "" && e.BeforeApply == nil {
			relay.Wait(ctx, dir, old, next)
		}
		e.waitForCerts(ctx, newDomains(old, next))
		if old.Settings.LogMaxSize != next.Settings.LogMaxSize || old.Settings.LogKeep != next.Settings.LogKeep {
			return e.restartAndWait(ctx) // 記錄檔多大、留幾份，Caddy 只有重新打開時才會看
		}
	}
	return nil
}

// Reapply 重新套用目前的設定，用在本機位址改變之後。
func (e *Engine) Reapply(ctx context.Context) error {
	unlock, err := e.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	return e.reapply(ctx)
}

func (e *Engine) reapply(ctx context.Context) error {
	c, err := e.Store.Load()
	if err != nil {
		return err
	}
	out := e.renderToApply(c)
	if _, err := e.Caddy.Apply(ctx, out); err != nil {
		return err
	}
	return e.Caddy.Save(out)
}

func httpsDomains(c config.Config) []string {
	var out []string
	for _, s := range c.Sites {
		if s.Options.HTTPS != config.HTTPSOff {
			out = append(out, s.Domains...)
		}
	}
	return out
}

func newDomains(old, next config.Config) []string {
	had := httpsDomains(old)
	return slices.DeleteFunc(httpsDomains(next), func(d string) bool { return slices.Contains(had, d) })
}

// waitForCerts 等新網域的憑證簽好。不等的話，使用者新增完馬上打開會看到連線錯誤。
func (e *Engine) waitForCerts(ctx context.Context, domains []string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, d := range domains {
		wg.Go(func() {
			dialer := tls.Dialer{Config: &tls.Config{
				ServerName:         strings.Replace(d, "*", "x", 1),
				InsecureSkipVerify: true, // 只看憑證準備好了沒，不傳任何資料
			}}
			for ctx.Err() == nil {
				conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(e.HTTPSPort)))
				if err == nil {
					conn.Close()
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
	wg.Wait()
}

// SiteInput 是使用者送來的一筆網域。Password 是新密碼的原文，算成雜湊之後就丟掉。
type SiteInput struct {
	config.Site
	Password string
	Position *int // 復原刪除時，放回原本的位置
}

// SaveSite 新增或修改一筆網域。ID 空白代表新增。
func (e *Engine) SaveSite(ctx context.Context, in SiteInput) (config.Site, error) {
	site := in.Site
	if in.Password != "" {
		hash, err := e.Caddy.HashPassword(ctx, in.Password)
		if err != nil {
			return site, lang.T("無法儲存密碼：{why}", err)
		}
		site.Options.PasswordHash = hash
	}
	at := atEnd
	if in.Position != nil {
		at = *in.Position
	}
	id, err := save(ctx, e, e.siteEntry(), site, at)
	if err != nil {
		return site, err
	}
	return e.Site(id)
}

func (e *Engine) Site(key string) (config.Site, error) {
	c, err := e.Store.Load()
	if err != nil {
		return config.Site{}, err
	}
	if i := c.SiteIndex(key); i >= 0 {
		return c.Sites[i], nil
	}
	return config.Site{}, ErrGone
}

func (e *Engine) DeleteSite(ctx context.Context, key string) error {
	s, err := e.Site(key)
	if err != nil {
		return err
	}
	return e.Change(ctx, lang.T("刪除 {name}", s.Title()), func(c *config.Config) error {
		i := c.SiteIndex(s.ID)
		if i < 0 {
			return ErrGone
		}
		c.Sites = slices.Delete(c.Sites, i, i+1)
		return nil
	})
}

// Reorder 調整順序。ids 是新的順序，沒有列到的排在最後。
func (e *Engine) Reorder(ctx context.Context, ids []string) error {
	return e.Change(ctx, lang.T("調整順序"), func(c *config.Config) error {
		place := func(s config.Site) int {
			if i := slices.Index(ids, s.ID); i >= 0 {
				return i
			}
			return len(ids)
		}
		slices.SortStableFunc(c.Sites, func(a, b config.Site) int { return place(a) - place(b) })
		return nil
	})
}

func (e *Engine) PauseSite(ctx context.Context, key string, paused bool) error {
	s, err := e.Site(key)
	if err != nil {
		return err
	}
	return e.Change(ctx, pick(paused, lang.T("暫停 {name}", s.Title()), lang.T("啟動 {name}", s.Title())), func(c *config.Config) error {
		i := c.SiteIndex(s.ID)
		if i < 0 {
			return ErrGone
		}
		// 匯入之後還沒選資料夾的。空白是 sites 最上層，不擋的話會打開別的東西
		if !paused && e.Host(c.Settings) != nil && slices.ContainsFunc(c.Sites[i].Actions(), func(a *config.Action) bool { return a.HasFolder() && a.Folder == "" }) {
			return config.Problems{config.NewProblem(s.ID, "folder", lang.T("{name} 尚未選擇資料夾", s.Title()))}
		}
		c.Sites[i].Paused = paused
		c.Sites[i].Rev++
		return nil
	})
}

func (e *Engine) PauseAll(ctx context.Context, paused bool) error {
	return e.Change(ctx, pick(paused, lang.T("全部暫停"), lang.T("全部啟動")), func(c *config.Config) error {
		c.Paused = paused
		return nil
	})
}

func pick(paused bool, yes, no *lang.Text) *lang.Text {
	if paused {
		return yes
	}
	return no
}

func (e *Engine) SaveSettings(ctx context.Context, s config.Settings) error {
	label := lang.T("修改設定")
	if c, err := e.Store.Load(); err == nil { // 讀不出來的話，下面會說明
		s.Unmask(c.Settings) // 網頁拿到的是記號
		if err := e.checkMail(ctx, c.Settings, s); err != nil {
			return err
		}
		next := config.Config{Settings: s}.Clone()
		config.Normalize(&next) // 寫法不一樣、意思一樣的不算改
		label = labelOf(c.Settings, next.Settings)
	}
	return e.Change(ctx, label, func(c *config.Config) error {
		s.Unmask(c.Settings) // 等鎖的時候可能又改過
		c.Settings = s
		return nil
	})
}

// ResetSettings 把整體設定換回預設值，網域留著。
func (e *Engine) ResetSettings(ctx context.Context) error {
	return e.Change(ctx, lang.T("重設設定"), func(c *config.Config) error {
		c.Settings = config.DefaultSettings().KeepMail(c.Settings) // 收信的在「信件」頁設定，不在「設定」頁
		return nil
	})
}

// ResetAll 清掉所有網域和設定。憑證不動，不然每台電腦要重新信任一次。
func (e *Engine) ResetAll(ctx context.Context) error {
	return e.replace(ctx, lang.T("全部重設"), func(config.Config) config.Config { return config.Default() })
}

func (e *Engine) Restore(ctx context.Context, id string) error {
	history, err := e.Store.History()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(history, func(h config.Entry) bool { return h.ID == id })
	if i < 0 {
		return config.ErrNoEntry
	}
	c, err := e.Store.At(id)
	if err != nil {
		return err
	}
	return e.replace(ctx, history[i].Restored(), func(config.Config) config.Config { return c })
}

// Imported 是匯入的結果。
type Imported struct {
	Added   int      `json:"added"`
	Skipped []string `json:"skipped"` // 已經有的網域，沒有動
	Waiting []string `json:"waiting"` // 匯出檔不含密碼和 token，先暫停等使用者重新填

	Forwards int      `json:"forwards"` // 加了幾筆轉送
	Held     []string `json:"held"`     // 先暫停的轉送，要使用者看過才開
}

// Merge 只加進現在沒有的網域，已經有的和整體設定都不動。
func (e *Engine) Merge(ctx context.Context, c config.Config) (got Imported, err error) {
	err = e.Change(ctx, lang.T("加入匯入的設定"), func(current *config.Config) error {
		waiting, held := c.Refill(*current), c.HoldForwards(*current)
		got = Imported{Skipped: []string{}, Waiting: []string{}, Held: []string{}}
		for _, s := range c.Sites {
			if slices.ContainsFunc(s.Domains, func(d string) bool { return current.SiteIndex(d) >= 0 }) {
				got.Skipped = append(got.Skipped, s.Title())
				continue
			}
			if s.ID == "" || current.SiteIndex(s.ID) >= 0 {
				s.ID = config.NewID()
			}
			s.Rev = 1
			current.Sites = append(current.Sites, s)
			got.Added++
			if slices.Contains(waiting, s.Title()) {
				got.Waiting = append(got.Waiting, s.Title())
			}
		}
		for _, f := range c.Forwards {
			if slices.ContainsFunc(current.Forwards, f.Same) {
				got.Skipped = append(got.Skipped, f.Title())
				continue
			}
			f.ID, f.Rev = config.NewID(), 1
			current.Forwards = append(current.Forwards, f)
			got.Forwards++
			if slices.Contains(held, f.Title()) {
				got.Held = append(got.Held, f.Title())
			}
		}
		if got.Added+got.Forwards == 0 {
			return errNothingNew
		}
		return nil
	})
	return got, err
}

var errNothingNew = lang.T("所有項目都已存在，沒有可加入的項目")

// Import 整份換成匯出檔的內容。
func (e *Engine) Import(ctx context.Context, c config.Config) (got Imported, err error) {
	seen := map[string]bool{}
	for i := range c.Sites {
		if id := c.Sites[i].ID; id == "" || seen[id] {
			c.Sites[i].ID = config.NewID()
		}
		seen[c.Sites[i].ID] = true
	}
	for i := range c.Forwards {
		if id := c.Forwards[i].ID; id == "" || seen[id] {
			c.Forwards[i].ID = config.NewID()
		}
		seen[c.Forwards[i].ID] = true
	}
	got = Imported{Added: len(c.Sites), Skipped: []string{}, Forwards: len(c.Forwards)}
	err = e.replace(ctx, lang.T("匯入設定"), func(current config.Config) config.Config {
		got.Waiting, got.Held = c.Refill(current), c.HoldForwards(current)
		return c
	})
	return got, err
}

// replace 換掉整份設定。目前的設定檔壞掉時也能用，不然就沒辦法還原了。
func (e *Engine) replace(ctx context.Context, label *lang.Text, change func(current config.Config) config.Config) error {
	unlock, err := e.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	old, err := e.Store.Load()
	if errors.Is(err, config.ErrBroken) {
		old, err = config.Default(), nil
	}
	if err != nil {
		return err
	}
	next := change(old)
	// 版本號要比目前的大，開著的編輯視窗才會發現內容換過了。
	for i := range next.Sites {
		if j := old.SiteIndex(next.Sites[i].ID); j >= 0 {
			next.Sites[i].Rev = max(next.Sites[i].Rev, old.Sites[j].Rev) + 1
		}
	}
	for i := range next.Forwards {
		f := &next.Forwards[i]
		if j := slices.IndexFunc(old.Forwards, func(x config.Forward) bool { return x.ID == f.ID }); j >= 0 {
			f.Rev = max(f.Rev, old.Forwards[j].Rev) + 1
		}
	}
	if err := e.commit(ctx, old, next, label); err != nil {
		return err
	}
	e.Note(ctx, events.Event{Kind: events.Restored, Say: label})
	return nil
}

// StopLaterCommand 是 Restart 在 cmd 版用的內部指令，不給使用者直接執行。
const StopLaterCommand = "stop-later"

// startsWithin 是最多等 Caddy 多久重新打開。
const startsWithin = 20 * time.Second

// Restart 讓 Caddy 結束。看守的程式（或 container 的重啟設定）會馬上再開起來。
func (e *Engine) Restart(ctx context.Context) error {
	if err := e.stopCaddy(ctx); err != nil {
		return err
	}
	e.Note(ctx, events.Event{Kind: events.Caddy, Say: lang.T("重新啟動 Caddy")})
	return nil
}

// restartAndWait 重新啟動 Caddy，開好才回來。不等的話，這時候打開網站會連不上。
func (e *Engine) restartAndWait(ctx context.Context) error {
	wait := func(context.Context) error { return nil }
	if e.NextStart != nil {
		wait = e.NextStart()
	}
	if err := e.Restart(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, startsWithin)
	defer cancel()
	wait(ctx) // 等不到也已經存好了，畫面會說 Caddy 現在怎樣
	return nil
}

func (e *Engine) stopCaddy(ctx context.Context) error {
	if e.UI {
		return e.Caddy.Stop(ctx)
	}
	// cmd 版裡 Caddy 一結束，container 和正在執行的指令都會跟著消失，使用者會看到一段錯誤訊息。
	// 所以留一個小程式在背景晚一點再停，讓這個指令先正常結束。
	if !e.Caddy.Running(ctx) {
		return caddy.ErrDown
	}
	later := exec.Command("/proc/self/exe", StopLaterCommand)
	later.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return later.Start()
}

// StopLater 等一下再讓 Caddy 結束，給 StopLaterCommand 用。
func (e *Engine) StopLater(ctx context.Context) error {
	time.Sleep(time.Second)
	return e.Caddy.Stop(ctx)
}

// Update 下載並換成指定的版本。新版不接受目前的設定時，留在原本的版本。
func (e *Engine) Update(ctx context.Context, version string, progress func(done, total int64)) error {
	if err := e.Caddy.Versions.Install(ctx, version, progress); err != nil {
		return err
	}
	c, err := e.Store.Load()
	if err != nil {
		return err
	}
	if err := e.Caddy.Check(ctx, version, e.Render(c)); err != nil {
		return lang.T("Caddy {version}不接受目前的設定，已保留原本的版本。{why}", version, err)
	}
	if err := e.Caddy.Versions.Switch(version); err != nil {
		return err
	}
	if err := e.stopCaddy(ctx); err != nil && !errors.Is(err, caddy.ErrDown) {
		return err
	}
	e.Note(ctx, events.Event{Kind: events.Caddy, Say: lang.T("將 Caddy 切換到{version}", version)})
	return nil
}
