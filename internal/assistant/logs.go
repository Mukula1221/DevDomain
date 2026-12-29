package assistant

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/mask"
	"devdomain/internal/mcp"
	"devdomain/lang"
)

func (s *assistant) masked(lines []string) []string {
	if len(lines) == 0 {
		return lines
	}
	return strings.Split(mask.TextIn(s.lang, strings.Join(lines, "\n")), "\n")
}

// howMany 檢查要看幾行。沒寫就用預設的。
func howMany(lines, usual int) (int, error) {
	if lines < 0 {
		return 0, lang.T("lines 要是 1 以上的數字")
	}
	return cmp.Or(lines, usual), nil
}

func (s *assistant) log(ctx context.Context, c mcp.Call) (string, error) {
	var t struct {
		target
		Lines  int
		Search string
	}
	err := decode(c.Args, &t)
	if err == nil {
		t.Lines, err = howMany(t.Lines, 100)
	}
	if err != nil {
		return "", err
	}
	x, err := s.find(ctx, t.target)
	if err == nil {
		err = x.inFolder()
	}
	if err != nil {
		return "", err
	}
	paths := x.servers
	if len(paths) == 0 {
		for _, one := range x.project.Servers {
			paths = append(paths, one.Path)
		}
	}
	var out []string
	for _, path := range paths {
		var got control.Log
		q := url.Values{"project": {x.project.ID}, "server": {path}, "copy": {x.copy}}
		if err := s.tell(ctx, http.MethodGet, "log?"+q.Encode(), nil, &got); err != nil {
			return "", err
		}
		i := slices.IndexFunc(got.Runs, func(r control.LogRun) bool { return r.ID == got.Run })
		if i < 0 {
			continue
		}
		now := lang.T("已經結束")
		if got.Runs[i].Active {
			now = lang.T("還在跑")
		}
		// 先遮再找，不然可以用 search 試出密碼
		text := pickLines(mask.TextIn(s.lang, got.Text), t.Search, t.Lines)
		if text == "" {
			text = s.t("沒有符合的內容。")
		}
		head := s.t("== {servers}，{when}啟動，{now} ==", x.titles([]string{path}), got.Runs[i].Started.Local().Format("01/02 15:04"), now)
		out = append(out, head+"\n"+s.lastPart(text, s.engine.MCPMaxText/len(paths)))
	}
	if len(out) == 0 {
		return lang.T("{what}還沒有 log。從 DevDomain 啟動的伺服器才有，別的地方開的在原本開伺服器的視窗裡。", x.name()).In(s.lang), nil
	}
	return strings.Join(out, "\n"), nil
}

// pickLines 留下有 search 的最後幾行。
func pickLines(text, search string, count int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if search != "" {
		lines = slices.DeleteFunc(lines, func(l string) bool { return !strings.Contains(strings.ToLower(l), strings.ToLower(search)) })
	}
	return strings.Join(lines[max(0, len(lines)-count):], "\n")
}

// lastPart 留下最後 most 個字，從完整的一行開始。只有一行又太長時，只好切開。
func (s *assistant) lastPart(text string, most int) string {
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	letters := []rune(text)
	text = string(letters[len(letters)-most:])
	if _, rest, more := strings.Cut(text, "\n"); more {
		text = rest
	}
	return s.t("（前面太長，沒有列出來）") + "\n" + text
}

func (s *assistant) requests(ctx context.Context, c mcp.Call) (string, error) {
	var t struct {
		Folder, Project, Copy, Domain, Search string
		ErrorsOnly                            bool `json:"errors_only"`
		Lines                                 int
	}
	err := decode(c.Args, &t)
	if err == nil {
		t.Lines, err = howMany(t.Lines, 50)
	}
	if err != nil {
		return "", err
	}
	var hosts []string // 空的代表全部
	switch {
	case t.Domain != "":
		hosts = []string{hostname(t.Domain)}
	case t.Folder != "" || t.Project != "" || t.Copy != "":
		x, err := s.find(ctx, target{Folder: t.Folder, Project: t.Project, Copy: t.Copy})
		if err == nil && x.copy != "" {
			err = x.inFolder()
		}
		if err != nil {
			return "", err
		}
		hosts = x.hosts()
		if x.copy == "" || x.copy == x.project.Now { // 使用者自己取的網域，跟著目前使用的那一份
			c, err := s.engine.Store.Load()
			if err != nil {
				return "", err
			}
			for _, site := range c.Sites {
				if site.Type == config.TypeProject && site.Project == x.project.ID {
					hosts = append(hosts, site.Domains...)
				}
			}
		}
	}
	entries, _, err := accesslog.Requests(s.engine.AccessLog(), "", 0)
	if err != nil {
		return "", err
	}
	var out []string
	for _, e := range entries {
		// 狀態碼 0 是瀏覽器中途斷線
		if (hosts != nil && !slices.Contains(hosts, e.Host)) || (t.ErrorsOnly && e.Status < 400 && e.Status != 0) {
			continue
		}
		if t.Search != "" {
			e.URI = mask.TextIn(s.lang, e.URI) // 先遮再找，不然可以用 search 試出密碼
		}
		if !strings.Contains(strings.ToLower(e.URI), strings.ToLower(t.Search)) {
			continue
		}
		out = append(out, fmt.Sprintf("%s  %3d  %s  %s%s  %.0f ms", e.Time.Local().Format("01/02 15:04:05"), e.Status, e.Method, e.Host, e.URI, e.Millis))
	}
	if len(out) == 0 {
		return s.t("沒有符合的連線記錄。從 https 網域打開的才有記錄。"), nil
	}
	return s.lastPart(mask.TextIn(s.lang, strings.Join(out[max(0, len(out)-t.Lines):], "\n")), s.engine.MCPMaxText), nil
}

func hostname(address string) string {
	if _, rest, ok := strings.Cut(address, "://"); ok {
		address = rest
	}
	address, _, _ = strings.Cut(address, "/")
	address, _, _ = strings.Cut(address, ":")
	return strings.ToLower(address)
}

// hosts 是專案用到的網域。指定了哪一份，就只列現在會接到那一份的。
func (x spot) hosts() (out []string) {
	add := func(name string) {
		out = append(out, name+".localhost")
		for _, one := range x.project.Servers {
			if one.Label != "" {
				out = append(out, one.Label+"."+name+".localhost")
			}
		}
	}
	if x.copy == "" || x.copy == x.project.Now {
		add(x.project.Name)
	}
	if x.copy != "" {
		add(x.project.Name + "-" + x.copy)
		return out
	}
	for _, f := range x.project.Folders {
		add(x.project.Name + "-" + f.Key)
	}
	return out
}
