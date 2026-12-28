package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/hostaddr"
	"devdomain/internal/term"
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
		return config.Site{}, errors.New("還沒有任何網域。用 devdomain add shop 5173 新增")
	}
	return config.Site{}, fmt.Errorf("找不到「%s」。目前有：%s", key, strings.Join(names, "、"))
}

func (a *App) url(s config.Site) string {
	return s.URL(s.Domains[0], config.Ports{HTTP: a.Engine.HTTPPort, HTTPS: a.Engine.HTTPSPort})
}

// projects 是自動接上的專案。設定裡沒有用到，或問不到 devdomain-host 時是空的。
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

func describe(x config.Action, s view.State) string {
	switch x.Type {
	case config.TypeProject:
		p, server, ok := projectOf(s, x)
		if !ok {
			return "專案"
		}
		if len(p.Servers) == 1 {
			return "專案 " + p.Name
		}
		return "專案 " + p.Name + "（" + p.ServerTitle(server) + "）"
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
func stateOf(x config.Action, paused bool, reach map[string]string, s view.State) (string, string) {
	if paused {
		return "○ 暫停", term.Gray
	}
	if x.Type == config.TypeProject && s.Projects == nil { // 問不到 devdomain-host，不是沒有在跑
		return "○ 看不到狀態", term.Gray
	}
	if p, server, ok := projectOf(s, x); x.Type == config.TypeProject {
		now := view.StateOf(p, p.Now, server.Path)
		switch {
		case server.Away || now == "running" || view.StateOf(p, "main", server.Path) == "running": // 分支沒開的會用主資料夾的
			return "● 正常", term.Green
		case ok && now == "starting":
			return "◌ 啟動中", term.Yellow
		}
		return "○ 沒有在跑", term.Gray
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
		return term.UsageError("")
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
	reach, projects := a.Engine.Reach(ctx, c), a.projects(ctx, c)
	rows, colors := [][]string{{"狀態", "網域", "目標", "名稱"}}, []string{term.Bold}
	for _, s := range c.Sites {
		paused := c.Paused || s.Paused
		state, color := stateOf(s.Action, paused, reach, projects)
		rows, colors = append(rows, []string{state, a.url(s), describe(s.Action, projects), s.Name}), append(colors, color)
		for _, d := range s.Domains[1:] {
			rows, colors = append(rows, []string{"", "  也用 " + d, "", ""}), append(colors, term.Gray)
		}
		for _, r := range s.Rules {
			state, color := stateOf(r.Action, paused, reach, projects)
			rows, colors = append(rows, []string{state, "  " + r.Path, describe(r.Action, projects), ""}), append(colors, color)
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
		return term.UsageError("要寫網域。")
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
	a.say("已新增 %s，目標是 %s。", a.url(saved), describe(saved.Action, view.State{}))
	a.hint(ctx, saved)
	return nil
}

// save 把專案自動的網域存成一筆，才能改設定。啟動、停止和切換分支照舊。
func (a *App) save(ctx context.Context, args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return term.UsageError("要寫專案。")
	}
	host := a.Engine.Host(a.settingsOrDefault())
	if host == nil {
		return errors.New("這樣啟動沒有自動接上的功能，改用 devdomain up")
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
	a.say("已把 %s 的網域存起來，網址是 %s。", p.Name, a.url(saved))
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
		return term.UsageError("要寫網域。")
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
		return term.UsageError("")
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
	a.say("%s%s 現在會轉到 %s。", a.url(saved), next.Path, describe(next.Action, view.State{}))
	a.hint(ctx, saved)
	return nil
}

func (a *App) remove(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return term.UsageError("要寫網域。")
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

// hint 在目標連不到時說明怎麼修。
func (a *App) hint(ctx context.Context, s config.Site) {
	sites := []config.Site{s}
	reach := a.Engine.Reach(ctx, config.Config{Settings: a.settingsOrDefault(), Sites: sites})
	for _, line := range a.explainReach(ctx, reach, sites) {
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

// explainReach 說明每個連不到的目標怎麼修。sites 用來分辨是誰在連：https 和好幾個目標的，還是 container 自己連。
func (a *App) explainReach(ctx context.Context, reach map[string]string, sites []config.Site) []string {
	settings := a.settingsOrDefault()
	_, detected := a.Engine.HostAddress(settings)
	direct := fmt.Sprintf("已經開了還是連不到，啟動伺服器時加上 --host %s。", hostaddr.ListenHint(detected))
	through := map[int]bool{}
	for _, s := range sites {
		actions := []config.Action{s.Action}
		for _, r := range s.Rules {
			actions = append(actions, r.Action)
		}
		for _, x := range actions {
			if port, ok := x.Through(); ok {
				through[port] = true
			}
		}
	}
	fix := direct
	if host := a.Engine.Host(settings); host != nil {
		fix = "" // 有 devdomain-host 幫忙連，開在哪個位址都可以
		if _, err := host.State(ctx); err != nil {
			fix = "已經開了還是連不到，執行 devdomain up。"
		}
	}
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
		case target.Local && !through[target.Port]:
			out = append(out, fmt.Sprintf("現在連不到 %s。伺服器還沒開的話，開好就會通。%s", t, direct))
		case target.Local:
			out = append(out, fmt.Sprintf("現在連不到 %s。伺服器還沒開的話，開好就會通。%s", t, fix))
		default:
			out = append(out, fmt.Sprintf("現在連不到 %s。", t))
		}
	}
	return out
}

func (a *App) check(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return term.UsageError("")
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if !a.Engine.Admin.Running(ctx) {
		return errors.New(whyDown)
	}
	reach := a.Engine.Reach(ctx, c)
	bad := a.explainReach(ctx, reach, c.Sites)
	projects := a.projects(ctx, c)
	for _, s := range c.Sites {
		if s.Type != config.TypeProject || c.Paused || s.Paused {
			continue
		}
		if projects.Projects == nil {
			bad = append(bad, "背景程式沒有在跑，看不到專案的狀態。執行 devdomain up。")
			break
		}
		if state, _ := stateOf(s.Action, false, reach, projects); strings.HasSuffix(state, "沒有在跑") {
			bad = append(bad, fmt.Sprintf("%s 的專案沒有在跑。用 devdomain server start 啟動。", s.Title()))
		}
	}
	if len(bad) == 0 {
		a.say("沒有問題。檢查了 %d 個網域、%d 個目標。", len(c.Sites), len(reach))
		return nil
	}
	for _, line := range bad {
		a.say("%s", line)
	}
	return fmt.Errorf("有 %d 個目標連不到", len(bad))
}
