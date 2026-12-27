package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/host/registry"
	"devdomain/internal/term"
)

type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

// Usage 列在 devdomain help 後面。
const Usage = `專案（自動接上的開發 server）：
  server [--json]                     列出專案、每一份的分支和 port。--json 給腳本和 AI 工具讀
  server start <專案> [分支] [--use]  啟動，等到打得開才結束。加 --use 會切換過去
  server stop <專案> [分支] [--yes]   停掉 server
  server restart <專案> [分支]        重新啟動從 DevDomain 啟動的 server
  server logs <專案> [分支] [-n 行數] [-f]  看 log。加 -f 會持續顯示
  server use <專案> [分支]            切換目前使用的那一份
  server edit <專案> [參數=值 ...]    修改專案設定。不寫參數就列出目前的值
  server rm <專案>                    從清單移除沒有在跑的專案
  run [--as 專案] <指令>              在目前的終端機啟動，用空的 port，並接上專案
  不寫分支就是主資料夾。start、stop、restart、logs 加上 --only api 只處理其中一個 server`

type command struct {
	client *Client
	state  State
	in     io.Reader
	out    io.Writer
}

// Run 執行 devdomain server 指令。結束代碼跟其他指令一樣：0 成功，1 失敗，2 用法不對。
func Run(args []string, o Options, in io.Reader, out, errOut io.Writer) int {
	c := &command{client: NewClient(o), in: in, out: out}
	err := c.run(args)
	var usage usageError
	var problems config.Problems
	switch {
	case err == nil:
		return 0
	case errors.As(err, &usage):
		if usage.message != "" {
			fmt.Fprintln(errOut, usage.message)
		}
		fmt.Fprintf(errOut, "用法：\n%s\n", Usage)
		return 2
	case errors.As(err, &problems):
		for _, p := range problems {
			fmt.Fprintln(errOut, p.Message)
		}
	default:
		fmt.Fprintln(errOut, err)
	}
	return 1
}

func (c *command) say(format string, args ...any) { fmt.Fprintf(c.out, format+"\n", args...) }

func (c *command) run(args []string) error {
	if len(args) == 0 || args[0] != "server" {
		return usageError{}
	}
	if len(args) == 1 {
		return c.list()
	}
	action, rest := args[1], args[2:]
	if action == "--json" && len(rest) == 0 {
		return c.listJSON()
	}
	actions := map[string]func(registry.ProjectState, []string) error{
		"start": c.start, "stop": c.stop, "restart": c.restart, "logs": c.logs, "use": c.use, "edit": c.edit, "rm": c.remove,
	}
	act, ok := actions[action]
	switch {
	case (action == "list" || action == "ls") && len(rest) == 0:
		return c.list()
	case !ok:
		return usageError{fmt.Sprintf("沒有「server %s」這個指令。", action)}
	case len(rest) == 0:
		return usageError{"要寫專案。"}
	}
	s, err := c.client.State()
	if err != nil {
		return err
	}
	c.state = s
	name := strings.TrimSuffix(strings.ToLower(rest[0]), ".localhost")
	i := slices.IndexFunc(s.Projects, func(p registry.ProjectState) bool { return p.Name == name })
	if i < 0 {
		if len(s.Projects) == 0 {
			return errors.New("還沒有任何專案。把開發 server 開起來，就會自己出現")
		}
		return fmt.Errorf("找不到「%s」。目前有：%s", rest[0], join(s.Projects, func(p registry.ProjectState) string { return p.Name }))
	}
	return act(s.Projects[i], rest[1:])
}

type listedServer struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Port  int    `json:"port"` // 還在啟動時是 0
	URL   string `json:"url"`
}

type listedCopy struct {
	Name    string         `json:"name"` // 主資料夾是 main
	Branch  string         `json:"branch"`
	URL     string         `json:"url"` // 固定接到這一份的網址
	Servers []listedServer `json:"servers"`
}

type listedProject struct {
	Name   string       `json:"name"`
	Folder string       `json:"folder"`
	URL    string       `json:"url"`
	Now    string       `json:"now"` // url 現在接到哪一份
	Copies []listedCopy `json:"copies"`
}

func (c *command) listJSON() error {
	s, err := c.client.State()
	if err != nil {
		return err
	}
	out := []listedProject{}
	for _, p := range s.Projects {
		project := listedProject{p.Name, p.Folder, s.url(p.Name + ".localhost"), p.Now, []listedCopy{}}
		for _, x := range p.Copies {
			copy := listedCopy{x.Key, x.Branch, s.url(x.Domain), []listedServer{}}
			for _, one := range x.Servers {
				server := serverOf(p, one.Path)
				domain := x.Domain
				if server.Label != "" {
					domain = server.Label + "." + domain
				}
				listed := listedServer{p.ServerTitle(server), one.State, 0, s.url(domain)}
				if len(one.Ports) > 0 {
					listed.Port = one.Ports[0]
				}
				copy.Servers = append(copy.Servers, listed)
			}
			project.Copies = append(project.Copies, copy)
		}
		out = append(out, project)
	}
	encoder := json.NewEncoder(c.out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(out)
}

// url 是網域的網址。https 不是開在 443 時要帶 port。
func (s State) url(domain string) string {
	if s.HTTPSPort != 443 && s.HTTPSPort != 0 {
		domain += ":" + strconv.Itoa(s.HTTPSPort)
	}
	return "https://" + domain
}

func join[T any](list []T, text func(T) string) string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = text(x)
	}
	return strings.Join(out, "、")
}

// portsOf 說明每個 server 開在哪裡，還在啟動或改用別台主機的也寫出來。
func portsOf(p registry.ProjectState, c registry.Copy) string {
	var out []string
	add := func(s registry.Server, sep, text string) {
		if len(p.Servers) > 1 {
			text = p.ServerTitle(s) + sep + text
		}
		out = append(out, text)
	}
	for _, s := range p.Servers {
		if s.Away {
			add(s, "", "用 "+hostOf(s.Remote))
			continue
		}
		for _, x := range c.Servers {
			switch {
			case x.Path != s.Path:
			case x.State == "running":
				add(s, " ", join(x.Ports, strconv.Itoa))
			case x.State == "starting":
				add(s, " ", "啟動中")
			default:
				add(s, " ", "停止中")
			}
		}
	}
	return strings.Join(out, "、")
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.Host
}

func (c *command) list() error {
	s, err := c.client.State()
	if err != nil {
		return err
	}
	c.state = s
	if len(s.Projects) == 0 {
		c.say("還沒有任何專案。把開發 server 開起來，就會自己出現。")
	} else {
		rows, colors := [][]string{{"專案", "目前使用", "port", "網址", "分支"}}, []string{term.Bold}
		for _, p := range s.Projects {
			if len(p.Copies) == 0 {
				ports := portsOf(p, registry.Copy{}) // 改用別台主機的，本機沒開也能用
				if ports == "" {
					ports = "平常是 " + join(p.Servers, func(s registry.Server) string { return strconv.Itoa(s.Port) })
				}
				rows, colors = append(rows, []string{p.Name, "○ 沒有在跑", ports, "", ""}), append(colors, term.Gray)
			}
			for i, x := range p.Copies {
				row, color := []string{"", "○ " + x.Title, portsOf(p, x), c.state.url(x.Domain), x.Branch}, term.Gray
				if x.Key == p.Now {
					row[1], row[3], color = "● "+x.Title, c.state.url(p.Name+".localhost"), term.Green
				}
				if p.Off {
					row[1], color = "○ "+x.Title+"（已關閉）", term.Gray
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
			c.say("\n%s 的 port %d 被%s佔住，還接不過來。", p.Name, x.Port, registry.Before(registry.After(x.By)))
		}
		for _, f := range p.Failures {
			c.say("\n%s（%s）的%s，原因：%s", p.Name, f.Title, registry.After(headlineOf(p, f)), reasonOf(p, f))
		}
	}
	if len(s.Unknown) > 0 {
		c.say("\n認不出專案的 server：")
		for _, x := range s.Unknown {
			c.say("  %d  %s", x.Port, x.Command)
		}
	}
	return nil
}

// reasonOf 用一行說明為什麼失敗。
func reasonOf(p registry.ProjectState, f registry.Failure) string {
	if f.Log {
		return logsCommand(p, f)
	}
	return strings.Join(f.Lines, " ")
}

// pick 用分支名稱或 worktree 名稱找一份在跑的。沒寫就是主資料夾。
func pick(p registry.ProjectState, name string) (registry.Copy, error) {
	if name == "" {
		name = "main"
	}
	for _, x := range p.Copies {
		if x.Key == name || x.Title == name || (x.Branch == name && name != "") {
			return x, nil
		}
	}
	if len(p.Copies) == 0 {
		return registry.Copy{}, fmt.Errorf("%s 沒有在跑", p.Name)
	}
	return registry.Copy{}, fmt.Errorf("%s 沒有「%s」在跑。目前有：%s", p.Name, name, join(p.Copies, func(c registry.Copy) string { return c.Title }))
}

func (c *command) use(p registry.ProjectState, args []string) error {
	name := "main"
	switch len(args) {
	case 0:
	case 1:
		name = args[0]
	default:
		return usageError{}
	}
	x, err := pick(p, name)
	if err != nil {
		return err
	}
	if err := c.client.send("POST", "use", map[string]string{"project": p.ID, "copy": x.Key}, nil); err != nil {
		return err
	}
	c.say("%s 現在用%s。已經打開的頁面要重新整理。", c.state.url(p.Name+".localhost"), registry.After(x.Title))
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
			return errors.New("要填 on 或 off")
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
		{"name", p.Name, setText(&p.Name), "網域名稱，不用寫 .localhost"},
		{"redirect", word(p.Redirect), onOff(&p.Redirect), "從瀏覽器打開平常的 port 時，自動轉到 https 網域"},
		{"auto", word(auto), onOff(&auto), "自動接上，off 是暫停"},
		{"with", join(p.With, c.nameOf), c.setWith(&p.With), "啟動時要一起啟動的專案，用逗號隔開"},
	}
	for i := range p.Servers {
		s := &p.Servers[i]
		prefix := ""
		if s.Label != "" {
			prefix = s.Label + "."
			params = append(params, param{prefix + "name", s.Label, setText(&s.Label), "網域前面那一段"})
		}
		together, verify := !s.Skip, !s.AnyCert
		guess := "啟動指令"
		if s.Command == "" && state.Guesses[s.Path] != "" {
			guess += "，沒填就用 " + state.Guesses[s.Path]
		}
		params = append(params,
			param{prefix + "port", strconv.Itoa(s.Port), func(v string) (err error) {
				if s.Port, err = strconv.Atoi(v); err != nil {
					return errors.New("port 要填數字")
				}
				return nil
			}, "平常的 port"},
			param{prefix + "command", s.Command, setText(&s.Command), guess},
			param{prefix + "start", word(together), func(v string) error { err := onOff(&together)(v); s.Skip = !together; return err }, "啟動專案時一起啟動"},
			param{prefix + "remote", s.Remote, setText(&s.Remote), "別台主機的網址"},
			param{prefix + "useremote", word(s.Away), onOff(&s.Away), "平常的 port 和網域改接到別台主機"},
			param{prefix + "verify", word(verify), func(v string) error { err := onOff(&verify)(v); s.AnyCert = !verify; return err }, "檢查別台主機的憑證"},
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
	for _, arg := range args {
		name, value, ok := strings.Cut(arg, "=")
		i := slices.IndexFunc(params, func(x param) bool { return x.name == name })
		if !ok || i < 0 {
			return fmt.Errorf("沒有「%s」這個參數。可以改的有：%s", arg, join(params, func(x param) string { return x.name }))
		}
		if err := params[i].set(value); err != nil {
			return fmt.Errorf("%s：%w", name, err)
		}
	}
	p.Off = !auto
	if err := c.client.send("PUT", "project", p, nil); err != nil {
		return err
	}
	c.say("已修改 %s。", state.Name)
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
		for name := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ',' || r == '、' || r == ' ' }) {
			i := slices.IndexFunc(c.state.Projects, func(p registry.ProjectState) bool { return p.Name == strings.ToLower(name) })
			if i < 0 {
				return fmt.Errorf("找不到「%s」這個專案", name)
			}
			ids = append(ids, c.state.Projects[i].ID)
		}
		*into = ids
		return nil
	}
}

func (c *command) remove(p registry.ProjectState, args []string) error {
	if len(args) > 0 {
		return usageError{}
	}
	if len(p.Copies) > 0 {
		return fmt.Errorf("%s 還在跑，移除了也會馬上出現。先停掉再移除", p.Name)
	}
	if err := c.client.send("DELETE", "project/"+p.ID, nil, nil); err != nil {
		return err
	}
	c.say("已移除 %s。之後又開了 server，會重新出現。", p.Name)
	return nil
}
