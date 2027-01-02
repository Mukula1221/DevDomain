package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/internal/term"
	"devdomain/lang"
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
				return o, term.Usage(nil)
			}
			o.copy = arg
			continue
		}
		if arg == "-y" {
			arg = "--yes"
		}
		if !slices.Contains(allowed, arg) {
			return o, term.Usage(lang.T("沒有「{arg}」這個選項。", arg))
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
				return o, term.Usage(lang.T("--only 後面必須是伺服器的名稱。"))
			}
			o.only = args[i]
		case "-n":
			if i++; i >= len(args) {
				return o, term.Usage(lang.T("-n 後面必須是行數。"))
			}
			if o.lines, err = strconv.Atoi(args[i]); err != nil || o.lines < 1 {
				return o, term.Usage(lang.T("-n 後面必須是行數。"))
			}
		}
	}
	return o, nil
}

func (c *command) start(p registry.ProjectState, args []string) error {
	o, err := parse(args, "--only", "--use")
	if err != nil {
		return err
	}
	at, err := view.Folder(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := view.Only(p, o.only)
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
	x, err := view.Running(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := view.Only(p, o.only)
	if err != nil {
		return err
	}
	return c.launch("restart", p, x.Key, x.Title, map[string]any{"project": p.ID, "copy": x.Key, "servers": servers})
}

// withFix 補上用指令要怎麼修。
func (c *command) withFix(err error) error {
	var e *reply.Error
	if errors.As(err, &e) {
		if fix := view.FixCommand(e, c.nameOf(e.Project)); fix != nil {
			return lang.T("{why}。{fix}", err, fix)
		}
	}
	return err
}

// launch 送出之後等到都打得開，或有人失敗。
func (c *command) launch(action string, p registry.ProjectState, key, title string, body map[string]any) error {
	var got view.StartAnswer
	if err := c.call("POST", action, body, &got); err != nil {
		return c.withFix(err)
	}
	c.state = got.State
	c.say("正在啟動{name}的{title}：{names}", p.Name, title, view.Join(got.Started, func(path string) *lang.Text { return p.ServerTitle(view.ServerOf(p, path)) }))
	if len(got.Also) > 0 {
		c.say("也一起啟動：{names}", lang.Join(got.Also))
	}
	for _, why := range got.Skipped {
		fmt.Fprintln(c.out, lang.Say(c.lang, c.withFix(&why)))
	}
	begin, told := time.Now(), false
	look := func() (s view.State, err error) {
		if !told && time.Since(begin) > 5*time.Second {
			told = true
			c.say("啟動中。可按 Ctrl+C 離開，伺服器會繼續執行。")
		}
		c.state, err = c.client.State(context.Background())
		return c.state, err
	}
	var stuck []string
	p, failures, err := view.Follow(look, p.ID, key, got.Started, func(p registry.ProjectState, path, state string) {
		name := p.ServerTitle(view.ServerOf(p, path))
		switch state {
		case "running":
			c.say("{name}已就緒：{address}", name, c.state.Address(p, key, view.ServerOf(p, path)))
		case view.Stuck:
			stuck = append(stuck, c.t("{name}尚未啟動，{names}啟動失敗", name, view.At(p, key, path).For))
		default:
			c.say("{name}已停止", name)
		}
	})
	if err != nil {
		return err
	}
	if len(failures)+len(stuck) > 0 {
		var why []string
		for _, f := range failures {
			why = append(why, c.explain(p, view.Headline(p, f), f))
		}
		why = append(why, stuck...)
		return errors.New(strings.Join(why, "\n\n"))
	}
	return nil
}

func (c *command) explain(p registry.ProjectState, headline *lang.Text, f registry.Failure) string {
	text := c.t("{what}：", headline)
	for _, line := range f.Lines {
		text += "\n  " + line
	}
	if f.Log {
		text += "\n" + c.t("檢視完整 log：{command}", view.LogsCommand(p, f))
	}
	return text
}

func (c *command) stop(p registry.ProjectState, args []string) error {
	o, err := parse(args, "--only", "--yes")
	if err != nil {
		return err
	}
	x, err := view.Running(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := view.Only(p, o.only)
	if err != nil {
		return err
	}
	what := lang.T("{name}的{title}", p.Name, x.Title)
	if len(servers) > 0 {
		if view.StateOf(p, x.Key, servers[0]) == "" {
			return lang.T("{server}未執行", p.ServerTitle(view.ServerOf(p, servers[0])))
		}
		what = lang.T("{name}的{server}", p.Name, p.ServerTitle(view.ServerOf(p, servers[0])))
	}
	others := slices.ContainsFunc(x.Servers, func(s registry.CopyServer) bool {
		return !s.Ours && (len(servers) == 0 || slices.Contains(servers, s.Path))
	})
	if others && !o.yes {
		if !term.Confirm(c.in, c.out, lang.T("要停止{what}嗎？包含非 DevDomain 啟動的伺服器。由 Visual Studio 啟動時，偵錯也會結束。", what).In(c.lang)) {
			return lang.T("未停止")
		}
	}
	if err := c.call("POST", "stop", map[string]any{"project": p.ID, "copy": x.Key, "servers": servers}, nil); err != nil {
		return err
	}
	c.say("已停止{what}。", what)
	return nil
}

// stopAll 停掉每個專案從 DevDomain 啟動的。別的地方開的不會動到。
func (c *command) stopAll() error {
	s, err := c.client.State(context.Background())
	if err != nil {
		return err
	}
	if s.Ours() == 0 {
		c.say("沒有由 DevDomain 啟動的伺服器。")
		return nil
	}
	if err := c.call("POST", "stop", map[string]bool{"all": true}, nil); err != nil {
		return err
	}
	c.say("已停止{n}個伺服器。", s.Ours())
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
	at, err := view.Folder(p, o.copy)
	if err != nil {
		return err
	}
	servers, err := view.Only(p, o.only)
	if err != nil {
		return err
	}
	var all []*tailer
	var elsewhere []string // 其他份有 log 的
	for _, s := range p.Servers {
		if len(servers) > 0 && !slices.Contains(servers, s.Path) {
			continue
		}
		t := &tailer{name: p.ServerTitle(s).In(c.lang), path: s.Path}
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
		c.say("{name}的{title}尚無 log。僅包含由 DevDomain 啟動的伺服器。", p.Name, at.Title)
		if len(elsewhere) > 0 {
			c.say("有 log 的：{names}", lang.Join(elsewhere))
		}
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
func (c *command) readLog(project, copy string, t *tailer) (control.Log, error) {
	ask := func() (got control.Log, err error) {
		q := url.Values{"project": {project}, "server": {t.path}, "copy": {copy}, "run": {t.run}, "after": {strconv.FormatInt(t.next, 10)}}
		err = c.call("GET", "log?"+q.Encode(), nil, &got)
		return got, err
	}
	got, err := ask()
	if err != nil {
		return got, err
	}
	if i := slices.IndexFunc(got.Runs, func(r control.LogRun) bool { return r.Copy == copy }); t.run != "" && got.Text == "" && i >= 0 && got.Runs[i].ID != t.run {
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
