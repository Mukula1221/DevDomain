package cli

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/hostaddr"
	"devdomain/internal/term"
	"devdomain/lang"
)

var portUsage = lang.T("port [add <port> <目標>|show|edit|start|pause|rm <port 或名稱>]")

func (a *App) port(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return a.ports(ctx)
	}
	act, ok := map[string]func(context.Context, []string) error{
		"add": a.addPort, "show": a.showPort, "edit": a.editPort, "rm": a.removePort, "delete": a.removePort,
		"start": func(ctx context.Context, args []string) error { return a.pausePort(ctx, args, false) },
		"pause": func(ctx context.Context, args []string) error { return a.pausePort(ctx, args, true) },
		"list":  func(ctx context.Context, _ []string) error { return a.ports(ctx) },
	}[args[0]]
	if !ok {
		return term.Usage(nil)
	}
	return act(ctx, args[1:])
}

// forwardParams 跟網域的參數差在「怎麼分」少一個 cookie，那是網站才有的。
func forwardParams(f *config.Forward) []param {
	ps := params(f)
	for i := range ps {
		if ps[i].name == "balance" {
			ps[i].choices = config.ForwardBalances
		}
	}
	return ps
}

// edgeState 問執行的那一邊現在怎樣。err 是問不到的原因。
func (a *App) edgeState(ctx context.Context) (s edge.State, err error) {
	client := a.Engine.Edge(a.settingsOrDefault())
	if client == nil {
		return s, lang.T("這樣啟動的 DevDomain 不能轉送 port")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err = client.In(a.Lang).Call(ctx, http.MethodGet, "edge", nil, &s)
	return s, err
}

func (a *App) findPort(args []string) (config.Forward, error) {
	if len(args) == 0 {
		return config.Forward{}, term.Usage(lang.T("要寫是哪一筆，port 或名稱都可以。"))
	}
	return a.Engine.Forward(args[0])
}

// portState 是一筆轉送的狀態文字和顏色。
func portState(f config.Forward, s edge.Status, known bool) (*lang.Text, string) {
	switch {
	case f.Paused:
		return lang.T("○ 暫停"), term.Gray
	case !known:
		return lang.T("○ 看不到狀態"), term.Gray
	case s.State != edge.Listening:
		return lang.T("○ 開不起來"), term.Red
	}
	bad := 0
	for _, t := range s.Targets {
		if t.State != "" && t.State != hostaddr.Reachable {
			bad++
		}
	}
	if len(s.Targets) > 0 && bad == len(s.Targets) {
		return lang.T("○ 沒有回應"), term.Yellow
	}
	return lang.T("● 正常"), term.Green
}

func (a *App) ports(ctx context.Context) error {
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if len(c.Forwards) == 0 {
		a.say("還沒有任何 port 轉送。用 devdomain port add 5433 db.internal:5432 新增，程式連 localhost:5433 就會到 db.internal:5432。")
		return nil
	}
	now, failed := a.edgeState(ctx)
	rows, colors := [][]string{{a.t("狀態"), a.t("這台電腦"), a.t("目標"), a.t("服務"), a.t("連線"), a.t("名稱")}}, []string{term.Bold}
	var notes []string
	for _, f := range c.Forwards {
		s, known := now.Forwards[f.ID]
		state, color := portState(f, s, known)
		conns := ""
		if known && !f.Paused {
			conns = strconv.Itoa(s.Conns)
		}
		address := f.Address()
		if f.Protocol == config.UDP {
			address += "/udp"
		}
		targets := lang.Join(f.Targets).In(a.Lang)
		if f.Options.SSH != "" {
			targets = a.t("{target}（透過{host}）", targets, f.Options.SSH)
		}
		rows, colors = append(rows, []string{state.In(a.Lang), address, targets, edge.ServiceOf(f), conns, f.Name}), append(colors, color)
		if s.Why != "" {
			notes = append(notes, a.t("{name}：{why}", f.Title(), s.Why))
		}
	}
	paint := term.Painter(a.Out)
	term.Table(a.Out, rows, func(row, col int, s string) string {
		if row == 0 || col == 0 {
			return paint(colors[row], s)
		}
		return s
	})
	if failed != nil {
		notes = append(notes, lang.Say(a.Lang, failed))
	}
	if len(notes) > 0 {
		fmt.Fprintf(a.Out, "\n%s\n", strings.Join(notes, "\n"))
	}
	return nil
}

func (a *App) addPort(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return term.Usage(lang.T("要寫 port 和目標。"))
	}
	f := config.NewForward()
	if err := assign(forwardParams(&f), append([]string{"port=" + args[0], "targets=" + args[1]}, args[2:]...), a.stdin); err != nil {
		return err
	}
	saved, err := a.Engine.SaveForward(ctx, f)
	if err != nil {
		return err
	}
	a.say("已新增{name}。程式連{address}就會到{target}。", saved.Title(), saved.Address(), lang.Join(saved.Targets))
	if a.Engine.HostToken == "" {
		a.say("建立 container 時要加上 -p {ports}，這台電腦才連得到。", published(saved))
	}
	a.portNote(ctx, saved)
	return nil
}

// published 是建立 container 時要開放的 port。
func published(f config.Forward) string {
	out := fmt.Sprintf("127.0.0.1:%d:%d", f.Port, f.Port)
	if f.Protocol == config.UDP {
		out += "/udp"
	}
	return out
}

// portNote 在還沒生效，或 port 開不起來時說明原因。
func (a *App) portNote(ctx context.Context, f config.Forward) {
	now, err := a.edgeState(ctx)
	a.notYet(err, now.Forwards[f.ID].Why)
}

func (a *App) notYet(err error, why string) {
	if err != nil {
		a.say("已經存好了，還沒生效：{why}。", err)
	} else if why != "" {
		a.say("還沒開起來：{why}。", why)
	}
}

func (a *App) editPort(ctx context.Context, args []string) error {
	f, err := a.findPort(args)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		a.show(forwardParams(&f))
		return nil
	}
	if err := assign(forwardParams(&f), args[1:], a.stdin); err != nil {
		return err
	}
	saved, err := a.Engine.SaveForward(ctx, f)
	if err != nil {
		return err
	}
	a.say("已修改{name}。", saved.Title())
	a.portNote(ctx, saved)
	return nil
}

func (a *App) removePort(ctx context.Context, args []string) error {
	f, err := a.findPort(args)
	if err != nil {
		return err
	}
	if err := a.Engine.DeleteForward(ctx, f.ID); err != nil {
		return err
	}
	a.say("已刪除{name}。要復原的話，執行 devdomain restore 2。", f.Title())
	return nil
}

func (a *App) pausePort(ctx context.Context, args []string, paused bool) error {
	f, err := a.findPort(args)
	if err != nil {
		return err
	}
	if err := a.Engine.PauseForward(ctx, f.ID, paused); err != nil {
		return err
	}
	if paused {
		a.say("已暫停{name}。", f.Title())
		return nil
	}
	a.say("已啟動{name}。", f.Title())
	a.portNote(ctx, f)
	return nil
}

func (a *App) showPort(ctx context.Context, args []string) error {
	f, err := a.findPort(args)
	if err != nil {
		return err
	}
	var d edge.Detail
	client := a.Engine.Edge(a.settingsOrDefault())
	if client == nil {
		return lang.T("這樣啟動的 DevDomain 不能轉送 port")
	}
	if err := client.In(a.Lang).Call(ctx, http.MethodGet, "edge/forward/"+f.ID, nil, &d); err != nil {
		return err
	}
	state, _ := portState(f, d.Status, true)
	paint := term.Painter(a.Out)
	fmt.Fprintf(a.Out, "%s  %s\n", paint(term.Bold, f.Title()), state.In(a.Lang))
	if d.Why != "" {
		fmt.Fprintln(a.Out, d.Why)
	}
	a.say("現在 {conns} 條連線，總共 {total} 條。送出{sent}，收到{received}。", d.Conns, d.Total, term.Size(d.Sent), term.Size(d.Received))
	a.say("")
	fmt.Fprintln(a.Out, paint(term.Bold, a.t("目標")))
	rows := [][]string{}
	for _, t := range d.Targets {
		said := t.Why
		if t.State == hostaddr.Reachable {
			said = a.t("連得到")
		}
		rows = append(rows, []string{"  " + t.Address, said, a.t("{n}條連線", t.Conns)})
	}
	term.Table(a.Out, rows, nil)
	if len(d.Recent) == 0 {
		return nil
	}
	a.say("")
	fmt.Fprintln(a.Out, paint(term.Bold, a.t("最近的連線")))
	rows = [][]string{{a.t("時間"), a.t("來源"), a.t("目標"), a.t("送出"), a.t("收到"), a.t("花費"), a.t("結果")}}
	for _, c := range d.Recent {
		end := c.End
		if c.Open {
			end = a.t("連著")
		}
		rows = append(rows, []string{c.At.Local().Format("15:04:05"), c.From, c.To, term.Size(c.Sent), term.Size(c.Received), (time.Duration(c.Millis) * time.Millisecond).Round(time.Millisecond).String(), end})
	}
	term.Table(a.Out, rows, func(row, _ int, s string) string {
		if row == 0 {
			return paint(term.Gray, s)
		}
		return s
	})
	return nil
}
