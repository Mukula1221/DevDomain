package host

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/tray"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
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
	icon := tray.New("DevDomain", c.items, c.primary)
	c.icon = icon
	if o.Only != "" { // 整體測試時不放，才不會在使用者的右下角閃來閃去
		return c
	}
	if err := icon.Show(); err != nil {
		logf("右下角的圖示還沒出現：%v", err)
	}
	return c
}

// watch 在從 DevDomain 啟動的 server 自己停掉時跳通知。這些 server 沒有視窗，不說就不會知道。
func (c *corner) watch(ended <-chan struct{}) {
	told := map[string]bool{}
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ended:
		}
		s, err := c.client.State(c.ctx)
		if err != nil {
			continue
		}
		for _, p := range s.Projects {
			for _, f := range p.Failures {
				if f.Ran && !told[f.Job] { // 還沒打開過就失敗的，啟動的人已經會看到
					told[f.Job] = true
					c.icon.Notify(stopped(p, f), c.how(p, f), c.look(p, ""))
				}
			}
		}
	}
}

func stopped(p registry.ProjectState, f registry.Failure) string {
	if len(p.Servers) == 1 {
		return p.Name + " 自己停掉了"
	}
	return fmt.Sprintf("%s 的%s自己停掉了", p.Name, registry.Before(registry.After(p.ServerTitle(view.ServerOf(p, f.Path)))))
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
		return err.Error(), c.look(p, "")
	}
	if c.o.UIPort == 0 {
		return e.Message + "。" + view.FixCommand(e, p.Name) + "。", nil
	}
	switch e.Code {
	case registry.NoCommand:
		return e.Message + "。點這裡填啟動指令。", c.look(p, "/settings?edit=command")
	case registry.NothingToStart:
		return e.Message + "。點這裡改設定。", c.look(p, "/settings?edit=start")
	}
	return e.Message + "。點這裡打開專案。", c.look(p, "")
}

func (c *corner) how(p registry.ProjectState, f registry.Failure) string {
	if c.o.UIPort == 0 {
		return "看原因：" + view.LogsCommand(p, f)
	}
	return "點這裡看原因。"
}

func (c *corner) items() []tray.Item {
	s, err := c.client.State(c.ctx)
	if err != nil || c.closing.Load() || c.ctx.Err() != nil {
		return []tray.Item{{Text: "正在關掉"}}
	}
	return menuOf(s, actions{home: c.home, quit: c.quit, open: c.open, start: c.start})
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
		logf("%v", err)
		return
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", cmp.Or(u.Port(), "443")), 2*time.Second)
	if err != nil {
		c.icon.Notify("DevDomain 的 container 沒有在跑", `先開 Docker 或 Podman，再到 DevDomain 的資料夾執行 .\devdomain up。`, nil)
		return
	}
	conn.Close()
	if err := c.browse(address); err != nil {
		logf("%v", err)
		c.icon.Notify("打不開瀏覽器", "請自己打開 "+address, nil)
	}
}

// start 啟動專案，好了或失敗時跳通知。
func (c *corner) start(p registry.ProjectState) {
	failed := func(why string, click func()) {
		if c.ctx.Err() == nil {
			c.icon.Notify(p.Name+" 沒有啟動成功", why, click)
		}
	}
	var got view.StartAnswer
	if err := c.client.Call(c.ctx, "POST", "start", map[string]any{"project": p.ID, "copy": p.Now}, &got); err != nil {
		failed(c.wayOut(p, err))
		return
	}
	ready := false
	last, failures, err := view.Follow(func() (view.State, error) { return c.client.State(c.ctx) }, p.ID, p.Now, got.Started, func(_ registry.ProjectState, _, state string) { ready = ready || state == "running" })
	switch {
	case err != nil:
		failed(err.Error(), c.look(p, ""))
	case len(failures) > 0:
		failed(c.reason(last, failures), c.look(p, ""))
	case ready:
		_, at, _ := inUse(last)
		address := view.State{HTTPSPort: c.o.HTTPSPort}.Address(last, last.Now, at)
		c.icon.Notify(p.Name+" 好了", "點這裡打開 "+address, func() { c.open(address) })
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
	return view.Join(failures, func(f registry.Failure) string { return view.Headline(p, f) }) + "。" + how
}

// quit 問過之後關掉整個 DevDomain，跟執行 devdomain down 一樣。
func (c *corner) quit() {
	if !c.asking.CompareAndSwap(false, true) { // 已經在問了
		return
	}
	defer c.asking.Store(false)
	text := "要關掉 DevDomain 嗎？\n\n全部的網域都會打不開。"
	if s, err := c.client.State(c.ctx); err == nil && s.Ours() > 0 {
		text += fmt.Sprintf("從 DevDomain 啟動的 %d 個 server 也會停掉。", s.Ours())
	}
	if !c.icon.Ask("DevDomain", text+"\n要再用的時候，到 DevDomain 的資料夾執行 .\\devdomain up。") {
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
	logf("沒有關成功：%v", err)
	c.closing.Store(false)
	c.icon.Notify("沒有關成功", `到 DevDomain 的資料夾執行 .\devdomain down 可以看到原因。`, nil)
}

// actions 是右下角的清單可以做的事。
type actions struct {
	home, quit func()
	open       func(url string)
	start      func(registry.ProjectState)
}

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
			active = append(active, tray.Item{Text: p.Name, Detail: detail, Icon: tray.Globe, Do: func() { do.open(url) }})
		}
		if len(p.Missing) > 0 {
			what := ""
			if len(serversIn(p, p.Now)) > 0 { // 有些已經在跑了，要說明會開哪一個
				what = view.Join(p.Missing, func(path string) string { return p.ServerTitle(view.ServerOf(p, path)) })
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
		block(tray.Item{Text: "打開 DevDomain", Icon: tray.Window, Do: do.home})
	}
	if len(active) > 0 {
		block(append([]tray.Item{{Text: "在跑的專案"}}, active...)...)
	}
	if len(idle) > 0 {
		block(tray.Item{Text: "啟動專案", Icon: tray.Play, More: idle})
	}
	block(tray.Item{Text: "關掉 DevDomain", Icon: tray.Power, Do: do.quit})
	return out
}

func serversIn(p registry.ProjectState, key string) []registry.CopyServer {
	if i := slices.IndexFunc(p.Copies, func(c registry.Copy) bool { return c.Key == key }); i >= 0 {
		return p.Copies[i].Servers
	}
	return nil
}

// inUse 說明專案現在用哪一份，還有打開它要看哪個 server。沒有在跑，也沒有改用別台主機時，up 是 false。
func inUse(p registry.ProjectState) (detail string, at registry.Server, up bool) {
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
		return "別台主機", at, up
	}
	has := func(state string) bool {
		return slices.ContainsFunc(now, func(x registry.CopyServer) bool { return x.State == state })
	}
	switch {
	case has("running"):
		i := slices.IndexFunc(p.Copies, func(c registry.Copy) bool { return c.Key == p.Now })
		return p.Copies[i].Title, at, up
	case has("starting"):
		return "啟動中", at, up
	}
	return "停止中", at, up
}
