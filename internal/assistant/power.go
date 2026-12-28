package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/mcp"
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
		return "", fmt.Errorf("%s 暫停中。請使用者先到 DevDomain 的 %[1]s 按「恢復」", x.project.Name)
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
		return s.wait(ctx, c, x, already, waiting, "可以用了", nil)
	}
	var got view.StartAnswer
	refused := s.tell(ctx, http.MethodPost, "start", map[string]any{"project": x.project.ID, "copy": x.copy, "servers": x.servers, "by": c.Client}, &got)
	if refused == nil {
		var notes []string
		if len(got.Also) > 0 {
			notes = append(notes, "也一起啟動了："+strings.Join(got.Also, "、"))
		}
		for _, why := range got.Skipped {
			notes = append(notes, why.Message)
		}
		return s.wait(ctx, c, x, already, append(waiting, got.Started...), "可以用了", notes)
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
		notes = append(notes, refused.Error())
	}
	return s.wait(ctx, c, x, already, waiting, "可以用了", notes)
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
	c.Tell("正在停掉" + registry.After(x.titles(ours)))
	var got view.StartAnswer
	if err := s.tell(ctx, http.MethodPost, "restart", map[string]any{"project": x.project.ID, "copy": x.copy, "servers": ours, "by": c.Client}, &got); err != nil {
		return "", err
	}
	return s.wait(ctx, c, x, nil, got.Started, "重新啟動好了", nil)
}

var errLater = errors.New("還沒好")

// wait 等到 waiting 都有結果，再整理成給 AI 看的文字。running 是本來就在跑的。
func (s *assistant) wait(ctx context.Context, c mcp.Call, x spot, running, waiting []string, done string, notes []string) (string, error) {
	if len(waiting) == 0 {
		done = "本來就在跑"
	}
	var stopped, slow []string
	var failures []registry.Failure
	if len(waiting) > 0 {
		c.Tell("正在啟動" + registry.After(x.titles(waiting)))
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
			if state == "running" {
				running = append(running, path)
			} else {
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
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if len(running) > 0 {
		add("%s%s。", registry.Before(x.String()), done)
		out = append(out, x.addresses(running)...)
	}
	for _, f := range failures {
		add("%s：", view.Headline(x.project, f))
		for _, line := range masked(f.Lines) {
			add("  %s", line)
		}
		if f.Log {
			add("全部的 log 用 read_server_log 看。")
		}
	}
	if len(stopped) > 0 {
		add("%s在啟動途中被停掉了。", registry.Before(x.titles(stopped)))
	}
	if len(slow) > 0 {
		add("還在啟動：%s。再呼叫一次 start_server 會接著等，不會重開。", x.titles(slow))
	}
	text := strings.Join(append(out, notes...), "\n")
	if len(failures)+len(stopped) > 0 {
		return "", errors.New(text)
	}
	return text, nil
}

// addresses 是每個 server 的網址。給的是固定接到這一份的，使用者切換了也不會變。
func (x spot) addresses(paths []string) (out []string) {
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
				line := p.ServerTitle(server) + "：" + x.state.CopyURL(copy, server)
				if len(one.Ports) > 0 {
					line += "（也可以用 http://localhost:" + strconv.Itoa(one.Ports[0]) + "）"
				}
				out = append(out, line)
			}
			if p.Now == copy.Key {
				out = append(out, x.state.URL(p.Name+".localhost")+" 現在也接到這一份。")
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
	text := fmt.Sprintf("停掉了 %s：%s。", x, x.titles(ours))
	if len(others) > 0 {
		text += fmt.Sprintf("\n%s是在別的地方開的，還在跑。要停的話請使用者自己停。", registry.Before(x.titles(others)))
	}
	return text, nil
}

func (s *assistant) use(ctx context.Context, c mcp.Call) (string, error) {
	var t struct{ Project, Copy string }
	if err := decode(c.Args, &t); err != nil {
		return "", err
	}
	if t.Copy == "" {
		return "", errors.New("要寫 copy，例如 fix-cart。主資料夾寫 main")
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
	return fmt.Sprintf("%s 現在接到%s。使用者已經打開的頁面要重新整理。", x.state.URL(x.project.Name+".localhost"), registry.After(at.Title)), nil
}
