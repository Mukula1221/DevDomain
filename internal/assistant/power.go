package assistant

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/mcp"
	"devdomain/lang"
)

func (s *assistant) start(ctx context.Context, c mcp.Call) (string, error) {
	var t target
	if err := decode(c.Args, &t); err != nil {
		return "", err
	}
	x, err := s.find(ctx, t)
	if err == nil {
		err = x.inFolder()
	}
	if err != nil {
		return "", err
	}
	if x.project.Off { // 就算 server 開著，網址也打不開
		return "", lang.T("{name}暫停中。請使用者先到 DevDomain 的{name}按「恢復」", x.project.Name)
	}
	wanted := x.servers
	if len(wanted) == 0 {
		for _, one := range x.project.Servers {
			if !one.Skip && !one.Away {
				wanted = append(wanted, one.Path)
			}
		}
	}
	already, waiting, missing := split(x.project, x.copy, wanted)
	if len(missing) == 0 && len(wanted) > 0 {
		return s.wait(ctx, c, x, already, waiting, lang.T("{what}可以用了。", x.name()), nil)
	}
	var got view.StartAnswer
	refused := s.tell(ctx, http.MethodPost, "start", map[string]any{"project": x.project.ID, "copy": x.copy, "servers": x.servers, "by": c.Client}, &got)
	if refused == nil {
		var notes []string
		if len(got.Also) > 0 {
			notes = append(notes, s.t("也一起啟動了：{names}", lang.Join(got.Also)))
		}
		for _, why := range got.Skipped {
			notes = append(notes, why.Message)
		}
		return s.wait(ctx, c, x, already, append(waiting, got.Started...), lang.T("{what}可以用了。", x.name()), notes)
	}
	// 別的對話可能剛好也在啟動同一份，或是有些本來就在跑。看最新的狀態，有得用就用
	if x.state, err = s.look(ctx); err != nil {
		return "", err
	}
	if x.project, err = x.state.Find(x.project.Name); err != nil {
		return "", err
	}
	already, waiting, missing = split(x.project, x.copy, wanted)
	if len(already)+len(waiting) == 0 {
		return "", refused
	}
	var notes []string
	if len(missing) > 0 {
		notes = append(notes, lang.Say(s.lang, refused))
	}
	return s.wait(ctx, c, x, already, waiting, lang.T("{what}可以用了。", x.name()), notes)
}

// split 分出已經在跑的、正在啟動的、還沒開的。
func split(p registry.ProjectState, copy string, servers []string) (running, starting, missing []string) {
	for _, path := range servers {
		switch view.StateOf(p, copy, path) {
		case "running":
			running = append(running, path)
		case "":
			missing = append(missing, path)
		default:
			starting = append(starting, path)
		}
	}
	return running, starting, missing
}

func (s *assistant) restart(ctx context.Context, c mcp.Call) (string, error) {
	var t target
	if err := decode(c.Args, &t); err != nil {
		return "", err
	}
	x, err := s.find(ctx, t)
	if err != nil {
		return "", err
	}
	ours, _, err := x.ours()
	if err != nil {
		return "", err
	}
	c.Tell(s.t("正在停掉{servers}", x.titles(ours)))
	var got view.StartAnswer
	if err := s.tell(ctx, http.MethodPost, "restart", map[string]any{"project": x.project.ID, "copy": x.copy, "servers": ours, "by": c.Client}, &got); err != nil {
		return "", err
	}
	return s.wait(ctx, c, x, nil, got.Started, lang.T("{what}重新啟動好了。", x.name()), nil)
}

var errLater = lang.T("尚未完成")

// wait 等到 waiting 都有結果，再整理成給 AI 看的文字。running 是本來就在跑的。
func (s *assistant) wait(ctx context.Context, c mcp.Call, x spot, running, waiting []string, done *lang.Text, notes []string) (string, error) {
	if len(waiting) == 0 {
		done = lang.T("{what}本來就在跑。", x.name())
	}
	var stopped, slow, stuck []string
	var failures []registry.Failure
	if len(waiting) > 0 {
		c.Tell(s.t("正在啟動{servers}", x.titles(waiting)))
		end := time.Now().Add(s.engine.MCPWait)
		latest := func() (view.State, error) {
			if time.Now().After(end) {
				return x.state, errLater
			}
			next, err := s.look(ctx)
			if err == nil {
				x.state = next
			}
			return next, err
		}
		last, failed, err := view.Follow(latest, x.project.ID, x.copy, slices.Clone(waiting), func(_ registry.ProjectState, path, state string) {
			switch state {
			case "running":
				running = append(running, path)
			case view.Stuck:
				stuck = append(stuck, path)
			default:
				stopped = append(stopped, path)
			}
		})
		if errors.Is(err, errLater) {
			_, slow, _ = split(last, x.copy, waiting)
		} else if err != nil {
			return "", err
		}
		failures = failed
	}

	var out []string
	add := func(text *lang.Text) { out = append(out, text.In(s.lang)) }
	if len(running) > 0 {
		add(done)
		for _, line := range x.addresses(running) {
			add(line)
		}
	}
	for _, f := range failures {
		add(lang.T("{what}：", view.Headline(x.project, f)))
		for _, line := range s.masked(f.Lines) {
			out = append(out, "  "+line)
		}
		if f.Log {
			add(lang.T("全部的 log 用 read_server_log 看。"))
		}
	}
	for _, path := range stuck {
		add(lang.T("{name}尚未啟動，{names}啟動失敗。用 read_server_log 看{names}的 log，修好之後用 start_server 啟動{names}，{name}會自動接著啟動。", x.titles([]string{path}), view.At(latestOf(x), x.copy, path).For))
	}
	if len(stopped) > 0 {
		add(lang.T("{servers}在啟動途中被停掉了。", x.titles(stopped)))
	}
	if len(slow) > 0 {
		add(lang.T("還在啟動：{servers}。再呼叫一次 start_server 會接著等，不會重開。", x.titles(slow)))
	}
	text := strings.Join(append(out, notes...), "\n")
	if len(failures)+len(stopped)+len(stuck) > 0 {
		return "", errors.New(text)
	}
	return text, nil
}

// latestOf 是專案最新的狀態。
func latestOf(x spot) registry.ProjectState {
	if i := slices.IndexFunc(x.state.Projects, func(p registry.ProjectState) bool { return p.ID == x.project.ID }); i >= 0 {
		return x.state.Projects[i]
	}
	return x.project
}

// addresses 是每個 server 的網址。給的是固定接到這一份的，使用者切換了也不會變。
func (x spot) addresses(paths []string) (out []*lang.Text) {
	for _, p := range x.state.Projects {
		for _, copy := range p.Copies {
			if p.ID != x.project.ID || copy.Key != x.copy {
				continue
			}
			for _, one := range copy.Servers {
				if !slices.Contains(paths, one.Path) {
					continue
				}
				server := view.ServerOf(p, one.Path)
				line := lang.T("{server}：{url}", p.ServerTitle(server), x.state.CopyURL(copy, server))
				if len(one.Ports) > 0 {
					line = lang.T("{server}：{url}（也可以用{local}）", p.ServerTitle(server), x.state.CopyURL(copy, server), "http://localhost:"+strconv.Itoa(one.Ports[0]))
				}
				out = append(out, line)
			}
			if p.Now == copy.Key {
				out = append(out, lang.T("{url}現在也接到這一份。", x.state.ProjectURL(p)))
			}
		}
	}
	return out
}

func (s *assistant) stop(ctx context.Context, c mcp.Call) (string, error) {
	var t target
	if err := decode(c.Args, &t); err != nil {
		return "", err
	}
	x, err := s.find(ctx, t)
	if err != nil {
		return "", err
	}
	ours, others, err := x.ours()
	if err != nil {
		return "", err
	}
	if err := s.tell(ctx, http.MethodPost, "stop", map[string]any{"project": x.project.ID, "copy": x.copy, "servers": ours, "ours": true, "by": c.Client}, nil); err != nil {
		return "", err
	}
	text := s.t("停掉了{what}：{servers}。", x.name(), x.titles(ours))
	if len(others) > 0 {
		text += "\n" + s.t("{servers}是在別的地方開的，還在跑。要停的話請使用者自己停。", x.titles(others))
	}
	return text, nil
}

func (s *assistant) use(ctx context.Context, c mcp.Call) (string, error) {
	var t struct{ Project, Copy string }
	if err := decode(c.Args, &t); err != nil {
		return "", err
	}
	if t.Copy == "" {
		return "", lang.T("要寫 copy，例如 fix-cart。主資料夾寫 main")
	}
	x, err := s.find(ctx, target{Project: t.Project, Copy: t.Copy})
	if err != nil {
		return "", err
	}
	at, err := view.Running(x.project, x.copy)
	if err != nil {
		return "", err
	}
	if err := s.tell(ctx, http.MethodPost, "use", map[string]string{"project": x.project.ID, "copy": at.Key}, nil); err != nil {
		return "", err
	}
	return lang.T("{url}現在接到{title}。使用者已經打開的頁面要重新整理。", x.state.ProjectURL(x.project), at.Title).In(s.lang), nil
}
