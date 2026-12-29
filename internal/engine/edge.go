package engine

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/lang"
)

// ErrNoForward 是要改的那一筆不見了。
var ErrNoForward = lang.T("找不到這筆轉送，可能已經刪掉了")

// EdgeSocket 是沒有 devdomain-host 時，管理程式自己跑轉送和收信用的。只有 container 裡面連得到。
func (e *Engine) EdgeSocket() string { return filepath.Join(e.RunDir, "edge.sock") }

// Edge 是執行轉送和收信的那一邊：電腦上的 devdomain-host，或 container 裡的管理程式。
// 直接用 docker compose 開的 cmd 版兩個都沒有，是 nil。
func (e *Engine) Edge(s config.Settings) *control.Client {
	if host := e.Host(s); host != nil {
		return host
	}
	if !e.UI {
		return nil
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", e.EdgeSocket())
	}
	return &control.Client{Address: "edge", HTTP: &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}, Lang: e.Speaks()}
}

// EdgePlan 是要請那一邊照著做的。有憑證還沒準備好時，err 是原因，其他的照樣可以送。
func (e *Engine) EdgePlan(c config.Config) (p edge.Plan, err error) {
	s := c.Settings
	p = edge.Plan{
		Forwards: c.Forwards, Recent: s.ForwardRecent, Grace: s.GracePeriod, Certs: map[string]edge.Cert{},
		Mail: edge.Mail{On: s.MailOn, Port: s.MailPort, Keep: s.MailKeep, MaxSize: s.MailMaxSize, TLS: s.MailTLS, Notify: s.MailNotify},
	}
	need := func(domain string) {
		if _, ok := p.Certs[domain]; ok {
			return
		}
		cert, why := e.certFor(domain, s)
		if why != nil {
			err = cmp.Or(err, why)
			return
		}
		p.Certs[domain] = cert
	}
	for _, f := range c.Forwards {
		if f.Secure() && !f.Paused {
			need(f.Options.CertDomain)
		}
	}
	if s.MailOn && s.MailTLS {
		need("")
	}
	return p, err
}

// edgeLimit 是最多等那一邊多久。
const edgeLimit = 3 * time.Second

// SyncEdge 看那一邊是不是照著目前的設定，不一樣就再送一次。
func (e *Engine) SyncEdge(ctx context.Context) error {
	c, err := e.Store.Load()
	if err != nil {
		return err // 設定檔壞掉時不能送，會把轉送全部關掉
	}
	client := e.Edge(c.Settings)
	if client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, edgeLimit)
	defer cancel()
	var now edge.Revision
	if err := client.Call(ctx, http.MethodGet, "edge/revision", nil, &now); err != nil {
		return err
	}
	if p, why := e.EdgePlan(c); now.Revision == p.Revision() {
		return why
	}
	// 拿著鎖再讀一次，才不會剛好蓋掉別人存的
	unlock, err := e.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if c, err = e.Store.Load(); err != nil {
		return err
	}
	return e.tellEdge(ctx, c)
}

func (e *Engine) tellEdge(ctx context.Context, c config.Config) error {
	client := e.Edge(c.Settings)
	if client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, edgeLimit)
	defer cancel()
	p, why := e.EdgePlan(c)
	return errors.Join(client.Call(ctx, http.MethodPut, "edge", p, nil), why)
}

// syncEvery 是隔多久比對一次。
const syncEvery = 5 * time.Second

// KeepEdge 一直讓那一邊照著目前的設定，直到 ctx 結束。devdomain-host 重開過、憑證快到期，都是從這裡補上。
// failed 在原因改變時呼叫，同一個原因不會一直說。
func (e *Engine) KeepEdge(ctx context.Context, failed func(error)) {
	last := ""
	for {
		err := e.SyncEdge(ctx)
		if errors.Is(err, control.ErrDown) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrNoCert) || errors.Is(err, config.ErrBroken) {
			err = nil // 還沒開好，或畫面上已經說明了
		}
		now := ""
		if err != nil {
			now = err.Error()
		}
		if now != "" && now != last && ctx.Err() == nil {
			failed(err)
		}
		last = now
		select {
		case <-ctx.Done():
			return
		case <-time.After(syncEvery):
		}
	}
}

// usesEdge 是有沒有東西要那一邊做。
func usesEdge(c config.Config) bool { return len(c.Forwards) > 0 || c.Settings.MailOn }

// ownPort 是跟 devdomain-host 搶 port 的那一筆。
func (e *Engine) ownPort(c config.Config) (ps config.Problems) {
	host := e.hostPort()
	if host == 0 {
		return nil
	}
	for _, f := range c.Forwards {
		if !f.Paused && f.Port == host {
			ps = append(ps, config.NewProblem(f.ID, "port", lang.T("{port}是 DevDomain 自己的 port，請換一個", f.Port)))
		}
	}
	if s := c.Settings; s.MailOn && s.MailPort == host {
		ps = append(ps, config.NewProblem("", "settings.mailPort", lang.T("{port}是 DevDomain 自己的 port，請換一個", s.MailPort)))
	}
	return ps
}

// usual 是哪個專案平常用這個 port，說明成一句話。沒有就是 nil。
// 問不到的話不檢查，真的撞到時畫面會說。
func (e *Engine) usual(ctx context.Context, s config.Settings, port int) *lang.Text {
	host := e.Host(s)
	if host == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, edgeLimit)
	defer cancel()
	state, err := host.State(ctx)
	if err != nil {
		return nil
	}
	for _, p := range state.Projects {
		if !p.Off && slices.ContainsFunc(p.Servers, func(x registry.Server) bool { return x.Port == port }) {
			return lang.T("{port}是專案{name}平常的 port", port, p.Name)
		}
	}
	return nil
}

// checkMail 檢查收信的設定。old 是原本的，沒有動到的不擋。
func (e *Engine) checkMail(ctx context.Context, old, s config.Settings) error {
	if !s.MailOn || (old.MailOn && old.MailPort == s.MailPort) {
		return nil
	}
	why := ErrNoMail
	if e.Edge(s) != nil {
		why = e.usual(ctx, s, s.MailPort)
	}
	if why == nil {
		return nil
	}
	return config.Problems{config.NewProblem("", "settings.mailPort", why)}
}

// SetMail 開始或停止收信。
func (e *Engine) SetMail(ctx context.Context, on bool) error {
	c, err := e.Store.Load()
	if err != nil {
		return err
	}
	next := c.Settings
	next.MailOn = on
	if err := e.checkMail(ctx, c.Settings, next); err != nil {
		return err
	}
	return e.Change(ctx, labelOf(c.Settings, next), func(c *config.Config) error {
		c.Settings.MailOn = on
		return nil
	})
}

// labelOf 是改設定時，變更紀錄和事件要怎麼寫。收信的在「信件」頁改，要看得出來。
func labelOf(old, next config.Settings) *lang.Text {
	switch {
	case old.MailOn != next.MailOn:
		return pick(next.MailOn, lang.T("開始收信"), lang.T("停止收信"))
	case !reflect.DeepEqual(old, next) && reflect.DeepEqual(old, next.KeepMail(old)):
		return lang.T("修改收信的設定")
	}
	return lang.T("修改設定")
}

// ErrNoMail 是沒有人可以收信。
var ErrNoMail = lang.T("這樣啟動的 DevDomain 不能收信")

// ClearMail 刪掉全部的信。
func (e *Engine) ClearMail(ctx context.Context) error {
	client := e.Edge(e.settings())
	if client == nil {
		return ErrNoMail
	}
	if err := client.Call(ctx, http.MethodDelete, "mail", nil, nil); err != nil {
		return err
	}
	e.Note(ctx, events.Event{Kind: events.Removed, Say: lang.T("刪除全部的信")})
	return nil
}

// checkForward 檢查設定檔裡看不出來的：這樣啟動的 DevDomain 做不做得到，port 是不是某個專案要用的。
func (e *Engine) checkForward(ctx context.Context, c config.Config, f config.Forward) error {
	if f.Paused {
		return nil
	}
	var ps config.Problems
	report := func(field string, message *lang.Text) { ps = append(ps, config.NewProblem(f.ID, field, message)) }
	switch {
	case e.Edge(c.Settings) == nil:
		report("port", lang.T("這樣啟動的 DevDomain 不能轉送 port"))
	case e.Host(c.Settings) == nil && f.Options.SSH != "":
		report("options.ssh", lang.T("這樣啟動的 DevDomain 不能透過 SSH"))
	}
	i := slices.IndexFunc(c.Forwards, func(x config.Forward) bool { return x.ID == f.ID })
	fresh := i < 0 || c.Forwards[i].Paused || c.Forwards[i].Port != f.Port || c.Forwards[i].Protocol != f.Protocol // 沒有動 port 的不擋
	if f.Protocol == config.TCP && fresh {
		if why := e.usual(ctx, c.Settings, f.Port); why != nil {
			report("port", why)
		}
	}
	if len(ps) > 0 {
		return ps
	}
	return nil
}

// SaveForward 新增或修改一筆轉送。ID 空白代表新增。
func (e *Engine) SaveForward(ctx context.Context, f config.Forward) (config.Forward, error) {
	adding := f.ID == ""
	if adding {
		f.ID, f.Rev = config.NewID(), 0
	}
	named := config.Config{Forwards: []config.Forward{f}}.Clone()
	config.Normalize(&named)
	label := lang.T("修改 port 轉送「{name}」", named.Forwards[0].Title())
	if adding {
		label = lang.T("新增 port 轉送「{name}」", named.Forwards[0].Title())
	}
	if c, err := e.Store.Load(); err == nil { // 讀不出來的話，下面會說明
		if err := e.checkForward(ctx, c, named.Forwards[0]); err != nil {
			return f, err
		}
	}
	err := e.Change(ctx, label, func(c *config.Config) error {
		if adding {
			f.Rev = 1
			c.Forwards = append(c.Forwards, f)
			return nil
		}
		i := slices.IndexFunc(c.Forwards, func(x config.Forward) bool { return x.ID == f.ID })
		if i < 0 {
			return ErrNoForward
		}
		if c.Forwards[i].Rev != f.Rev {
			return ErrForwardStale
		}
		f.Rev++
		c.Forwards[i] = f
		return nil
	})
	if err != nil {
		return f, err
	}
	return e.Forward(f.ID)
}

// ErrForwardStale 是別的地方同時改了同一筆。
var ErrForwardStale = lang.T("這筆轉送剛剛在別的地方改過了，再試一次")

// Forward 用編號、名稱或 port 找一筆。
func (e *Engine) Forward(key string) (config.Forward, error) {
	c, err := e.Store.Load()
	if err != nil {
		return config.Forward{}, err
	}
	i, err := c.FindForward(key)
	if err != nil {
		return config.Forward{}, err
	}
	return c.Forwards[i], nil
}

// editForward 改其中一筆。edit 回傳 false 是要刪掉。
func (e *Engine) editForward(ctx context.Context, id string, label *lang.Text, edit func(*config.Forward) bool) error {
	return e.Change(ctx, label, func(c *config.Config) error {
		i := slices.IndexFunc(c.Forwards, func(x config.Forward) bool { return x.ID == id })
		if i < 0 {
			return ErrNoForward
		}
		c.Forwards[i].Rev++
		if !edit(&c.Forwards[i]) {
			c.Forwards = slices.Delete(c.Forwards, i, i+1)
		}
		return nil
	})
}

func (e *Engine) DeleteForward(ctx context.Context, id string) error {
	f, err := e.ForwardByID(id)
	if err != nil {
		return err
	}
	return e.editForward(ctx, id, lang.T("刪除 port 轉送「{name}」", f.Title()), func(*config.Forward) bool { return false })
}

func (e *Engine) PauseForward(ctx context.Context, id string, paused bool) error {
	f, err := e.ForwardByID(id)
	if err != nil {
		return err
	}
	if !paused {
		c, err := e.Store.Load()
		if err != nil {
			return err
		}
		f.Paused = false
		if err := e.checkForward(ctx, c, f); err != nil {
			return err
		}
	}
	return e.editForward(ctx, id, pick(paused, lang.T("暫停 port 轉送「{name}」", f.Title()), lang.T("恢復 port 轉送「{name}」", f.Title())), func(f *config.Forward) bool {
		f.Paused = paused
		return true
	})
}

// ForwardByID 只用編號找。
func (e *Engine) ForwardByID(id string) (config.Forward, error) {
	c, err := e.Store.Load()
	if err != nil {
		return config.Forward{}, err
	}
	i := slices.IndexFunc(c.Forwards, func(x config.Forward) bool { return x.ID == id })
	if i < 0 {
		return config.Forward{}, ErrNoForward
	}
	return c.Forwards[i], nil
}
