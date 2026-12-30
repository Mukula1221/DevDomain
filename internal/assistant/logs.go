package assistant

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/view"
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
		SlowerThan                            int  `json:"slower_than"`
		Lines                                 int
	}
	err := decode(c.Args, &t)
	if err == nil {
		t.Lines, err = howMany(t.Lines, 50)
	}
	if err == nil && t.SlowerThan < 0 {
		err = lang.T("slower_than 要是 0 以上的數字")
	}
	if err != nil {
		return "", err
	}
	hosts, err := s.hosts(ctx, t.Domain, target{Folder: t.Folder, Project: t.Project, Copy: t.Copy})
	if err != nil {
		return "", err
	}
	filter := accesslog.Filter{Hosts: hosts}
	if t.ErrorsOnly {
		filter.Status = accesslog.Problems
	}
	var out accesslog.Page[accesslog.Request]
	if err := accesslog.Each(s.engine.AccessLog(), s.engine.Here(), time.Time{}, func(e accesslog.Request) error {
		if !filter.Match(e) || e.Millis < float64(t.SlowerThan) {
			return nil
		}
		if t.Search != "" {
			e.URI = mask.TextIn(s.lang, e.URI) // 先遮再找，不然可以用 search 試出密碼
		}
		if strings.Contains(strings.ToLower(e.URI), strings.ToLower(t.Search)) {
			out.Keep(e, t.Lines)
		}
		return nil
	}); err != nil {
		return "", err
	}
	if out.Matched == 0 {
		return s.t("沒有符合的連線記錄。從 https 網域打開的才有記錄。"), nil
	}
	out.Last(t.Lines)
	said := make([]string, len(out.Entries))
	for i, e := range out.Entries {
		said[i] = s.line(e)
	}
	return s.lastPart(mask.TextIn(s.lang, strings.Join(said, "\n")), s.engine.MCPMaxText), nil
}

// hosts 是要看哪些網域的。都沒有寫是 nil，代表全部。
func (s *assistant) hosts(ctx context.Context, domain string, t target) ([]string, error) {
	if domain != "" {
		return []string{hostname(domain)}, nil
	}
	if t.Folder == "" && t.Project == "" && t.Copy == "" {
		return nil, nil
	}
	x, err := s.find(ctx, t)
	if err == nil && x.copy != "" {
		err = x.inFolder()
	}
	if err != nil {
		return nil, err
	}
	out := view.Hosts(x.project, x.copy)
	if x.copy == "" || x.copy == x.project.Now { // 使用者自己取的網域，跟著目前使用的那一份
		sites, err := s.sitesOf(x.project.ID)
		if err != nil {
			return nil, err
		}
		for _, site := range sites {
			out = append(out, site.Domains...)
		}
	}
	return out, nil
}

// line 是一筆連線：什麼時候、結果、花多久、接到哪裡，出錯的再加上原因。
func (s *assistant) line(e accesslog.Request) string {
	took := fmt.Sprintf("%.0f ms", e.Millis)
	if e.Cut() {
		took = s.t("傳到一半斷線")
	}
	out := fmt.Sprintf("%s  %3d  %s  %s%s  %s", e.Time.Local().Format("01/02 15:04:05"), e.Status, e.Method, e.Host, e.URI, took)
	if e.Target != "" {
		out += "  → " + where(e)
	}
	out += s.by(e.By)
	if why := e.Why(); why != nil {
		out = s.t("{what}（{why}）", out+"  ", why)
	}
	return out
}

// where 是接到哪裡和哪個分支。DevDomain 自己回答的是空白。
func where(e accesslog.Request) string { return strings.TrimRight(e.Target+" "+e.Branch, " ") }

// by 是照網域的設定回答的，看結果時要知道伺服器沒有收到。
func (s *assistant) by(kind string) string {
	switch kind {
	case control.ByMock:
		return "  " + s.t("（假回應，沒有問伺服器）")
	case control.ByCache:
		return "  " + s.t("（從快取來，沒有問伺服器）")
	case control.ByLimit:
		return "  " + s.t("（超過限制的次數，沒有問伺服器）")
	case control.ByNetwork:
		return "  " + s.t("（模擬網路失敗，沒有問伺服器）")
	}
	return ""
}

// sitesOf 是使用者自己新增、接到這個專案的網域。
func (s *assistant) sitesOf(project string) ([]config.Site, error) {
	c, err := s.engine.Store.Load()
	return slices.DeleteFunc(c.Sites, func(x config.Site) bool { return x.Type != config.TypeProject || x.Project != project }), err
}

func (s *assistant) events(ctx context.Context, c mcp.Call) (string, error) {
	var t struct {
		Folder, Project, Search string
		ErrorsOnly              bool `json:"errors_only"`
		Lines                   int
	}
	err := decode(c.Args, &t)
	if err == nil {
		t.Lines, err = howMany(t.Lines, 50)
	}
	if err != nil {
		return "", err
	}
	wanted := func(events.Entry) bool { return true }
	if t.Folder != "" || t.Project != "" {
		x, err := s.find(ctx, target{Folder: t.Folder, Project: t.Project})
		if err != nil {
			return "", err
		}
		sites, err := s.sitesOf(x.project.ID)
		if err != nil {
			return "", err
		}
		wanted = func(e events.Entry) bool {
			return e.Project == x.project.ID || slices.ContainsFunc(sites, func(s config.Site) bool { return s.ID == e.Site })
		}
	}
	list, _, err := s.engine.EventsAfter(ctx, engine.EventCursor{}, 2000, s.lang)
	if err != nil {
		return "", err
	}
	var out []string
	for _, e := range list {
		if !wanted(e) || (t.ErrorsOnly && !e.Bad) {
			continue
		}
		line := e.At.Local().Format("01/02 15:04:05") + "  " + mask.TextIn(s.lang, e.Text) // 先遮再找，不然可以用 search 試出密碼
		if by := events.Who(e.By); e.By != events.Self {
			line = s.t("{what}（{why}）", line, by)
		}
		if strings.Contains(strings.ToLower(line), strings.ToLower(t.Search)) {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return s.t("沒有符合的事件。"), nil
	}
	return s.lastPart(strings.Join(out[max(0, len(out)-t.Lines):], "\n"), s.engine.MCPMaxText), nil
}

func hostname(address string) string {
	if _, rest, ok := strings.Cut(address, "://"); ok {
		address = rest
	}
	address, _, _ = strings.Cut(address, "/")
	address, _, _ = strings.Cut(address, ":")
	return strings.ToLower(address)
}
