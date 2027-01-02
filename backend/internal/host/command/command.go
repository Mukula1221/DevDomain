// Package command 是在使用者電腦上執行的指令：devdomain server 和 devdomain run。
package command

import (
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/sdk"
	"devdomain/internal/host/view"
	"devdomain/internal/term"
	"devdomain/lang"
)

//go:embed usage.txt usage.en.txt
var usages embed.FS

// Usage 列在 devdomain help 後面。
func Usage(c lang.Code) string {
	file := "usage.txt"
	if lang.Short(c) == lang.English {
		file = "usage.en.txt"
	}
	b, err := usages.ReadFile(file)
	if err != nil {
		panic(err) // 編譯時就包進來了，不會發生
	}
	return strings.TrimSpace(string(b))
}

type command struct {
	options control.Options
	client  *control.Client
	lang    lang.Code
	state   view.State
	in      io.Reader
	out     io.Writer
}

// Run 執行 devdomain server 和 upgrade 指令。結束代碼跟其他指令一樣：0 成功，1 失敗，2 用法不對。
func Run(args []string, o control.Options, in io.Reader, out, errOut io.Writer) int {
	c := &command{options: o, client: control.Local(o), lang: o.Lang, in: in, out: out}
	c.client.By = events.Command
	err := c.run(args)
	var usage term.UsageError
	var problems config.Problems
	switch {
	case err == nil:
		return 0
	case errors.As(err, &usage):
		if usage.Why != nil {
			fmt.Fprintln(errOut, usage.In(o.Lang))
		}
		fmt.Fprintf(errOut, "%s\n%s\n", lang.T("用法：").In(o.Lang), Usage(o.Lang))
		return 2
	case errors.As(err, &problems):
		for _, p := range problems.Said(o.Lang) {
			fmt.Fprintln(errOut, p.Message)
		}
	default:
		fmt.Fprintln(errOut, lang.Say(o.Lang, err))
	}
	return 1
}

func (c *command) call(method, action string, body, into any) error {
	return c.client.Call(context.Background(), method, action, body, into)
}

func (c *command) t(source string, args ...any) string { return lang.T(source, args...).In(c.lang) }

func (c *command) say(source string, args ...any) { fmt.Fprintln(c.out, c.t(source, args...)) }

func (c *command) run(args []string) error {
	if len(args) > 0 && args[0] == "upgrade" {
		return c.upgrade(args[1:])
	}
	if len(args) > 0 && args[0] == "group" {
		return c.group(args[1:])
	}
	if len(args) > 0 && args[0] == "container" {
		return c.container(args[1:])
	}
	if len(args) == 0 || args[0] != "server" {
		return term.Usage(nil)
	}
	if len(args) == 1 {
		return c.list()
	}
	action, rest := args[1], args[2:]
	if action == "--json" && len(rest) == 0 {
		return c.listJSON()
	}
	if action == "stop" && len(rest) == 1 && rest[0] == "--all" {
		return c.stopAll()
	}
	if action == "add" {
		return c.add(rest)
	}
	actions := map[string]func(registry.ProjectState, []string) error{
		"start": c.start, "stop": c.stop, "restart": c.restart, "logs": c.logs, "use": c.use, "edit": c.edit, "rm": c.remove,
	}
	act, ok := actions[action]
	switch {
	case (action == "list" || action == "ls") && len(rest) == 0:
		return c.list()
	case !ok:
		return term.Usage(lang.T("沒有「server {action}」這個指令。", action))
	case len(rest) == 0:
		return term.Usage(lang.T("請指定專案。"))
	}
	s, err := c.client.State(context.Background())
	if err != nil {
		return err
	}
	c.state = s
	p, err := s.Find(rest[0])
	if err != nil {
		return err
	}
	return act(p, rest[1:])
}

func (c *command) listJSON() error {
	s, err := c.client.State(context.Background())
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(c.out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(view.List(s, c.lang))
}

// portsOf 說明每個 server 開在哪裡，還在啟動或改用別台主機的也寫出來。
func (c *command) portsOf(p registry.ProjectState, x registry.Copy) string {
	var out lang.Words
	add := func(s registry.Server, what any) {
		if len(p.Servers) > 1 {
			what = p.ServerTitle(s).In(c.lang) + " " + lang.Say(c.lang, what)
		}
		out = append(out, what)
	}
	for _, s := range p.Servers {
		if s.Away {
			add(s, lang.T("使用{host}", hostOf(s.Remote)))
			continue
		}
		for _, one := range x.Servers {
			switch {
			case one.Path != s.Path:
			case one.State == "running":
				add(s, lang.Join(one.Ports))
			case one.State == "starting":
				add(s, lang.T("啟動中"))
			default:
				add(s, lang.T("停止中"))
			}
		}
	}
	return out.In(c.lang)
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.Host
}

func (c *command) list() error {
	s, err := c.client.State(context.Background())
	if err != nil {
		return err
	}
	c.state = s
	if len(s.Projects) == 0 {
		c.say("尚無專案。啟動伺服器後會自動顯示。")
	} else {
		rows, colors := [][]string{{c.t("專案"), c.t("目前使用"), "port", c.t("網址"), c.t("分支")}}, []string{term.Bold}
		for _, p := range s.Projects {
			if len(p.Copies) == 0 {
				ports := c.portsOf(p, registry.Copy{}) // 改用別台主機的，本機沒開也能用
				if ports == "" {
					ports = c.t("固定{ports}", view.Join(p.Servers, func(s registry.Server) int { return s.Port }))
				}
				why := c.t("○ 未執行")
				switch {
				case p.Gone:
					why = c.t("○ 找不到資料夾")
				case p.Off:
					why = c.t("○ 已暫停｜專案")
				}
				rows, colors = append(rows, []string{p.Name, why, ports, "", ""}), append(colors, term.Gray)
			}
			for i, x := range p.Copies {
				row, color := []string{"", "○ " + x.Title, c.portsOf(p, x), c.state.CopyURL(x, p.Main()), x.Branch}, term.Gray
				if x.Key == p.Now {
					row[1], row[3], color = "● "+x.Title, c.state.ProjectURL(p), term.Green
				}
				if p.Off {
					row[1], color = c.t("○ {copy}（已暫停）", x.Title), term.Gray
				}
				if i == 0 {
					row[0] = p.Name
				}
				rows, colors = append(rows, row), append(colors, color)
			}
		}
		term.Colored(c.out, rows, colors, 1)
	}
	for _, p := range s.Projects {
		for _, x := range p.Conflicts {
			c.say("")
			c.say("{name}的 port {port}被{by}佔用，無法接管。", p.Name, x.Port, x.By)
		}
		for _, f := range p.Failures {
			c.say("")
			c.say("{name}（{title}）的{what}，原因：{why}", p.Name, f.Title, view.Headline(p, f), reasonOf(p, f))
		}
	}
	if len(s.Containers) > 0 {
		c.say("")
		c.say("container：")
		c.containers(view.Containers(s))
	}
	if len(s.Unknown) > 0 {
		c.say("")
		c.say("無法辨識專案的伺服器：")
		for _, x := range s.Unknown {
			fmt.Fprintf(c.out, "  %d  %s\n", x.Port, x.Command)
		}
	}
	return nil
}

func (c *command) containers(list []view.Container) {
	var rows [][]string
	for _, x := range list {
		state, port := c.t("○ 未執行"), ""
		if x.Running {
			state = c.t("● 執行中")
		}
		if x.Port > 0 {
			port = strconv.Itoa(x.Port)
		}
		rows = append(rows, []string{"  " + x.Name, state, port, cmp.Or(x.URL, x.Note)})
	}
	paint := term.Painter(c.out)
	term.Table(c.out, rows, func(row, col int, s string) string {
		switch {
		case col != 1:
			return s
		case list[row].Running:
			return paint(term.Green, s)
		}
		return paint(term.Gray, s)
	})
}

// reasonOf 用一行說明為什麼失敗。
func reasonOf(p registry.ProjectState, f registry.Failure) string {
	if f.Log {
		return view.LogsCommand(p, f)
	}
	return strings.Join(f.Lines, " ")
}

func (c *command) use(p registry.ProjectState, args []string) error {
	name := "main"
	switch len(args) {
	case 0:
	case 1:
		name = args[0]
	default:
		return term.Usage(nil)
	}
	x, err := view.Running(p, name)
	if err != nil {
		return err
	}
	if err := c.call("POST", "use", map[string]string{"project": p.ID, "copy": x.Key}, nil); err != nil {
		return err
	}
	c.say("{url}已切換到{title}。請重新整理已開啟的頁面。", c.state.ProjectURL(p), x.Title)
	return nil
}

type param struct {
	name, value string
	set         func(string) error
	tip         string
}

func setText(into *string) func(string) error {
	return func(v string) error { *into = v; return nil }
}

func onOff(into *bool) func(string) error {
	return func(v string) error {
		if v != "on" && v != "off" {
			return lang.T("必須是 on 或 off")
		}
		*into = v == "on"
		return nil
	}
}

func word(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (c *command) edit(state registry.ProjectState, args []string) error {
	p, auto := state.Project, !state.Off
	params := []param{
		{"name", p.Name, setText(&p.Name), c.t("網域名稱，不含 .localhost")},
		{"redirect", word(p.Redirect), onOff(&p.Redirect), c.t("從瀏覽器開啟固定 port 時，自動轉址到 https 網域")},
		{"auto", word(auto), onOff(&auto), c.t("自動偵測，off 代表暫停")},
		{"group", c.groupName(p.Group), c.setGroup(&p.Group), c.t("一起啟動的群組。留空代表只啟動自己")},
		{"wake", word(p.Wake), onOff(&p.Wake), c.t("開啟網址時自動啟動")},
		{"idle", p.Idle, setText(&p.Idle), c.t("閒置後自動停止的時間，例如 30m。留空代表不停止")},
		{"console", word(p.Console), onOff(&p.Console), c.t("將瀏覽器錯誤寫入 log")},
		{"badge", word(p.Badge), onOff(&p.Badge), c.t("在網頁角落顯示分支名稱")},
		{"install", word(p.Install), onOff(&p.Install), c.t("缺少套件時自動安裝")},
		{"files", strings.ReplaceAll(p.Files, "\n", ","), func(v string) error { p.Files = strings.ReplaceAll(v, ",", "\n"); return nil }, c.t("複製到新分支的檔案，以逗號分隔，寫法跟 .gitignore 一樣")},
	}
	for i := range p.Servers {
		s := &p.Servers[i]
		prefix := ""
		if s.Label != "" {
			prefix = s.Label + "."
			params = append(params, param{prefix + "name", s.Label, setText(&s.Label), c.t("網域前面那一段")})
		}
		together, verify := !s.Skip, !s.AnyCert
		guess := c.t("啟動指令")
		if s.Command == "" && state.Guesses[s.Path] != "" {
			guess = c.t("啟動指令，留空時使用{command}", state.Guesses[s.Path])
		}
		params = append(params,
			param{prefix + "port", strconv.Itoa(s.Port), setPort(&s.Port), c.t("固定 port")},
			param{prefix + "command", s.Command, setText(&s.Command), guess},
			param{prefix + "env", strings.ReplaceAll(s.Env, "\n", " "), func(v string) error {
				name, value, ok := strings.Cut(v, "=")
				if !ok {
					return lang.T("格式應為 env=名稱=內容")
				}
				s.Env = sdk.Set(s.Env, name, value)
				return nil
			}, c.t("啟動時的環境變數，一次設定一個，例如 env=NODE_ENV=development。內容留空時移除")},
			param{prefix + "start", word(together), func(v string) error { err := onOff(&together)(v); s.Skip = !together; return err }, c.t("啟動專案時一起啟動")},
			param{prefix + "remote", s.Remote, setText(&s.Remote), c.t("其他主機的網址")},
			param{prefix + "useremote", word(s.Away), onOff(&s.Away), c.t("將固定 port 和網域改為其他主機")},
			param{prefix + "verify", word(verify), func(v string) error { err := onOff(&verify)(v); s.AnyCert = !verify; return err }, c.t("驗證其他主機的憑證")},
		)
	}
	if len(args) == 0 {
		var rows [][]string
		for _, x := range params {
			rows = append(rows, []string{x.name, x.value, x.tip})
		}
		paint := term.Painter(c.out)
		term.Table(c.out, rows, func(_, col int, s string) string {
			if col == 2 {
				return paint(term.Gray, s)
			}
			return s
		})
		return nil
	}
	if err := fill(params, args); err != nil {
		return err
	}
	p.Off = !auto
	if err := c.call("PUT", "project", p, nil); err != nil {
		return err
	}
	c.say("已修改{name}。", state.Name)
	return nil
}

// fill 把 參數=值 填進去。
func fill(params []param, args []string) error {
	for _, arg := range args {
		name, value, ok := strings.Cut(arg, "=")
		i := slices.IndexFunc(params, func(x param) bool { return x.name == name })
		if !ok || i < 0 {
			return lang.T("沒有「{arg}」這個參數。可用的參數：{names}", arg, view.Join(params, func(x param) string { return x.name }))
		}
		if err := params[i].set(value); err != nil {
			return lang.T("{name}：{why}", name, err)
		}
	}
	return nil
}

func setPort(into *int) func(string) error {
	return func(v string) (err error) {
		if *into, err = strconv.Atoi(v); err != nil {
			return lang.T("port 必須是數字")
		}
		return nil
	}
}

func (c *command) add(args []string) error {
	if len(args) == 0 {
		return term.Usage(lang.T("請指定資料夾。"))
	}
	folder, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	n := registry.Addition{Folder: folder}
	if err := fill([]param{{name: "command", set: setText(&n.Command)}, {name: "name", set: setText(&n.Name)}, {name: "port", set: setPort(&n.Port)}}, args[1:]); err != nil {
		return err
	}
	var got registry.Added
	if err := c.call("POST", "project", n, &got); err != nil {
		return err
	}
	if c.state, err = c.client.State(context.Background()); err != nil {
		return err
	}
	c.say("已加入{name}，網址為{url}。請執行 devdomain server start {name}啟動。", c.nameOf(got.Project), c.state.URL(got.Domain+".localhost"))
	return nil
}

// nameOf 把專案的編號換成名稱。
func (c *command) nameOf(id string) string {
	if i := slices.IndexFunc(c.state.Projects, func(p registry.ProjectState) bool { return p.ID == id }); i >= 0 {
		return c.state.Projects[i].Name
	}
	return id
}

func (c *command) groupName(id string) string {
	if i := slices.IndexFunc(c.state.Groups, func(g registry.GroupState) bool { return g.ID == id }); i >= 0 {
		return c.state.Groups[i].Name
	}
	return ""
}

func (c *command) setGroup(into *string) func(string) error {
	return func(name string) error {
		i := slices.IndexFunc(c.state.Groups, func(g registry.GroupState) bool { return g.Name == name })
		if name != "" && i < 0 {
			return lang.T("找不到「{name}」這個群組", name)
		}
		if *into = ""; i >= 0 {
			*into = c.state.Groups[i].ID
		}
		return nil
	}
}

func (c *command) remove(p registry.ProjectState, args []string) error {
	o, err := parse(args, "--only")
	if err != nil {
		return err
	}
	if o.copy != "" {
		return term.Usage(nil)
	}
	servers, err := view.Only(p, o.only)
	if err != nil {
		return err
	}
	what, action := lang.Raw(p.Name), "project/"+p.ID
	if len(servers) > 0 {
		what = lang.T("{name}的{server}", p.Name, p.ServerTitle(view.ServerOf(p, servers[0])))
		action += "?" + url.Values{"server": servers}.Encode()
	}
	if slices.ContainsFunc(p.Copies, func(x registry.Copy) bool {
		return len(servers) == 0 || view.StateOf(p, x.Key, servers[0]) != ""
	}) {
		return lang.T("{what}執行中，移除後會重新顯示。請先停止再移除", what)
	}
	if err := c.call("DELETE", action, nil, nil); err != nil {
		return err
	}
	c.say("已移除{what}。再次啟動伺服器時會重新顯示。", what)
	return nil
}
