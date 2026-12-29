package host

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/tray"
	"devdomain/internal/host/upgrade"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// corner 接上右下角的圖示和清單上的動作。跟指令一樣透過 API 做事，規則才會一致。
type corner struct {
	ctx    context.Context
	o      control.Options
	client *control.Client
	icon   interface {
		Notify(title, text string, click func())
		Ask(title, text string) bool
		Close()
	}
	browse  func(url string) error
	asking  atomic.Bool
	closing atomic.Bool
}

// showIcon 在右下角放圖示。放不上去也不影響其他功能。
func showIcon(ctx context.Context, o control.Options) *corner {
	c := &corner{ctx: ctx, o: o, client: control.Local(o), browse: tray.Open}
	c.client.By = events.Tray
	icon := tray.New("DevDomain", c.items, c.primary)
	c.icon = icon
	if o.Only != "" { // 整體測試時不放，才不會在使用者的右下角閃來閃去
		return c
	}
	if err := icon.Show(); err != nil {
		logf("右下角的圖示還沒出現：{why}", err)
	}
	return c
}

// own 是圖示和通知要用的語言：使用者在管理畫面選的，沒有選就用系統的。
func (c *corner) own() lang.Code { return cmp.Or(c.o.Chosen(), c.o.System) }

func (c *corner) say(source string, args ...any) string { return lang.T(source, args...).In(c.own()) }

func (c *corner) state() (view.State, error) { return c.client.In(c.own()).State(c.ctx) }

// watch 在從 DevDomain 啟動的 server 自己停掉，還有更新完成時跳通知。這些事沒有視窗，不說就不會知道。
func (c *corner) watch(ended <-chan struct{}, upgraded <-chan view.Upgrade) {
	told := map[string]bool{}
	for {
		select {
		case <-c.ctx.Done():
			return
		case u := <-upgraded:
			if u.Step == upgrade.Failed {
				c.icon.Notify(c.say("更新沒有成功，還在用 {version}", c.o.Version), u.In(c.own()), c.versions())
			} else {
				c.icon.Notify(c.say("已經更新到 {version}", u.To), "", c.versions())
			}
			continue
		case <-ended:
		}
		s, err := c.state()
		if err != nil {
			continue
		}
		for _, p := range s.Projects {
			for _, f := range p.Failures {
				if f.Ran && !told[f.Job] { // 還沒打開過就失敗的，啟動的人已經會看到
					told[f.Job] = true
					c.icon.Notify(stopped(p, f).In(c.own()), c.how(p, f), c.look(p, ""))
				}
			}
		}
	}
}

// versions 打開看得到版本的那一頁。cmd 版沒有管理畫面可以打開。
func (c *corner) versions() func() {
	if c.o.UIPort == 0 {
		return nil
	}
	return func() { c.open(c.page() + "/settings/version") }
}

// update 問過之後更新 DevDomain。下載要一段時間，做到哪裡看管理畫面，好了會跳通知。
func (c *corner) update(version string) {
	if !c.asking.CompareAndSwap(false, true) { // 已經在問了
		return
	}
	defer c.asking.Store(false)
	what := c.say("網域會中斷幾秒。")
	if s, err := c.state(); err == nil && s.Ours() > 0 {
		what = c.say("網域會中斷幾秒，從 DevDomain 啟動的{n}個伺服器會重新啟動。", s.Ours())
	}
	if !c.icon.Ask("DevDomain", c.say("要更新到 {version} 嗎？", version)+"\n\n"+what) {
		return
	}
	if err := c.client.In(c.own()).Call(c.ctx, "POST", "update", map[string]string{"version": version}, nil); err != nil {
		c.icon.Notify(c.say("更新沒有成功，還在用 {version}", c.o.Version), lang.Say(c.own(), err), c.versions())
		return
	}
	c.icon.Notify(c.say("正在更新到 {version}", version), c.say("好了會再通知。"), c.versions())
}

func stopped(p registry.ProjectState, f registry.Failure) *lang.Text {
	if len(p.Servers) == 1 {
		return lang.T("{server}自己停掉了", p.Name)
	}
	return lang.T("{name}的{server}自己停掉了", p.Name, p.ServerTitle(view.ServerOf(p, f.Path)))
}

// look 是點失敗的通知要做的事：打開那個專案，首頁看到的可能是別的。cmd 版沒有管理畫面可以打開。
func (c *corner) look(p registry.ProjectState, tab string) func() {
	if c.o.UIPort == 0 {
		return nil
	}
	return func() { c.open(c.page() + "/project/" + p.ID + tab) }
}

// wayOut 是不能啟動時通知要寫什麼、點了去哪裡。改設定就會好的，直接到要改的地方。
func (c *corner) wayOut(p registry.ProjectState, err error) (text string, click func()) {
	var e *reply.Error
	if !errors.As(err, &e) || e.Project == "" {
		return lang.Say(c.own(), err), c.look(p, "")
	}
	if c.o.UIPort == 0 {
		return c.say("{why}。{fix}。", e, view.FixCommand(e, p.Name)), nil
	}
	switch e.Code {
	case registry.NoCommand:
		return c.say("{why}。點這裡填啟動指令。", e), c.look(p, "/settings?edit=command")
	case registry.NothingToStart:
		return c.say("{why}。點這裡改設定。", e), c.look(p, "/settings?edit=start")
	}
	return c.say("{why}。點這裡打開專案。", e), c.look(p, "")
}

func (c *corner) how(p registry.ProjectState, f registry.Failure) string {
	if c.o.UIPort == 0 {
		return c.say("看原因：{command}", view.LogsCommand(p, f))
	}
	return c.say("點這裡看原因。")
}

func (c *corner) items() []tray.Item {
	s, err := c.state()
	if err != nil || c.closing.Load() || c.ctx.Err() != nil {
		return []tray.Item{{Text: c.say("正在關掉")}}
	}
	return menuOf(s, actions{home: c.home, quit: c.quit, open: c.open, start: c.start, update: c.update, lang: c.own()})
}

// primary 是左鍵要做的事。cmd 版沒有管理畫面，正在關掉時打開也沒用，改成跳清單。
func (c *corner) primary() func() {
	if c.o.UIPort == 0 || c.closing.Load() {
		return nil
	}
	return c.home
}

func (c *corner) page() string { return "http://localhost:" + strconv.Itoa(c.o.UIPort) }

func (c *corner) home() { c.open(c.page()) }

// open 打開網頁。container 沒在跑時要說明，不然只會看到瀏覽器說連不上。
func (c *corner) open(address string) {
	u, err := url.Parse(address)
	if err != nil {
		logf("{why}", err)
		return
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", cmp.Or(u.Port(), "443")), 2*time.Second)
	if err != nil {
		c.icon.Notify(c.say("DevDomain 的 container 沒有在跑"), c.say("先開 Docker 或 Podman，再到 DevDomain 的資料夾執行 {command}。", `.\devdomain up`), nil)
		return
	}
	conn.Close()
	if err := c.browse(address); err != nil {
		logf("{why}", err)
		c.icon.Notify(c.say("打不開瀏覽器"), c.say("請自己打開{address}", address), nil)
	}
}

// start 啟動專案，好了或失敗時跳通知。
func (c *corner) start(p registry.ProjectState) {
	failed := func(why string, click func()) {
		if c.ctx.Err() == nil {
			c.icon.Notify(c.say("{server}沒有啟動成功", p.Name), why, click)
		}
	}
	var got view.StartAnswer
	if err := c.client.In(c.own()).Call(c.ctx, "POST", "start", map[string]any{"project": p.ID, "copy": p.Now}, &got); err != nil {
		failed(c.wayOut(p, err))
		return
	}
	ready := false
	last, failures, err := view.Follow(func() (view.State, error) { return c.state() }, p.ID, p.Now, got.Started, func(_ registry.ProjectState, _, state string) { ready = ready || state == "running" })
	switch {
	case err != nil:
		failed(lang.Say(c.own(), err), c.look(p, ""))
	case len(failures) > 0:
		failed(c.reason(last, failures), c.look(p, ""))
	case ready:
		_, at, _ := inUse(last)
		address := view.State{HTTPSPort: c.o.HTTPSPort}.Address(last, last.Now, at)
		c.icon.Notify(c.say("{name}好了", p.Name), c.say("點這裡打開{address}", address), func() { c.open(address) })
	}
}

// reason 是啟動失敗的通知要寫什麼。
func (c *corner) reason(p registry.ProjectState, failures []registry.Failure) string {
	if f := failures[0]; len(failures) == 1 && len(f.Lines) == 1 && f.Code == 0 { // 還沒執行就知道原因
		return f.Lines[0]
	}
	how := c.how(p, failures[0])
	if len(p.Servers) == 1 { // 標題已經說是哪個專案了
		return how
	}
	return c.say("{what}。{how}", view.Join(failures, func(f registry.Failure) *lang.Text { return view.Headline(p, f) }), how)
}

// quit 問過之後關掉整個 DevDomain，跟執行 devdomain down 一樣。
func (c *corner) quit() {
	if !c.asking.CompareAndSwap(false, true) { // 已經在問了
		return
	}
	defer c.asking.Store(false)
	what := c.say("全部的網域都會打不開。")
	if s, err := c.state(); err == nil && s.Ours() > 0 {
		what = c.say("全部的網域都會打不開，從 DevDomain 啟動的{n}個伺服器也會停掉。", s.Ours())
	}
	if !c.icon.Ask("DevDomain", c.say("要關掉 DevDomain 嗎？")+"\n\n"+what+"\n"+c.say("要再用的時候，到 DevDomain 的資料夾執行 {command}。", `.\devdomain up`)) {
		return
	}
	c.closing.Store(true)
	cmd := runner.Background(runner.Quote(filepath.Join(filepath.Dir(c.o.Dir), "devdomain.cmd")) + " down")
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	err := cmd.Run()
	if c.ctx.Err() != nil {
		return
	}
	// 順利的話，自己會先被關掉，不會走到這裡
	logf("沒有關成功：{why}", err)
	c.closing.Store(false)
	c.icon.Notify(c.say("沒有關成功"), c.say("到 DevDomain 的資料夾執行 {command} 可以看到原因。", `.\devdomain down`), nil)
}

// actions 是右下角的清單可以做的事。
type actions struct {
	home, quit func()
	open       func(url string)
	start      func(registry.ProjectState)
	update     func(version string)
	lang       lang.Code
}

func (a actions) say(source string, args ...any) string { return lang.T(source, args...).In(a.lang) }

// menuOf 從專案的狀態決定清單上有哪些項目。
func menuOf(s view.State, do actions) []tray.Item {
	var active, idle, out []tray.Item
	for _, p := range s.Projects {
		if p.Off {
			continue
		}
		detail, at, up := inUse(p)
		if up {
			url := s.Address(p, p.Now, at)
			active = append(active, tray.Item{Text: p.Name, Detail: detail.In(do.lang), Icon: tray.Globe, Do: func() { do.open(url) }})
		}
		if len(p.Missing) > 0 {
			what := ""
			if len(serversIn(p, p.Now)) > 0 { // 有些已經在跑了，要說明會開哪一個
				what = view.Join(p.Missing, func(path string) *lang.Text { return p.ServerTitle(view.ServerOf(p, path)) }).In(do.lang)
			}
			idle = append(idle, tray.Item{Text: p.Name, Detail: what, Do: func() { do.start(p) }})
		}
	}
	block := func(items ...tray.Item) {
		if len(out) > 0 {
			out = append(out, tray.Item{})
		}
		out = append(out, items...)
	}
	if s.UIPort != 0 {
		block(tray.Item{Text: do.say("打開 DevDomain"), Icon: tray.Window, Do: do.home})
	}
	if len(active) > 0 {
		block(append([]tray.Item{{Text: do.say("在跑的專案")}}, active...)...)
	}
	if len(idle) > 0 {
		block(tray.Item{Text: do.say("啟動專案"), Icon: tray.Play, More: idle})
	}
	last := []tray.Item{{Text: do.say("關掉 DevDomain"), Icon: tray.Power, Do: do.quit}}
	switch u := s.Update; {
	case u.Step == upgrade.Downloading, u.Step == upgrade.Pulling, u.Step == upgrade.Switching:
		last = slices.Insert(last, 0, tray.Item{Text: do.say("正在更新到 {version}", u.To)})
	case u.Newer != "" && u.Cannot == "":
		last = slices.Insert(last, 0, tray.Item{Text: do.say("更新到 {version}", u.Newer), Icon: tray.Update, Do: func() { do.update(u.Newer) }})
	}
	block(last...)
	return out
}

func serversIn(p registry.ProjectState, key string) []registry.CopyServer {
	if i := slices.IndexFunc(p.Copies, func(c registry.Copy) bool { return c.Key == key }); i >= 0 {
		return p.Copies[i].Servers
	}
	return nil
}

// inUse 說明專案現在用哪一份，還有打開它要看哪個 server。沒有在跑，也沒有改用別台主機時，up 是 false。
func inUse(p registry.ProjectState) (detail *lang.Text, at registry.Server, up bool) {
	now := serversIn(p, p.Now)
	in := func(list []registry.CopyServer, s registry.Server) bool {
		return slices.ContainsFunc(list, func(x registry.CopyServer) bool { return x.Path == s.Path })
	}
	// 專案的網域打得開就用專案的，不然用第一個打得開的 server
	for _, s := range p.Servers {
		// 分支沒開的會用主資料夾的
		if usable := s.Away || in(now, s) || in(serversIn(p, "main"), s); usable && (!up || s.Label == "") {
			at, up = s, true
		}
	}
	if len(now) == 0 {
		return lang.T("別台主機"), at, up
	}
	has := func(state string) bool {
		return slices.ContainsFunc(now, func(x registry.CopyServer) bool { return x.State == state })
	}
	switch {
	case has("running"):
		i := slices.IndexFunc(p.Copies, func(c registry.Copy) bool { return c.Key == p.Now })
		return lang.Raw(p.Copies[i].Title), at, up
	case has("starting"):
		return lang.T("啟動中"), at, up
	}
	return lang.T("停止中"), at, up
}
