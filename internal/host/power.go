package host

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/host/registry"
	"devdomain/internal/term"
)

// options 是 start、stop、restart、logs 共用的選項。
type options struct {
	copy             string // 使用者寫的分支，空白是主資料夾
	only             string
	use, yes, follow bool
	lines            int
}

func parse(args []string, allowed ...string) (o options, err error) {
	o.lines = 50
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			if o.copy != "" {
				return o, usageError{}
			}
			o.copy = arg
			continue
		}
		if arg == "-y" {
			arg = "--yes"
		}
		if !slices.Contains(allowed, arg) {
			return o, usageError{fmt.Sprintf("沒有「%s」這個選項。", arg)}
		}
		switch arg {
		case "--use":
			o.use = true
		case "--yes":
			o.yes = true
		case "-f":
			o.follow = true
		case "--only":
			if i++; i >= len(args) {
				return o, usageError{"--only 後面要寫 server 的名稱。"}
			}
			o.only = args[i]
		case "-n":
			if i++; i >= len(args) {
				return o, usageError{"-n 後面要寫行數。"}
			}
			if o.lines, err = strconv.Atoi(args[i]); err != nil || o.lines < 1 {
				return o, usageError{"-n 後面要寫行數。"}
			}
		}
	}
	return o, nil
}

// folder 用資料夾名稱或分支名稱找一份，不管有沒有在跑。
func folder(p registry.ProjectState, name string) (registry.Folder, error) {
	if name == "" {
		name = "main"
	}
	for _, x := range p.Folders {
		if x.Key == name || x.Title == name || x.Branch == name {
			return x, nil
		}
	}
	return registry.Folder{}, fmt.Errorf("%s 沒有「%s」這個分支。可以啟動的有：%s", p.Name, name, join(p.Folders, func(f registry.Folder) string { return f.Title }))
}

// only 找出使用者指定的 server，沒指定是空的。畫面上的稱呼、網域前面那一段、資料夾名稱都認得。
func only(p registry.ProjectState, name string) ([]string, error) {
	if name == "" {
		return nil, nil
	}
	for _, s := range p.Servers {
		if slices.Contains([]string{p.ServerTitle(s), s.Label, s.Path, path.Base(s.Path)}, name) {
			return []string{s.Path}, nil
		}
	}
	return nil, fmt.Errorf("%s 沒有「%s」這個 server。目前有：%s", p.Name, name, join(p.Servers, func(s registry.Server) string { return p.ServerTitle(s) }))
}

func serverOf(p registry.ProjectState, path string) registry.Server {
	if i := slices.IndexFunc(p.Servers, func(s registry.Server) bool { return s.Path == path }); i >= 0 {
		return p.Servers[i]
	}
	return registry.Server{Path: path}
}

func (c *command) start(p registry.ProjectState, args []string) error {
	o, err := parse(args, "--only", "--use")
	if err != nil {
		return err
	}
	at, err := folder(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := only(p, o.only)
	if err != nil {
		return err
	}
	return c.launch("start", p, at.Key, at.Title, map[string]any{"project": p.ID, "copy": at.Key, "servers": servers, "use": o.use})
}

func (c *command) restart(p registry.ProjectState, args []string) error {
	o, err := parse(args, "--only")
	if err != nil {
		return err
	}
	x, err := pick(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := only(p, o.only)
	if err != nil {
		return err
	}
	return c.launch("restart", p, x.Key, x.Title, map[string]any{"project": p.ID, "copy": x.Key, "servers": servers})
}

// launch 送出之後等到都打得開，或有人失敗。
func (c *command) launch(action string, p registry.ProjectState, key, title string, body map[string]any) error {
	var got startAnswer
	if err := c.client.send("POST", action, body, &got); err != nil {
		return err
	}
	c.state = got.State
	c.say("正在啟動 %s 的%s：%s", p.Name, registry.After(title), join(got.Started, func(path string) string { return p.ServerTitle(serverOf(p, path)) }))
	if len(got.Also) > 0 {
		c.say("也一起啟動：%s", strings.Join(got.Also, "、"))
	}
	for _, why := range got.Skipped {
		c.say("%s", why)
	}
	begin, told := time.Now(), false
	look := func() (s State, err error) {
		if !told && time.Since(begin) > 5*time.Second {
			told = true
			c.say("還在啟動。按 Ctrl+C 可以先離開，server 會繼續跑。")
		}
		c.state, err = c.client.State()
		return c.state, err
	}
	p, failures, err := follow(look, p.ID, key, got.Started, func(p registry.ProjectState, path, state string) {
		name := p.ServerTitle(serverOf(p, path))
		if state == "running" {
			c.say("%s 好了  %s", name, c.state.address(p, key, serverOf(p, path)))
		} else {
			c.say("%s 停掉了", name)
		}
	})
	if err != nil {
		return err
	}
	if len(failures) > 0 {
		var why []string
		for _, f := range failures {
			why = append(why, c.explain(p, f))
		}
		return errors.New(strings.Join(why, "\n\n"))
	}
	return nil
}

// follow 等到這幾個 server 都有結果。打得開或停掉時呼叫 each，失敗的最後一起回傳。
func follow(look func() (State, error), id, key string, left []string, each func(p registry.ProjectState, path, state string)) (p registry.ProjectState, failures []registry.Failure, err error) {
	for ; ; time.Sleep(200 * time.Millisecond) {
		s, err := look()
		if err != nil {
			return p, nil, err
		}
		i := slices.IndexFunc(s.Projects, func(x registry.ProjectState) bool { return x.ID == id })
		if i < 0 {
			return p, nil, errors.New("專案從清單移除了")
		}
		p = s.Projects[i]
		left = slices.DeleteFunc(left, func(path string) bool {
			if i := slices.IndexFunc(p.Failures, func(f registry.Failure) bool { return f.Copy == key && f.Path == path }); i >= 0 {
				failures = append(failures, p.Failures[i])
				return true
			}
			state := stateOf(p, key, path)
			if state == "starting" || state == "stopping" {
				return false
			}
			each(p, path, state)
			return true
		})
		if len(left) == 0 {
			return p, failures, nil
		}
	}
}

func stateOf(p registry.ProjectState, key, path string) string {
	for _, x := range p.Copies {
		for _, s := range x.Servers {
			if x.Key == key && s.Path == path {
				return s.State
			}
		}
	}
	return ""
}

// address 是打開某個 server 的網址。目前使用的那一份用專案的網域。
func (s State) address(p registry.ProjectState, key string, server registry.Server) string {
	domain := p.Name + ".localhost"
	if key != p.Now {
		domain = p.Name + "-" + key + ".localhost"
	}
	if server.Label != "" {
		domain = server.Label + "." + domain
	}
	return s.url(domain)
}

func headlineOf(p registry.ProjectState, f registry.Failure) string {
	text := registry.Before(p.ServerTitle(serverOf(p, f.Path)))
	if f.Ran {
		text += "自己停掉了"
	} else {
		text += "沒有啟動成功"
	}
	if f.Code != 0 {
		text += fmt.Sprintf("（結束代碼 %d）", f.Code)
	}
	return text
}

func (c *command) explain(p registry.ProjectState, f registry.Failure) string {
	text := headlineOf(p, f) + "："
	for _, line := range f.Lines {
		text += "\n  " + line
	}
	if f.Log {
		text += "\n看全部的 log：" + logsCommand(p, f)
	}
	return text
}

func logsCommand(p registry.ProjectState, f registry.Failure) string {
	text := "devdomain server logs " + p.Name
	if f.Copy != "main" {
		text += " " + f.Copy
	}
	if len(p.Servers) > 1 {
		text += " --only " + p.ServerTitle(serverOf(p, f.Path))
	}
	return text
}

func (c *command) stop(p registry.ProjectState, args []string) error {
	o, err := parse(args, "--only", "--yes")
	if err != nil {
		return err
	}
	x, err := pick(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := only(p, o.only)
	if err != nil {
		return err
	}
	what := fmt.Sprintf("%s 的%s", p.Name, registry.After(x.Title))
	if len(servers) > 0 {
		if stateOf(p, x.Key, servers[0]) == "" {
			return fmt.Errorf("%s沒有在跑", registry.Before(p.ServerTitle(serverOf(p, servers[0]))))
		}
		what = fmt.Sprintf("%s 的%s", p.Name, registry.After(p.ServerTitle(serverOf(p, servers[0]))))
	}
	others := slices.ContainsFunc(x.Servers, func(s registry.CopyServer) bool {
		return !s.Ours && (len(servers) == 0 || slices.Contains(servers, s.Path))
	})
	if others && !o.yes {
		fmt.Fprintf(c.out, "要停掉 %s嗎？裡面有不是從 DevDomain 啟動的。從 Visual Studio 開的話，偵錯也會結束。 [y/N] ", registry.Before(what))
		line, _ := bufio.NewReader(c.in).ReadString('\n') // 沒有輸入就當成不要
		if answer := strings.ToLower(strings.TrimSpace(line)); answer != "y" && answer != "yes" {
			return errors.New("沒有停掉")
		}
	}
	if err := c.client.send("POST", "stop", map[string]any{"project": p.ID, "copy": x.Key, "servers": servers}, nil); err != nil {
		return err
	}
	c.say("已停掉 %s。", what)
	return nil
}

// tailer 接著讀一個 server 的 log。
type tailer struct {
	name, path string
	run        string
	next       int64
	rest       string // 還沒換行的最後一段
}

func (c *command) logs(p registry.ProjectState, args []string) error {
	o, err := parse(args, "--only", "-f", "-n")
	if err != nil {
		return err
	}
	at, err := folder(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := only(p, o.only)
	if err != nil {
		return err
	}
	var all []*tailer
	var elsewhere []string // 其他份有 log 的
	for _, s := range p.Servers {
		if len(servers) > 0 && !slices.Contains(servers, s.Path) {
			continue
		}
		t := &tailer{name: p.ServerTitle(s), path: s.Path}
		got, err := c.readLog(p.ID, at.Key, t)
		if err != nil {
			return err
		}
		if got.Run != "" {
			all = append(all, t)
			t.rest = lastLines(got.Text, o.lines)
		}
		for _, r := range got.Runs {
			if r.Copy != at.Key && !slices.Contains(elsewhere, r.Title) {
				elsewhere = append(elsewhere, r.Title)
			}
		}
	}
	if len(all) == 0 {
		text := fmt.Sprintf("%s 的%s還沒有 log。從 DevDomain 啟動的 server 才有，自己開的在它自己的視窗裡。", p.Name, registry.Before(registry.After(at.Title)))
		if len(elsewhere) > 0 {
			text += "\n有 log 的：" + strings.Join(elsewhere, "、")
		}
		c.say("%s", text)
		return nil
	}
	paint := term.Painter(c.out)
	show := func(t *tailer, end bool) {
		for {
			line, rest, whole := strings.Cut(t.rest, "\n")
			if !whole && (!end || line == "") {
				return
			}
			if len(all) > 1 {
				line = paint(term.Gray, t.name+" | ") + line
			}
			io.WriteString(c.out, line+"\n")
			if t.rest = rest; !whole {
				return
			}
		}
	}
	for _, t := range all {
		show(t, !o.follow)
	}
	for o.follow {
		time.Sleep(500 * time.Millisecond)
		for _, t := range all {
			before := t.run
			got, err := c.readLog(p.ID, at.Key, t)
			if err != nil {
				return err
			}
			if t.run != before { // 重新啟動過，舊的先印完
				show(t, true)
			}
			t.rest += got.Text
			show(t, false)
		}
	}
	return nil
}

// readLog 接著上次的位置讀。重新啟動過就換成新的那一次。
func (c *command) readLog(project, copy string, t *tailer) (logAnswer, error) {
	ask := func() (got logAnswer, err error) {
		q := url.Values{"project": {project}, "server": {t.path}, "copy": {copy}, "run": {t.run}, "after": {strconv.FormatInt(t.next, 10)}}
		err = c.client.send("GET", "log?"+q.Encode(), nil, &got)
		return got, err
	}
	got, err := ask()
	if err != nil {
		return got, err
	}
	if i := slices.IndexFunc(got.Runs, func(r logRun) bool { return r.Copy == copy }); t.run != "" && got.Text == "" && i >= 0 && got.Runs[i].ID != t.run {
		t.run, t.next = got.Runs[i].ID, 0
		if got, err = ask(); err != nil {
			return got, err
		}
	}
	t.run, t.next = got.Run, got.Next
	return got, nil
}

func lastLines(text string, count int) string {
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines[max(0, len(lines)-count):], "")
}
