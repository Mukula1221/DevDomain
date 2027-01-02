package assistant

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"devdomain/internal/accesslog"
	"devdomain/internal/filter"
	"devdomain/internal/mask"
	"devdomain/internal/mcp"
	"devdomain/lang"
)

// searchFor 是最多找多久。記下的很多時，全部找一遍會讓 AI 工具等太久。
const searchFor = 5 * time.Second

// captures 看「記錄完整內容」記下的。要不要記由使用者決定，這裡只能看，不能打開。
func (s *assistant) captures(ctx context.Context, c mcp.Call) (string, error) {
	var t struct {
		Folder, Project, Copy, Domain, Search, ID string
		ErrorsOnly                                bool `json:"errors_only"`
		Lines                                     int
	}
	err := decode(c.Args, &t)
	if err == nil {
		t.Lines, err = howMany(t.Lines, 30)
	}
	if err != nil {
		return "", err
	}
	if t.ID != "" {
		return s.capture(t.ID)
	}
	hosts, err := s.hosts(ctx, t.Domain, target{Folder: t.Folder, Project: t.Project, Copy: t.Copy})
	if err != nil {
		return "", err
	}
	var out []string
	began, none, early := time.Now(), true, time.Time{}
	for x := range s.filter.Newest() {
		if none = false; len(out) == t.Lines {
			break
		}
		if time.Since(began) > searchFor {
			early = x.Started
			break
		}
		running := x.Status == 0 && x.Ended.IsZero()
		if !accesslog.Among(hosts, x.Host) || (t.ErrorsOnly && (running || !x.Failed())) {
			continue
		}
		uri := mask.TextIn(s.lang, x.URI) // 先遮再找，不然可以用 search 試出密碼
		if !strings.Contains(strings.ToLower(uri), strings.ToLower(t.Search)) {
			continue
		}
		out = append(out, fmt.Sprintf("%s  %3d  %s  %s%s  %.0f ms  %s  %s  id=%s%s", x.Started.Local().Format("01/02 15:04:05"), x.Status, x.Method, x.Host, uri, x.Millis, cmp.Or(x.Type, "-"), bytesText(x.Size), x.UUID[:min(8, len(x.UUID))], s.marks(x)))
	}
	switch {
	case none && len(s.engine.Watching()) == 0:
		return "", lang.T("目前沒有記錄。請使用者開啟 DevDomain，在專案或網域的「連線」按「記錄完整內容」，再操作一次")
	case none:
		return "", lang.T("還沒有記下任何請求。打開之後的請求才有")
	case len(out) == 0 && !early.IsZero():
		return "", lang.T("{time}之後的都不符合。更早的太多，沒有找完", early.Local().Format("01/02 15:04"))
	case len(out) == 0:
		return "", lang.T("沒有符合的。打開之後的請求才有")
	}
	slices.Reverse(out) // 最新的在最後，跟 read_requests 一樣
	return s.lastPart(strings.Join(out, "\n"), s.engine.MCPMaxText), nil
}

// marks 是看結果時要先知道的：重送的，或不是伺服器回答的。
func (s *assistant) marks(x filter.Summary) string {
	if x.Replay {
		return "  " + s.t("（重送的）") + s.by(x.By)
	}
	return s.by(x.By)
}

func bytesText(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1e6:
		return fmt.Sprintf("%.1f KB", float64(n)/1e3)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

// capture 是其中一筆的完整內容。id 寫前面幾個字就好。
func (s *assistant) capture(id string) (string, error) {
	whole, ok := "", false
	if len(id) >= 6 {
		whole, ok = s.filter.Starting(strings.ToLower(id))
	}
	if !ok {
		return "", lang.T("沒有這一筆，可能已經清掉了。不寫 id 會列出現在有的")
	}
	d, ok := s.filter.Detail(whole)
	if !ok {
		return "", filter.ErrNoRecord
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", d.Method, d.URL())
	who := where(d.Summary.Request)
	switch {
	case who != "":
	case d.Status == 0: // 還沒有回應
		who = "-"
	default:
		who = "DevDomain"
	}
	fmt.Fprintln(&b, s.t("狀態碼{status}，花{time}，{who}回答{note}", d.Status, fmt.Sprintf("%.0f ms", d.Millis), who, lang.Raw(s.marks(d.Summary))))
	headers := func(title *lang.Text, lines []filter.HeaderLine) {
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n== %s ==\n", title.In(s.lang))
		for _, h := range lines {
			if h.Secret {
				h.Value = mask.Secret
			}
			fmt.Fprintf(&b, "%s: %s\n", h.Name, h.Value)
		}
	}
	room := s.engine.MCPMaxText / 2
	body := func(title *lang.Text, which filter.Side) {
		c, ok := s.filter.Content(d.UUID, which)
		if !ok || len(c.Data) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n== %s ==\n", title.In(s.lang))
		if c.Raw || !utf8.Valid(c.Data) && !c.Cut {
			b.WriteString(s.t("（不是文字，{size}）", bytesText(int64(len(c.Data)))) + "\n")
			return
		}
		text := []rune(strings.ToValidUTF8(string(c.Data), ""))
		if len(text) > room {
			b.WriteString(string(text[:room]))
			c.Cut = true
		} else {
			b.WriteString(string(text))
		}
		b.WriteString("\n")
		if c.Cut {
			b.WriteString(s.t("（後面太長，沒有列出來）") + "\n")
		}
	}
	headers(lang.T("請求的標頭"), d.RequestHeaders)
	body(lang.T("請求的內容"), filter.Ask)
	headers(lang.T("回應的標頭"), d.ResponseHeaders)
	body(lang.T("回應的內容"), filter.Reply)
	if d.Messages > 0 {
		said, _ := s.filter.Messages(d.UUID, 0)
		fmt.Fprintf(&b, "\n== %s ==\n", s.t("WebSocket 的訊息，→ 是瀏覽器送出的"))
		left := room
		start := len(said)
		for start > 0 && left > 0 { // 最新的最有用
			start--
			left -= min(len(said[start].Data), 500) + 20
		}
		for _, m := range said[start:] {
			way := "←"
			if m.Sent {
				way = "→"
			}
			text := s.t("（不是文字，{size}）", bytesText(m.Size))
			if m.Kind == "text" {
				text = strings.ToValidUTF8(string(m.Data[:min(len(m.Data), 500)]), "")
			}
			fmt.Fprintf(&b, "%s %s %s\n", m.At.Local().Format("15:04:05"), way, text)
		}
	}
	return mask.TextIn(s.lang, strings.TrimSpace(b.String())), nil
}
