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
		return term.Usage(lang.T("要寫專案。"))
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
			add(s, lang.T("用{host}", hostOf(s.Remote)))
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
		c.say("還沒有任何專案。把伺服器開起來，就會自己出現。")
	} else {
		rows, colors := [][]string{{c.t("專案"), c.t("目前使用"), "port", c.t("網址"), c.t("分支")}}, []string{term.Bold}
		for _, p := range s.Projects {
			if len(p.Copies) == 0 {
				ports := c.portsOf(p, registry.Copy{}) // 改用別台主機的，本機沒開也能用
				if ports == "" {
					ports = c.t("平常是{ports}", view.Join(p.Servers, func(s registry.Server) int { return s.Port }))
				}
				why := c.t("○ 沒有在跑")
				switch {
				case p.Gone:
					why = c.t("○ 找不到資料夾")
				case p.Off:
					why = c.t("○ 暫停中")
				}
				rows, colors = append(rows, []string{p.Name, why, ports, "", ""}), append(colors, term.Gray)
			}
			for i, x := range p.Copies {
				row, color := []string{"", "○ " + x.Title, c.portsOf(p, x), c.state.CopyURL(x, p.Main()), x.Branch}, term.Gray
				if x.Key == p.Now {
					row[1], row[3], color = "● "+x.Title, c.state.ProjectURL(p), term.Green
				}
				if p.Off {
					row[1], color = c.t("○ {copy}（暫停中）", x.Title), term.Gray
				}
				if i == 0 {
					row[0] = p.Name
				}
				rows, colors = append(rows, row), append(colors, color)
			}
		}
		paint := term.Painter(c.out)
		term.Table(c.out, rows, func(row, col int, s string) string {
			if row == 0 || col == 1 {
				return paint(colors[row], s)
			}
			return s
		})
	}
	for _, p := range s.Projects {
		for _, x := range p.Conflicts {
			c.say("")
			c.say("{name}的 port {port}被{by}佔住，還接不過來。", p.Name, x.Port, x.By)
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
		c.say("認不出專案的伺服器：")
		for _, x := range s.Unknown {
			fmt.Fprintf(c.out, "  %d  %s\n", x.Port, x.Command)
		}
	}
	return nil
}

func (c *command) containers(list []view.Container) {
	var rows [][]string
	for _, x := range list {
		state, port := c.t("○ 沒有在跑"), ""
		if x.Running {
			state = c.t("● 在跑")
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
	c.say("{url}現在用{title}。已經打開的頁面要重新整理。", c.state.ProjectURL(p), x.Title)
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
			return lang.T("要填 on 或 off")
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
		{"name", p.Name, setText(&p.Name), c.t("網域名稱，不用寫 .localhost")},
		{"redirect", word(p.Redirect), onOff(&p.Redirect), c.t("從瀏覽器打開平常的 port 時，自動轉到 https 網域")},
		{"auto", word(auto), onOff(&auto), c.t("自動接上，off 是暫停")},
		{"with", view.Join(p.With, c.nameOf).In(c.lang), c.setWith(&p.With), c.t("啟動時要一起啟動的專案，用逗號隔開")},
		{"wake", word(p.Wake), onOff(&p.Wake), c.t("打開網址時自動啟動")},
		{"idle", p.Idle, setText(&p.Idle), c.t("多久沒有人用就停掉，例如 30m。空白是不停")},
		{"console", word(p.Console), onOff(&p.Console), c.t("把瀏覽器的錯誤寫進 log")},
		{"badge", word(p.Badge), onOff(&p.Badge), c.t("網頁角落標示分支")},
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
			guess = c.t("啟動指令，沒填就用{command}", state.Guesses[s.Path])
		}
		params = append(params,
			param{prefix + "port", strconv.Itoa(s.Port), setPort(&s.Port), c.t("平常的 port")},
			param{prefix + "command", s.Command, setText(&s.Command), guess},
			param{prefix + "env", strings.ReplaceAll(s.Env, "\n", " "), func(v string) error {
				name, value, ok := strings.Cut(v, "=")
				if !ok {
					return lang.T("要寫成 env=名稱=內容")
				}
				s.Env = sdk.Set(s.Env, name, value)
				return nil
			}, c.t("啟動時加的環境變數，一次改一個，例如 env=NODE_ENV=development。內容空白就拿掉")},
			param{prefix + "start", word(together), func(v string) error { err := onOff(&together)(v); s.Skip = !together; return err }, c.t("啟動專案時一起啟動")},
			param{prefix + "remote", s.Remote, setText(&s.Remote), c.t("別台主機的網址")},
			param{prefix + "useremote", word(s.Away), onOff(&s.Away), c.t("平常的 port 和網域改接到別台主機")},
			param{prefix + "verify", word(verify), func(v string) error { err := onOff(&verify)(v); s.AnyCert = !verify; return err }, c.t("檢查別台主機的憑證")},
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
			return lang.T("沒有「{arg}」這個參數。可以改的有：{names}", arg, view.Join(params, func(x param) string { return x.name }))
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
			return lang.T("port 要填數字")
		}
		return nil
	}
}

func (c *command) add(args []string) error {
	if len(args) == 0 {
		return term.Usage(lang.T("要寫資料夾。"))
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
	c.say("已加進{name}，網址是{url}。用 devdomain server start {name}啟動。", c.nameOf(got.Project), c.state.URL(got.Domain+".localhost"))
	return nil
}

// nameOf 把專案的編號換成名稱。
func (c *command) nameOf(id string) string {
	if i := slices.IndexFunc(c.state.Projects, func(p registry.ProjectState) bool { return p.ID == id }); i >= 0 {
		return c.state.Projects[i].Name
	}
	return id
}

func (c *command) setWith(into *[]string) func(string) error {
	return func(value string) error {
		ids := []string{}
		for name := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ',' || r == '、' || r == ' ' }) { // i18n-ignore 使用者打的
			i := slices.IndexFunc(c.state.Projects, func(p registry.ProjectState) bool { return p.Name == strings.ToLower(name) })
			if i < 0 {
				return lang.T("找不到「{name}」這個專案", name)
			}
			ids = append(ids, c.state.Projects[i].ID)
		}
		*into = ids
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
		return lang.T("{what}還在跑，移除了也會馬上出現。先停掉再移除", what)
	}
	if err := c.call("DELETE", action, nil, nil); err != nil {
		return err
	}
	c.say("已移除{what}。之後又開了伺服器，會重新出現。", what)
	return nil
}
