// Package cli 是 DevDomain 的指令。有介面的版本和 cmd 版都能用。
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/api"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/hostaddr"
	"devdomain/internal/term"
	"devdomain/internal/versions"
)

// App 是執行一次指令需要的東西。
type App struct {
	Engine  *engine.Engine
	Version string
	In      io.Reader
	Out     io.Writer
	Err     io.Writer
}

// Caddy 起不來的原因只會印在 container 的記錄裡，不會在連線記錄裡。
const whyDown = "Caddy 沒有在執行。原因在 container 的記錄裡，用 docker logs devdomain 或 podman logs devdomain 看"

type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

type command struct {
	name  string
	usage string
	help  string
	run   func(a *App, ctx context.Context, args []string) error
}

// 照這個順序顯示在 help 裡。空白的 name 是分隔用的標題。
func commands() []command {
	return []command{
		{help: "網域"},
		{"list", "list", "列出所有網域，還有目標連不連得到", (*App).list},
		{"add", "add <網域> <目標> [參數=值 ...]", "新增網域，例如 add shop 5173", (*App).add},
		{"edit", "edit <網域> [參數=值 ...]", "修改網域。不寫參數就列出目前的值", (*App).edit},
		{"rule", "rule <網域> <路徑> <目標|off>", "設定路徑規則，例如 rule shop /api 5000", (*App).rule},
		{"rm", "rm <網域>", "刪除網域", (*App).remove},
		{help: "控制"},
		{"start", "start [網域]", "啟動。不寫網域就是全部", (*App).start},
		{"pause", "pause [網域]", "暫停。不寫網域就是全部", (*App).pause},
		{"restart", "restart", "重新啟動 Caddy", (*App).restart},
		{"reset", "reset [--all] [--yes]", "重設設定，網域留著。加 --all 連網域一起清掉", (*App).reset},
		{help: "查看"},
		{"status", "status", "看目前的狀態", (*App).status},
		{"check", "check", "檢查每個目標連不連得到，並說明怎麼修", (*App).check},
		{"logs", "logs [網域|--caddy] [-n 筆數] [-f]", "看連線記錄。加 --caddy 看 Caddy 訊息，加 -f 會持續顯示", (*App).logs},
		{"caddyfile", "caddyfile", "印出目前的 Caddyfile", (*App).caddyfile},
		{help: "設定"},
		{"settings", "settings [參數=值 ...]", "修改整體設定。不寫參數就列出目前的值", (*App).settings},
		{"history", "history", "列出變更紀錄", (*App).history},
		{"restore", "restore <編號>", "還原到某一筆變更紀錄", (*App).restore},
		{"export", "export [檔案]", "匯出設定。不寫檔案就直接印出來", (*App).export},
		{"import", "import <檔案>", "匯入設定，會取代目前的設定", (*App).importConfig},
		{help: "憑證和版本"},
		{"cert", "cert [--info]", "印出根憑證。加 --info 看名稱和到期日", (*App).cert},
		{"update", "update [check|apply|skip|rollback]", "檢查、更新、略過這一版、換回上一版 Caddy", (*App).update},
		{"version", "version", "看 DevDomain 和 Caddy 的版本", (*App).version},
		{"help", "help", "顯示這份說明", (*App).help},
	}
}

var aliases = map[string]string{"ls": "list", "stop": "pause", "resume": "start", "delete": "rm", "remove": "rm", "set": "edit", "log": "logs", "doctor": "check", "-h": "help", "--help": "help", "-v": "version", "--version": "version"}

// Run 執行指令並回傳結束代碼：0 成功，1 失敗，2 用法不對。
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		args = []string{"help"}
	}
	name := args[0]
	if full, ok := aliases[name]; ok {
		name = full
	}
	all := commands()
	i := slices.IndexFunc(all, func(c command) bool { return c.name != "" && c.name == name })
	if i < 0 {
		fmt.Fprintf(a.Err, "沒有「%s」這個指令。執行 devdomain help 看可以用的指令。\n", args[0])
		return 2
	}
	err := all[i].run(a, ctx, args[1:])
	var usage usageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &usage):
		if usage.message != "" {
			fmt.Fprintln(a.Err, usage.message)
		}
		fmt.Fprintf(a.Err, "用法：devdomain %s\n", all[i].usage)
		return 2
	default:
		a.explain(err)
		return 1
	}
}

func (a *App) explain(err error) {
	var problems config.Problems
	if errors.As(err, &problems) {
		for _, p := range problems {
			fmt.Fprintf(a.Err, "%s：%s\n", p.Field, p.Message)
		}
		return
	}
	fmt.Fprintln(a.Err, err)
}

func (a *App) say(format string, args ...any) { fmt.Fprintf(a.Out, format+"\n", args...) }

func (a *App) help(_ context.Context, _ []string) error {
	a.say("DevDomain：在這台電腦上用 https 網域開發。\n")
	a.say("用法：devdomain <指令>")
	rows, titles := [][]string{}, map[int]bool{}
	for _, c := range commands() {
		if c.name == "" {
			rows = append(rows, nil, []string{c.help})
			titles[len(rows)-1] = true
			continue
		}
		rows = append(rows, []string{"  " + c.usage, c.help})
	}
	paint := term.Painter(a.Out)
	term.Table(a.Out, rows, func(row, _ int, s string) string {
		if titles[row] {
			return paint(term.Bold, s)
		}
		return s
	})
	return nil
}

// find 用網域或名稱找一筆。找不到時列出有哪些可以選。
func (a *App) find(key string) (config.Site, error) {
	c, err := a.Engine.Store.Load()
	if err != nil {
		return config.Site{}, err
	}
	if i := c.SiteIndex(key); i >= 0 {
		return c.Sites[i], nil
	}
	var names []string
	for _, s := range c.Sites {
		if s.Name == key {
			return s, nil
		}
		names = append(names, s.Domains...)
	}
	if len(names) == 0 {
		return config.Site{}, errors.New("還沒有任何網域。用 devdomain add shop 5173 新增")
	}
	return config.Site{}, fmt.Errorf("找不到「%s」。目前有：%s", key, strings.Join(names, "、"))
}

func (a *App) url(s config.Site) string {
	scheme, port, standard := "https", a.Engine.HTTPSPort, 443
	if s.Options.HTTPS == config.HTTPSOff {
		scheme, port, standard = "http", a.Engine.HTTPPort, 80
	}
	out := scheme + "://" + s.Domains[0]
	if port != standard {
		out += ":" + strconv.Itoa(port)
	}
	return out
}

func describe(x config.Action) string {
	switch x.Type {
	case config.TypeFiles:
		return "資料夾 sites/" + x.Folder
	case config.TypeRedirect:
		return "轉址 " + x.RedirectTo
	case config.TypeRespond:
		return fmt.Sprintf("固定回應 %d", x.Status)
	}
	prefix := ""
	if x.Scheme != "http" {
		prefix = x.Scheme + "://"
	}
	return prefix + strings.Join(x.Targets, "、")
}

// stateOf 回傳狀態文字和顏色。暫停優先，因為暫停時目標連不連得到都沒差。
func stateOf(x config.Action, paused bool, reach map[string]string) (string, string) {
	if paused {
		return "○ 暫停", term.Gray
	}
	if x.Type != config.TypeProxy {
		return "● 正常", term.Green
	}
	for _, t := range x.Targets {
		if reach[t] == hostaddr.Reachable {
			return "● 正常", term.Green
		}
	}
	return "✕ 連不到", term.Red
}

func (a *App) list(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if len(c.Sites) == 0 {
		a.say("還沒有任何網域。用 devdomain add shop 5173 新增。")
		a.remindUpdate(ctx)
		return nil
	}
	reach := a.Engine.Reach(ctx, c)
	rows, colors := [][]string{{"狀態", "網域", "目標", "名稱"}}, []string{term.Bold}
	for _, s := range c.Sites {
		paused := c.Paused || s.Paused
		state, color := stateOf(s.Action, paused, reach)
		rows, colors = append(rows, []string{state, a.url(s), describe(s.Action), s.Name}), append(colors, color)
		for _, d := range s.Domains[1:] {
			rows, colors = append(rows, []string{"", "  也用 " + d, "", ""}), append(colors, term.Gray)
		}
		for _, r := range s.Rules {
			state, color := stateOf(r.Action, paused, reach)
			rows, colors = append(rows, []string{state, "  " + r.Path, describe(r.Action), ""}), append(colors, color)
		}
	}
	paint := term.Painter(a.Out)
	term.Table(a.Out, rows, func(row, col int, s string) string {
		if row == 0 || col == 0 {
			return paint(colors[row], s)
		}
		return s
	})
	if c.Paused {
		a.say("\n目前全部暫停中。用 devdomain start 啟動。")
	}
	a.remindUpdate(ctx)
	return nil
}

func (a *App) add(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return usageError{"要寫網域。"}
	}
	in := engine.SiteInput{Site: config.NewSite()}
	in.Domains = []string{args[0]}
	rest := args[1:]
	if len(rest) > 0 && !strings.Contains(rest[0], "=") {
		in.Targets, rest = strings.Split(rest[0], ","), rest[1:]
	}
	if err := a.assignSite(&in, rest); err != nil {
		return err
	}
	saved, err := a.Engine.SaveSite(ctx, in)
	if err != nil {
		return err
	}
	a.say("已新增 %s，目標是 %s。", a.url(saved), describe(saved.Action))
	a.hint(ctx, saved)
	return nil
}

// assignSite 處理網域的「參數=值」。密碼要先算雜湊才能存，所以另外處理。
func (a *App) assignSite(in *engine.SiteInput, args []string) error {
	var rest []string
	for _, x := range args {
		if v, ok := strings.CutPrefix(x, "password="); ok {
			in.Password = v
			continue
		}
		rest = append(rest, x)
	}
	return assign(params(&in.Site), rest, a.stdin)
}

func (a *App) stdin() (string, error) {
	b, err := io.ReadAll(a.In)
	return strings.TrimPrefix(string(b), "\ufeff"), err // 舊版 PowerShell 會在開頭加上 BOM
}

func (a *App) show(ps []param) {
	rows := [][]string{}
	for _, p := range ps {
		value := p.String()
		if strings.Contains(value, "\n") {
			value = strings.ReplaceAll(value, "\n", "\\n")
		}
		note := ""
		if allowed, ok := choices[p.name]; ok {
			note = "可以填 " + strings.Trim(strings.Join(allowed, "、"), "、")
		}
		rows = append(rows, []string{p.name, value, note})
	}
	paint := term.Painter(a.Out)
	term.Table(a.Out, rows, func(_, col int, s string) string {
		if col == 2 {
			return paint(term.Gray, s)
		}
		return s
	})
}

func (a *App) edit(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return usageError{"要寫網域。"}
	}
	s, err := a.find(args[0])
	if err != nil {
		return err
	}
	if len(args) == 1 {
		a.show(params(&s))
		return nil
	}
	in := engine.SiteInput{Site: s}
	if err := a.assignSite(&in, args[1:]); err != nil {
		return err
	}
	saved, err := a.Engine.SaveSite(ctx, in)
	if err != nil {
		return err
	}
	a.say("已修改 %s。", saved.Title())
	return nil
}

func (a *App) rule(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return usageError{}
	}
	s, err := a.find(args[0])
	if err != nil {
		return err
	}
	next := config.Rule{Path: args[1], Action: config.NewAction()}
	next.Targets = strings.Split(args[2], ",")
	shape := config.Config{Sites: []config.Site{{Rules: []config.Rule{next}}}}
	config.Normalize(&shape)
	next = shape.Sites[0].Rules[0]

	i := slices.IndexFunc(s.Rules, func(r config.Rule) bool { return r.Path == next.Path })
	switch {
	case args[2] == "off" && i < 0:
		return fmt.Errorf("%s 沒有 %s 這條路徑規則", s.Title(), next.Path)
	case args[2] == "off":
		s.Rules = slices.Delete(s.Rules, i, i+1)
	case i >= 0:
		next.StripPrefix = s.Rules[i].StripPrefix
		s.Rules[i] = next
	default:
		s.Rules = append(s.Rules, next)
	}
	saved, err := a.Engine.SaveSite(ctx, engine.SiteInput{Site: s})
	if err != nil {
		return err
	}
	if args[2] == "off" {
		a.say("已移除 %s 的 %s。", saved.Title(), next.Path)
		return nil
	}
	a.say("%s%s 現在會轉到 %s。", a.url(saved), next.Path, describe(next.Action))
	a.hint(ctx, saved)
	return nil
}

func (a *App) remove(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return usageError{"要寫網域。"}
	}
	s, err := a.find(args[0])
	if err != nil {
		return err
	}
	if err := a.Engine.DeleteSite(ctx, s.ID); err != nil {
		return err
	}
	a.say("已刪除 %s。要復原的話，執行 devdomain restore 2。", s.Title())
	return nil
}

func (a *App) start(ctx context.Context, args []string) error { return a.setPaused(ctx, args, false) }
func (a *App) pause(ctx context.Context, args []string) error { return a.setPaused(ctx, args, true) }

func (a *App) setPaused(ctx context.Context, args []string, paused bool) error {
	done := map[bool]string{true: "已暫停", false: "已啟動"}[paused]
	switch len(args) {
	case 0:
		if err := a.Engine.PauseAll(ctx, paused); err != nil {
			return err
		}
		a.say("%s全部網域。", done)
	case 1:
		s, err := a.find(args[0])
		if err != nil {
			return err
		}
		if err := a.Engine.PauseSite(ctx, s.ID, paused); err != nil {
			return err
		}
		a.say("%s %s。", done, s.Title())
		if c, err := a.Engine.Store.Load(); err == nil && c.Paused && !paused {
			a.say("不過目前全部暫停中，要再執行 devdomain start 才會生效。")
		}
	default:
		return usageError{}
	}
	return nil
}

// waitBack 等 Caddy 重新啟動完成。cmd 版會連 container 一起重開，等不到結果。
func (a *App) waitBack(ctx context.Context) error {
	if !a.Engine.UI {
		a.say("container 會重新啟動，大約需要幾秒。用 devdomain status 確認。")
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	wait := func(ready func() bool) error {
		for !ready() {
			select {
			case <-ctx.Done():
				return errors.New("等太久了，" + whyDown)
			case <-time.After(20 * time.Millisecond):
			}
		}
		return nil
	}
	// 舊的 Caddy 要過一下才會真的結束，先等到停了，再等新的起來。
	if err := wait(func() bool { return !a.Engine.Admin.Running(ctx) }); err != nil {
		return err
	}
	return wait(func() bool { return !a.Engine.Versions.OnTrial() && a.Engine.Admin.Running(ctx) })
}

func (a *App) restart(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	if err := a.Engine.Restart(ctx); err != nil {
		return err
	}
	if err := a.waitBack(ctx); err != nil {
		return err
	}
	if a.Engine.UI {
		a.say("已重新啟動。")
	}
	return nil
}

func (a *App) reset(ctx context.Context, args []string) error {
	all, yes := false, false
	for _, x := range args {
		switch x {
		case "--all":
			all = true
		case "--yes", "-y":
			yes = true
		default:
			return usageError{}
		}
	}
	question, act := "要把整體設定換回預設值嗎？網域會留著。", a.Engine.ResetSettings
	if all {
		question, act = "要清掉所有網域和設定嗎？憑證會留著。", a.Engine.ResetAll
	}
	if !yes {
		fmt.Fprint(a.Out, question+" [y/N] ")
		line, _ := bufio.NewReader(a.In).ReadString('\n') // 沒有輸入就當成不要
		if answer := strings.ToLower(strings.TrimSpace(line)); answer != "y" && answer != "yes" {
			return errors.New("沒有重設")
		}
	}
	if err := act(ctx); err != nil {
		return err
	}
	a.say("已重設。要復原的話，執行 devdomain restore 2。")
	return nil
}

func (a *App) status(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	service := "執行中"
	switch {
	case !a.Engine.Admin.Running(ctx):
		service = whyDown
	case c.Paused:
		service = "全部暫停中"
	}
	mode := "cmd 版"
	if a.Engine.UI {
		mode = fmt.Sprintf("有介面的版本，http://localhost:%d", a.Engine.UIPort)
	}
	paused := 0
	for _, s := range c.Sites {
		if s.Paused {
			paused++
		}
	}
	addr, detected := a.Engine.HostAddress(c.Settings)
	if detected {
		addr += "（自動偵測）"
	}
	_, version := a.Engine.Versions.Active()
	rows := [][]string{
		{"服務", service},
		{"版本", mode},
		{"網域", fmt.Sprintf("%d 個，暫停 %d 個", len(c.Sites), paused)},
		{"Caddy", version},
		{"本機位址", addr},
	}
	if info, err := a.Engine.CertInfo(); err == nil {
		rows = append(rows, []string{"根憑證", info.Name + "，" + info.NotAfter.Local().Format("2006/01/02") + " 到期"})
	}
	term.Table(a.Out, rows, nil)
	a.remindUpdate(ctx)
	return nil
}

// hint 在目標連不到時說明怎麼修。
func (a *App) hint(ctx context.Context, s config.Site) {
	reach := a.Engine.Reach(ctx, config.Config{Settings: a.settingsOrDefault(), Sites: []config.Site{s}})
	for _, line := range a.explainReach(reach) {
		a.say("%s", line)
	}
}

func (a *App) settingsOrDefault() config.Settings {
	c, err := a.Engine.Store.Load()
	if err != nil {
		return config.DefaultSettings()
	}
	return c.Settings
}

func (a *App) explainReach(reach map[string]string) []string {
	_, detected := a.Engine.HostAddress(a.settingsOrDefault())
	listen := hostaddr.ListenHint(detected)
	var keys, out []string
	for t, state := range reach {
		if state != hostaddr.Reachable {
			keys = append(keys, t)
		}
	}
	slices.Sort(keys)
	for _, t := range keys {
		target, _ := config.ParseTarget(t)
		switch {
		case reach[t] == hostaddr.Unresolved:
			out = append(out, fmt.Sprintf("找不到 %s 這台主機，請檢查名稱。", target.Host))
		case target.Local:
			out = append(out, fmt.Sprintf("現在連不到 %s。server 還沒開的話，開好就會通。已經開了還是連不到，啟動 server 時加上 --host %s。", t, listen))
		default:
			out = append(out, fmt.Sprintf("現在連不到 %s。", t))
		}
	}
	return out
}

func (a *App) check(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if !a.Engine.Admin.Running(ctx) {
		return errors.New(whyDown)
	}
	reach := a.Engine.Reach(ctx, c)
	bad := a.explainReach(reach)
	if len(bad) == 0 {
		a.say("沒有問題。檢查了 %d 個網域、%d 個目標。", len(c.Sites), len(reach))
		return nil
	}
	for _, line := range bad {
		a.say("%s", line)
	}
	return fmt.Errorf("有 %d 個目標連不到", len(bad))
}

func (a *App) logs(ctx context.Context, args []string) error {
	domain, limit, follow, caddyOnly := "", 50, false, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-f":
			follow = true
		case args[i] == "--caddy":
			caddyOnly = true
		case args[i] == "-n" && i+1 < len(args):
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return usageError{"-n 後面要寫筆數。"}
			}
			limit = n
		case domain == "" && !strings.HasPrefix(args[i], "-"):
			s, err := a.find(args[i])
			if err != nil {
				return err
			}
			domain = strings.Join(s.Domains, ",")
		default:
			return usageError{}
		}
	}
	if domain != "" && caddyOnly {
		return usageError{"--caddy 不能跟網域一起用。"}
	}
	read := func(cursor string) ([]string, string, error) { return a.requestLines(cursor, domain) }
	if caddyOnly {
		read = a.messageLines
	}
	cursor, first := "", true
	for {
		lines, next, err := read(cursor)
		if err != nil {
			return err
		}
		if first && len(lines) > limit {
			lines = lines[len(lines)-limit:]
		}
		for _, l := range lines {
			a.say("%s", l)
		}
		if first && len(lines) == 0 && !follow {
			a.say("還沒有記錄。")
		}
		if !follow {
			return nil
		}
		first, cursor = false, next
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (a *App) requestLines(cursor, domain string) ([]string, string, error) {
	entries, next, err := accesslog.Requests(filepath.Join(a.Engine.LogDir(), "access.log"), cursor, 0)
	paint := term.Painter(a.Out)
	var lines []string
	for _, r := range entries {
		if domain != "" && !matches(domain, r.Host) {
			continue
		}
		color := term.Green
		if r.Status >= 500 {
			color = term.Red
		} else if r.Status >= 400 {
			color = term.Yellow
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %-6s %s%s  %.0f ms", r.Time.Local().Format("15:04:05"), paint(color, strconv.Itoa(r.Status)), r.Method, r.Host, r.URI, r.Millis))
	}
	return lines, next, err
}

func (a *App) messageLines(cursor string) ([]string, string, error) {
	entries, next, err := accesslog.Messages(filepath.Join(a.Engine.LogDir(), "caddy.log"), cursor, 0)
	paint := term.Painter(a.Out)
	colors := map[string]string{"ERROR": term.Red, "WARN": term.Yellow}
	var lines []string
	for _, m := range entries {
		level := fmt.Sprintf("%-5s", m.Level)
		if c := colors[m.Level]; c != "" {
			level = paint(c, level)
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %s", m.Time.Local().Format("15:04:05"), level, m.Text))
	}
	return lines, next, err
}

// matches 看 host 是不是這筆網域的，*.shop.localhost 會對到所有子網域。
func matches(domains, host string) bool {
	for d := range strings.SplitSeq(domains, ",") {
		if d == host {
			return true
		}
		if suffix, ok := strings.CutPrefix(d, "*"); ok && strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func (a *App) caddyfile(_ context.Context, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	fmt.Fprint(a.Out, a.Engine.Render(c).Text)
	return nil
}

func (a *App) settings(ctx context.Context, args []string) error {
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		a.show(params(&c.Settings))
		return nil
	}
	if err := assign(params(&c.Settings), args, a.stdin); err != nil {
		return err
	}
	if err := a.Engine.SaveSettings(ctx, c.Settings); err != nil {
		return err
	}
	a.say("已修改設定。")
	return nil
}

func (a *App) history(_ context.Context, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	h, err := a.Engine.Store.History()
	if err != nil {
		return err
	}
	if len(h) == 0 {
		a.say("還沒有變更紀錄。")
		return nil
	}
	rows := [][]string{{"編號", "時間", "變更", "網域"}}
	for i, e := range h {
		label := e.Label
		if i == 0 {
			label += "（目前）"
		}
		rows = append(rows, []string{strconv.Itoa(i + 1), e.At.Local().Format("01/02 15:04:05"), label, fmt.Sprintf("%d 個", e.Sites)})
	}
	term.Table(a.Out, rows, nil)
	return nil
}

func (a *App) restore(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return usageError{"要寫編號，用 devdomain history 查。"}
	}
	h, err := a.Engine.Store.History()
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > len(h) {
		return fmt.Errorf("沒有編號 %s 的變更紀錄，用 devdomain history 查", args[0])
	}
	if err := a.Engine.Restore(ctx, h[n-1].ID); err != nil {
		return err
	}
	a.say("已還原到 %s（%s）。", h[n-1].At.Local().Format("01/02 15:04:05"), h[n-1].Label)
	return nil
}

func (a *App) export(_ context.Context, args []string) error {
	if len(args) > 1 {
		return usageError{}
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if len(args) == 1 {
		return os.WriteFile(args[0], b, 0o600)
	}
	_, err = a.Out.Write(b)
	return err
}

// importConfig 沒寫檔案時從 stdin 讀。從本機執行時，檔案內容就是這樣送進 container 的。
func (a *App) importConfig(ctx context.Context, args []string) error {
	in := a.In
	switch len(args) {
	case 0:
	case 1:
		f, err := os.Open(args[0])
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	default:
		return usageError{}
	}
	c, err := api.DecodeConfig(in)
	if err != nil {
		return err
	}
	if err := a.Engine.Import(ctx, c); err != nil {
		return err
	}
	a.say("已匯入 %d 個網域。", len(c.Sites))
	return nil
}

func (a *App) cert(_ context.Context, args []string) error {
	switch {
	case len(args) == 0:
		b, err := a.Engine.RootCert()
		if err != nil {
			return err
		}
		_, err = a.Out.Write(b)
		return err
	case len(args) == 1 && args[0] == "--info":
		info, err := a.Engine.CertInfo()
		if err != nil {
			return err
		}
		term.Table(a.Out, [][]string{
			{"名稱", info.Name},
			{"到期日", info.NotAfter.Local().Format("2006/01/02")},
			{"SHA-1", info.SHA1},
			{"SHA-256", info.SHA256},
		}, nil)
		return nil
	}
	return usageError{}
}

func (a *App) update(ctx context.Context, args []string) error {
	action := "check"
	if len(args) > 1 {
		return usageError{}
	}
	if len(args) == 1 {
		action = args[0]
	}
	v := a.Engine.Versions
	switch action {
	case "check":
		s, err := v.Check(ctx)
		if err != nil {
			return err
		}
		if !s.Newer {
			a.say("Caddy %s 已經是最新的穩定版。", s.Current)
			return nil
		}
		a.say("有新版 Caddy %s，目前是 %s。\n更新內容：%s\n要更新的話，執行 devdomain update apply。", s.Latest, s.Current, s.NotesURL)
		return nil
	case "apply":
		s, err := v.Check(ctx)
		if err != nil {
			return err
		}
		if !s.Newer {
			a.say("Caddy %s 已經是最新的穩定版。", s.Current)
			return nil
		}
		return a.switchTo(ctx, s.Latest)
	case "rollback":
		s := v.Status()
		if s.Previous == "" {
			return errors.New("沒有上一版可以換回去")
		}
		return a.switchTo(ctx, s.Previous)
	case "skip":
		s := v.Status()
		if !s.Newer {
			return errors.New("目前沒有新版可以略過")
		}
		if err := v.Skip(s.Latest); err != nil {
			return err
		}
		a.say("不會再提醒 %s。下一版出來時會再通知。", s.Latest)
		return nil
	}
	return usageError{}
}

func (a *App) switchTo(ctx context.Context, version string) error {
	a.say("正在換成 Caddy %s……", version)
	if err := a.Engine.Update(ctx, version, nil); err != nil {
		return err
	}
	if err := a.waitBack(ctx); err != nil {
		return err
	}
	if !a.Engine.UI {
		return nil
	}
	if _, now := a.Engine.Versions.Active(); now != version {
		return fmt.Errorf("Caddy %s 起不來，已經換回 %s", version, now)
	}
	a.say("現在是 Caddy %s。", version)
	return nil
}

func (a *App) version(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	_, v := a.Engine.Versions.Active()
	term.Table(a.Out, [][]string{{"DevDomain", a.Version}, {"Caddy", v}}, nil)
	a.remindUpdate(ctx)
	return nil
}

// remindUpdate 有新版時提醒一行。cmd 版沒有背景程式，所以順便在這裡檢查。
func (a *App) remindUpdate(ctx context.Context) {
	s := a.Engine.Versions.Status()
	hours := a.settingsOrDefault().UpdateCheckHours
	if !a.Engine.UI && hours > 0 && time.Since(s.CheckedAt) > time.Duration(hours)*time.Hour {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if fresh, err := a.Engine.Versions.Check(ctx); err == nil { // 查不到就下次再查，不打斷使用者
			s = fresh
		}
	}
	if line := updateLine(s); line != "" {
		a.say("\n%s", line)
	}
}

func updateLine(s versions.Status) string {
	if !s.Newer || s.Skipped {
		return ""
	}
	return fmt.Sprintf("有新版 Caddy %s，目前是 %s。更新：devdomain update apply。不要再提醒：devdomain update skip。", s.Latest, s.Current)
}
