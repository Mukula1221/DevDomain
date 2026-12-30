package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/hostaddr"
	"devdomain/internal/term"
	"devdomain/lang"
)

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
		return config.Site{}, lang.T("尚無網域。請執行 devdomain add shop 5173 新增")
	}
	return config.Site{}, lang.T("找不到「{what}」。目前有：{names}", key, lang.Join(names))
}

func (a *App) url(s config.Site) string {
	return s.URL(s.Domains[0], config.Ports{HTTP: a.Engine.HTTPPort, HTTPS: a.Engine.HTTPSPort})
}

// projects 是自動偵測的專案。設定裡沒有用到，或問不到 devdomain-host 時是空的。
func (a *App) projects(ctx context.Context, c config.Config) (s view.State) {
	uses := slices.ContainsFunc(c.Sites, func(s config.Site) bool {
		return s.Type == config.TypeProject || slices.ContainsFunc(s.Rules, func(r config.Rule) bool { return r.Type == config.TypeProject })
	})
	if host := a.Engine.Host(c.Settings); uses && host != nil {
		s, _ = host.State(ctx) // 問不到時 Projects 是 nil
	}
	return s
}

// projectOf 找出接到哪個專案的哪個 server。
func projectOf(s view.State, x config.Action) (registry.ProjectState, registry.Server, bool) {
	i := slices.IndexFunc(s.Projects, func(p registry.ProjectState) bool { return p.ID == x.Project })
	if i < 0 {
		return registry.ProjectState{}, registry.Server{}, false
	}
	return s.Projects[i], view.ServerOf(s.Projects[i], x.Server), true
}

func describe(x config.Action, s view.State) *lang.Text {
	switch x.Type {
	case config.TypeProject:
		p, server, ok := projectOf(s, x)
		if !ok {
			return lang.T("專案")
		}
		if len(p.Servers) == 1 {
			return lang.T("專案{name}", p.Name)
		}
		return lang.T("專案{name}（{server}）", p.Name, p.ServerTitle(server))
	case config.TypeFiles:
		if x.OnComputer() {
			return lang.T("資料夾{path}", x.Folder)
		}
		return lang.T("資料夾{path}", "sites/"+x.Folder)
	case config.TypePHP:
		return lang.T("PHP {targets}", lang.Join(x.Targets))
	case config.TypeRedirect:
		return lang.T("轉址{url}", x.RedirectTo)
	case config.TypeRespond:
		return lang.T("固定回應{status}", x.Status)
	}
	prefix := ""
	if x.Scheme != "http" {
		prefix = x.Scheme + "://"
	}
	return lang.T("{prefix}{targets}", prefix, lang.Join(x.Targets))
}

var stopped = lang.T("○ 未執行")

// stateOf 回傳狀態文字和顏色。暫停優先，因為暫停時目標連不連得到都沒差。
func stateOf(x config.Action, paused bool, reach map[string]string, s view.State) (*lang.Text, string) {
	if paused {
		return lang.T("○ 已暫停"), term.Gray
	}
	if x.Type == config.TypeProject && s.Projects == nil { // 問不到 devdomain-host，不是沒有在跑
		return lang.T("○ 無法取得狀態"), term.Gray
	}
	if p, server, ok := projectOf(s, x); x.Type == config.TypeProject {
		now := view.StateOf(p, p.Now, server.Path)
		switch {
		case server.Away || now == "running" || view.StateOf(p, "main", server.Path) == "running": // 分支沒開的會用主資料夾的
			return lang.T("● 正常"), term.Green
		case ok && now == "starting":
			return lang.T("◌ 啟動中"), term.Yellow
		}
		return stopped, term.Gray
	}
	if x.OnComputer() && reach[x.Folder] == hostaddr.Gone {
		return lang.T("○ 找不到資料夾"), term.Gray
	}
	if !x.Dials() {
		return lang.T("● 正常"), term.Green
	}
	for _, t := range x.Active() {
		if reach[t] == hostaddr.Reachable {
			return lang.T("● 正常"), term.Green
		}
	}
	return lang.T("○ 沒有回應"), term.Gray
}

func (a *App) list(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return term.Usage(nil)
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if len(c.Sites) == 0 {
		a.say("尚無網域。請執行 devdomain add shop 5173 新增。")
		a.remindUpdate(ctx)
		return nil
	}
	reach, projects := a.Engine.Reach(ctx, c), a.projects(ctx, c)
	rows, colors := [][]string{{a.t("狀態"), a.t("網域"), a.t("目標"), a.t("說明")}}, []string{term.Bold}
	for _, s := range c.Sites {
		paused := c.Paused || s.Paused
		state, color := stateOf(s.Action, paused, reach, projects)
		rows, colors = append(rows, []string{state.In(a.Lang), a.url(s), describe(s.Action, projects).In(a.Lang), s.Name}), append(colors, color)
		for _, d := range s.Domains[1:] {
			rows, colors = append(rows, []string{"", "  " + a.t("另有{domain}", d), "", ""}), append(colors, term.Gray)
		}
		for _, r := range s.Rules {
			state, color := stateOf(r.Action, paused, reach, projects)
			rows, colors = append(rows, []string{state.In(a.Lang), "  " + ruleText(r), describe(r.Action, projects).In(a.Lang), ""}), append(colors, color)
		}
	}
	term.Colored(a.Out, rows, colors, 0)
	if c.Paused {
		a.say("")
		a.say("目前已全部暫停。請執行 devdomain start 啟動。")
	}
	a.remindUpdate(ctx)
	return nil
}

func (a *App) add(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return term.Usage(lang.T("請指定網域。"))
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
	a.say("已新增{url}，目標是{target}。", a.url(saved), describe(saved.Action, view.State{}))
	a.hint(ctx, saved)
	return nil
}

// save 把專案自動的網域存成一筆，才能改設定。啟動、停止和切換分支照舊。
func (a *App) save(ctx context.Context, args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return term.Usage(lang.T("請指定專案。"))
	}
	host := a.Engine.Host(a.settingsOrDefault())
	if host == nil {
		return lang.T("目前的啟動方式不支援自動偵測，請改用 devdomain up")
	}
	state, err := host.State(ctx)
	if err != nil {
		return err
	}
	p, err := state.Find(args[0])
	if err != nil {
		return err
	}
	in := engine.SiteInput{Site: config.NewSite()}
	in.Domains, in.Paused = []string{p.Name}, p.Off
	in.Type, in.Project, in.Server = config.TypeProject, p.ID, p.Main().Path
	if len(args) == 2 {
		in.Domains = []string{args[1]}
	}
	saved, err := a.Engine.SaveSite(ctx, in)
	if err != nil {
		return err
	}
	a.say("已儲存{name}的網域，網址為{url}。", p.Name, a.url(saved))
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
		value := p.Short()
		if strings.Contains(value, "\n") {
			value = strings.ReplaceAll(value, "\n", "\\n")
		}
		note := ""
		if p.choices != nil {
			note = a.t("可用的值：{choices}", options(p.choices))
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
		return term.Usage(lang.T("請指定網域。"))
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
	a.say("已修改 {title}。", saved.Title())
	return nil
}

func (a *App) rule(ctx context.Context, args []string) error {
	next, args, err := ruleOptions(args)
	if err != nil {
		return err
	}
	if len(args) != 3 {
		return term.Usage(nil)
	}
	s, err := a.find(args[0])
	if err != nil {
		return err
	}
	next.Path, next.Targets = args[1], strings.Split(args[2], ",")
	shape := config.Config{Sites: []config.Site{{Rules: []config.Rule{next}}}}
	config.Normalize(&shape)
	next = shape.Sites[0].Rules[0]

	i := slices.IndexFunc(s.Rules, func(r config.Rule) bool { return r.Key() == next.Key() })
	if args[2] == "off" && i < 0 && !next.Exact && len(next.When) == 0 { // 只有一條時，不用寫條件也知道是哪一條
		same := []string{}
		for j, r := range s.Rules {
			if r.Path == next.Path {
				i, same = j, append(same, ruleText(r))
			}
		}
		if len(same) > 1 {
			return lang.T("{path}有多條規則，請加上 --when 指定：{rules}", next.Path, lang.Join(same))
		}
	}
	switch {
	case args[2] == "off" && i < 0:
		return lang.T("{title} 沒有{path}這條路徑規則", s.Title(), ruleText(next))
	case args[2] == "off":
		s.Rules = slices.Delete(s.Rules, i, i+1)
	case i >= 0:
		if !next.StripPrefix && next.Rewrite == "" { // 沒有說要改，就跟原本一樣
			next.StripPrefix, next.Rewrite = s.Rules[i].StripPrefix, s.Rules[i].Rewrite
		}
		s.Rules[i] = next
	default:
		s.Rules = append(s.Rules, next)
	}
	saved, err := a.Engine.SaveSite(ctx, engine.SiteInput{Site: s})
	if err != nil {
		return err
	}
	if args[2] == "off" {
		a.say("已移除 {title} 的{path}。", saved.Title(), next.Path)
		return nil
	}
	a.say("{url}現在會送往{target}。", a.url(saved)+next.Path, describe(next.Action, view.State{}))
	a.hint(ctx, saved)
	return nil
}

// ruleOptions 讀 rule 的選項，回傳剩下的參數。
func ruleOptions(args []string) (r config.Rule, rest []string, err error) {
	r.Action = config.NewAction()
	for i := 0; i < len(args); i++ {
		value := ""
		if args[i] == "--when" || args[i] == "--rewrite" {
			if i+1 == len(args) {
				return r, nil, term.Usage(lang.T("{option}後面必須有內容。", args[i]))
			}
			value = args[i+1]
		}
		switch args[i] {
		case "--exact":
			r.Exact = true
		case "--strip":
			r.StripPrefix = true
		case "--rewrite":
			r.Rewrite = value
			i++
		case "--when":
			c, err := parseWhen(value)
			if err != nil {
				return r, nil, err
			}
			r.When = append(r.When, c)
			i++
		default:
			rest = append(rest, args[i])
		}
	}
	return r, rest, nil
}

func (a *App) remove(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return term.Usage(lang.T("請指定網域。"))
	}
	s, err := a.find(args[0])
	if err != nil {
		return err
	}
	if err := a.Engine.DeleteSite(ctx, s.ID); err != nil {
		return err
	}
	a.say("已刪除 {title}。如需復原，請執行 devdomain restore 2。", s.Title())
	return nil
}

// hint 在目標沒有回應時說明怎麼修。
func (a *App) hint(ctx context.Context, s config.Site) {
	reach := a.Engine.Reach(ctx, config.Config{Settings: a.settingsOrDefault(), Sites: []config.Site{s}})
	for _, line := range a.explainReach(ctx, reach) {
		fmt.Fprintln(a.Out, line)
	}
}

func (a *App) settingsOrDefault() config.Settings {
	c, err := a.Engine.Store.Load()
	if err != nil {
		return config.DefaultSettings()
	}
	return c.Settings
}

// explainReach 說明每個沒有回應的目標怎麼修。
func (a *App) explainReach(ctx context.Context, reach map[string]string) []string {
	settings := a.settingsOrDefault()
	_, detected := a.Engine.HostAddress(settings)
	listen := lang.T("啟動伺服器時請加上 --host {address}。", hostaddr.ListenHint(detected))
	fix := lang.T("若已啟動，{how}", listen)
	if host := a.Engine.Host(settings); host != nil {
		fix = nil // 有沒有開，devdomain-host 看得到
		if _, err := host.State(ctx); err != nil {
			fix = lang.T("若已啟動，請執行 devdomain up。")
		}
	}
	var out []string
	for _, t := range slices.Sorted(maps.Keys(reach)) {
		target, _ := config.ParseTarget(t)
		switch {
		case reach[t] == hostaddr.Reachable:
		case reach[t] == hostaddr.Gone:
			out = append(out, a.t("找不到{what}這個資料夾。", t))
		case reach[t] == hostaddr.Unresolved:
			out = append(out, a.t("找不到{host}這台主機，請檢查名稱。", target.Host))
		case reach[t] == hostaddr.Hidden:
			out = append(out, a.t("{what}執行中，但無法連線。{listen}", t, listen))
		case target.Local:
			out = append(out, a.t("{what}沒有回應。若伺服器尚未啟動，啟動後即可連線。{fix}", t, fix))
		default:
			out = append(out, a.t("{what}沒有回應。", t))
		}
	}
	return out
}

func (a *App) check(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return term.Usage(nil)
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if !a.Engine.Caddy.Running(ctx) {
		return whyDown
	}
	reach := a.Engine.Reach(ctx, c)
	bad := a.explainReach(ctx, reach)
	projects := a.projects(ctx, c)
	for _, s := range c.Sites {
		if s.Type != config.TypeProject || c.Paused || s.Paused {
			continue
		}
		if projects.Projects == nil {
			bad = append(bad, a.t("背景程式未執行，無法取得專案的狀態。請執行 devdomain up。"))
			break
		}
		if state, _ := stateOf(s.Action, false, reach, projects); state == stopped {
			bad = append(bad, a.t("{title} 的專案未執行。請執行 devdomain server start 啟動。", s.Title()))
		}
	}
	if len(bad) == 0 {
		a.say("沒有問題。檢查了{sites}、{targets}。", lang.T("{n}個網域", len(c.Sites)), lang.T("{n}個目標", len(reach)))
	}
	for _, line := range bad {
		fmt.Fprintln(a.Out, line)
	}
	if !a.Engine.UI {
		for _, s := range c.Sites {
			if names := filtering(s.Options); len(names) > 0 {
				a.say("{title} 的{names}在 cmd 版不會生效，設定會保留。", s.Title(), names)
			}
		}
	}
	if len(bad) > 0 {
		return lang.T("有{n}個目標無法連線", len(bad))
	}
	return nil
}

// filtering 是打開了哪些要靠中間層的功能。
func filtering(o config.Options) (names lang.Words) {
	for _, x := range []struct {
		on   bool
		name *lang.Text
	}{
		{slices.ContainsFunc(o.Mocks, func(m config.Mock) bool { return !m.Off }), lang.T("假回應")},
		{o.Network, lang.T("模擬網路")},
		{o.Limit, lang.T("限制次數")},
		{o.Cache, lang.T("快取")},
		{o.Mirror, lang.T("複製請求")},
		{slices.ContainsFunc(o.Replace, func(r config.Replace) bool { return !r.Off }), lang.T("取代文字")},
		{slices.ContainsFunc(o.ErrorPages, func(p config.ErrorPage) bool { return !p.Off }), lang.T("自訂錯誤頁")},
	} {
		if x.on {
			names = append(names, x.name)
		}
	}
	return names
}
