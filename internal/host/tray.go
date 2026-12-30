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
		logf("系統匣圖示尚未顯示：{why}", err)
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
				c.icon.Notify(c.say("更新失敗，目前仍使用 {version}", c.o.Version), u.In(c.own()), c.versions())
			} else {
				c.icon.Notify(c.say("已更新到 {version}", u.To), "", c.versions())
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

// welcome 在恢復上次執行中的伺服器之後跳一則通知。
func (c *corner) welcome(news <-chan restored) {
	for {
		select {
		case <-c.ctx.Done():
			return
		case got := <-news:
			title := c.say("已恢復{n}個伺服器", got.Ready)
			switch {
			case len(got.Failed) > 0 && got.Waiting > 0:
				title = c.say("已恢復{n}個伺服器，{failed}個失敗，{waiting}個等待中", got.Ready, len(got.Failed), got.Waiting)
			case len(got.Failed) > 0:
				title = c.say("已恢復{n}個伺服器，{failed}個失敗", got.Ready, len(got.Failed))
			}
			text := ""
			if len(got.Failed) > 0 {
				text = c.say("{server}啟動失敗", lang.Join(got.Failed))
			}
			var click func()
			if c.o.UIPort != 0 {
				click = c.home
			}
			c.icon.Notify(title, text, click)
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
	what := c.say("網域會中斷數秒。")
	if s, err := c.state(); err == nil && s.Ours() > 0 {
		what = c.say("網域會中斷數秒，由 DevDomain 啟動的{n}個伺服器會重新啟動。", s.Ours())
	}
	if !c.icon.Ask("DevDomain", c.say("要更新到 {version} 嗎？", version)+"\n\n"+what) {
		return
	}
	if err := c.client.In(c.own()).Call(c.ctx, "POST", "update", map[string]string{"version": version}, nil); err != nil {
		c.icon.Notify(c.say("更新失敗，目前仍使用 {version}", c.o.Version), lang.Say(c.own(), err), c.versions())
		return
	}
	c.icon.Notify(c.say("正在更新到 {version}", version), c.say("完成時會通知。"), c.versions())
}

func stopped(p registry.ProjectState, f registry.Failure) *lang.Text {
	if len(p.Servers) == 1 {
		return lang.T("{server}異常停止", p.Name)
	}
	return lang.T("{name}的{server}異常停止", p.Name, p.ServerTitle(view.ServerOf(p, f.Path)))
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
		return c.say("{why}。點選以填寫啟動指令。", e), c.look(p, "/settings?edit=command")
	case registry.NothingToStart:
		return c.say("{why}。點選以變更設定。", e), c.look(p, "/settings?edit=start")
	}
	return c.say("{why}。點選以開啟專案。", e), c.look(p, "")
}

func (c *corner) how(p registry.ProjectState, f registry.Failure) string {
	if c.o.UIPort == 0 {
		return c.say("檢視原因：{command}", view.LogsCommand(p, f))
	}
	return c.say("點選以檢視原因。")
}

func (c *corner) items() []tray.Item {
	s, err := c.state()
	if err != nil || c.closing.Load() || c.ctx.Err() != nil {
		return []tray.Item{{Text: c.say("正在關閉")}}
	}
	return menuOf(s, actions{home: c.home, quit: c.quit, open: c.open, start: c.start, startGroup: c.startGroup, stopGroup: c.stopGroup, update: c.update, lang: c.own()})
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
		c.icon.Notify(c.say("DevDomain 的 container 未執行"), c.say("請先啟動 Docker 或 Podman，再於 DevDomain 資料夾執行 {command}。", `.\devdomain up`), nil)
		return
	}
	conn.Close()
	if err := c.browse(address); err != nil {
		logf("{why}", err)
		c.icon.Notify(c.say("無法開啟瀏覽器"), c.say("請手動開啟{address}", address), nil)
	}
}

// start 啟動專案，好了或失敗時跳通知。
func (c *corner) start(p registry.ProjectState) {
	failed := func(why string, click func()) {
		if c.ctx.Err() == nil {
			c.icon.Notify(c.say("{server}啟動失敗", p.Name), why, click)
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
		c.icon.Notify(c.say("{name}已就緒", p.Name), c.say("點選以開啟{address}", address), func() { c.open(address) })
	}
}

// startGroup 照順序啟動群組，全部好了，或有失敗的跳通知。
func (c *corner) startGroup(g registry.GroupState) {
	failed := func(why string) { c.icon.Notify(c.say("{server}啟動失敗", g.Name), why, c.home) }
	if err := c.client.In(c.own()).Call(c.ctx, "POST", "group/"+g.ID+"/start", nil, nil); err != nil {
		failed(lang.Say(c.own(), err))
		return
	}
	for {
		s, err := c.state()
		if err != nil { // 正在關掉
			return
		}
		busy := false
		var wrong lang.Words
		for _, p := range s.Projects {
			if !slices.ContainsFunc(g.Members, func(m registry.Member) bool { return m.Project == p.ID }) {
				continue
			}
			for _, x := range serversIn(p, p.Now) {
				busy = busy || (x.State == "starting" && !x.Stuck)
			}
			for _, f := range p.Failures {
				wrong = append(wrong, lang.T("{name}：{what}", p.Name, view.Headline(p, f)))
			}
		}
		switch {
		case busy:
		case len(wrong) > 0:
			failed(wrong.In(c.own()))
			return
		default:
			c.icon.Notify(c.say("{name}已就緒", g.Name), "", c.home)
			return
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *corner) stopGroup(g registry.GroupState) {
	if err := c.client.In(c.own()).Call(c.ctx, "POST", "group/"+g.ID+"/stop", nil, nil); err != nil {
		c.icon.Notify(c.say("無法停止{name}", g.Name), lang.Say(c.own(), err), c.home)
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
	what := c.say("所有網域將無法開啟。")
	if s, err := c.state(); err == nil && s.Ours() > 0 {
		what = c.say("所有網域將無法開啟，由 DevDomain 啟動的{n}個伺服器也會停止。", s.Ours())
	}
	if !c.icon.Ask("DevDomain", c.say("要關閉 DevDomain 嗎？")+"\n\n"+what+"\n"+c.say("要重新啟動時，請在 DevDomain 資料夾執行 {command}。", `.\devdomain up`)) {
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
	logf("關閉失敗：{why}", err)
	c.closing.Store(false)
	c.icon.Notify(c.say("關閉失敗"), c.say("請在 DevDomain 資料夾執行 {command} 檢視原因。", `.\devdomain down`), nil)
}

// actions 是右下角的清單可以做的事。
type actions struct {
	home, quit func()
	open       func(url string)
	start      func(registry.ProjectState)
	startGroup func(registry.GroupState)
	stopGroup  func(registry.GroupState)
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
		block(tray.Item{Text: do.say("開啟 DevDomain"), Icon: tray.Window, Do: do.home})
	}
	if len(active) > 0 {
		block(append([]tray.Item{{Text: do.say("執行中的專案")}}, active...)...)
	}
	lacks := func(g registry.GroupState) bool {
		return slices.ContainsFunc(g.Containers, func(x registry.SupplyState) bool {
			return !x.Waiting && (x.State == "stopped" || x.State == registry.Gone)
		}) || slices.ContainsFunc(s.Projects, func(p registry.ProjectState) bool {
			return !p.Off && len(p.Missing) > 0 && slices.ContainsFunc(g.Members, func(m registry.Member) bool { return m.Project == p.ID })
		})
	}
	var start, stop []tray.Item
	for _, g := range s.Groups {
		if lacks(g) {
			start = append(start, tray.Item{Text: g.Name, Do: func() { do.startGroup(g) }})
		}
		if g.Open {
			stop = append(stop, tray.Item{Text: g.Name, Do: func() { do.stopGroup(g) }})
		}
	}
	var power []tray.Item
	for _, x := range []tray.Item{{Text: do.say("啟動群組"), Icon: tray.Play, More: start}, {Text: do.say("停止群組"), Icon: tray.Stop, More: stop}, {Text: do.say("啟動專案"), Icon: tray.Play, More: idle}} {
		if len(x.More) > 0 {
			power = append(power, x)
		}
	}
	if len(power) > 0 {
		block(power...)
	}
	last := []tray.Item{{Text: do.say("關閉 DevDomain"), Icon: tray.Power, Do: do.quit}}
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
		return lang.T("其他主機"), at, up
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
