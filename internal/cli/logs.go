package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/term"
	"devdomain/lang"
)

func (a *App) logs(ctx context.Context, args []string) error {
	domain, limit, follow, caddyOnly := "", 50, false, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-f":
			follow = true
		case args[i] == "--caddy":
			caddyOnly = true
		case args[i] == "-n" && i+1 < len(args):
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return term.Usage(lang.T("-n 後面要寫筆數。"))
			}
			limit = n
		case domain == "" && !strings.HasPrefix(args[i], "-"):
			s, err := a.find(args[i])
			if err != nil {
				return err
			}
			domain = strings.Join(s.Domains, ",")
		default:
			return term.Usage(nil)
		}
	}
	if domain != "" && caddyOnly {
		return term.Usage(lang.T("--caddy 不能跟網域一起用。"))
	}
	read := func(cursor string) ([]string, string, error) { return a.requestLines(cursor, domain) }
	if caddyOnly {
		read = a.messageLines
	}
	cursor, first := "", true
	for {
		lines, next, err := read(cursor)
		if err != nil {
			return err
		}
		if first && len(lines) > limit {
			lines = lines[len(lines)-limit:]
		}
		for _, l := range lines {
			fmt.Fprintln(a.Out, l)
		}
		if first && len(lines) == 0 && !follow {
			a.say("還沒有記錄。")
		}
		if !follow {
			return nil
		}
		first, cursor = false, next
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (a *App) requestLines(cursor, domain string) ([]string, string, error) {
	entries, next, err := accesslog.Requests(a.Engine.AccessLog(), cursor, 0)
	paint := term.Painter(a.Out)
	var lines []string
	for _, r := range entries {
		if domain != "" && !matches(domain, r.Host) {
			continue
		}
		color := term.Green
		if r.Status >= 500 {
			color = term.Red
		} else if r.Status >= 400 {
			color = term.Yellow
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %-6s %s%s  %.0f ms", r.Time.Local().Format("15:04:05"), paint(color, strconv.Itoa(r.Status)), r.Method, r.Host, r.URI, r.Millis))
	}
	return lines, next, err
}

func (a *App) messageLines(cursor string) ([]string, string, error) {
	entries, next, err := accesslog.Messages(a.Engine.RuntimeLog(), cursor, 0)
	paint := term.Painter(a.Out)
	colors := map[string]string{"ERROR": term.Red, "WARN": term.Yellow}
	var lines []string
	for _, m := range entries {
		level := fmt.Sprintf("%-5s", m.Level)
		if c := colors[m.Level]; c != "" {
			level = paint(c, level)
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %s", m.Time.Local().Format("15:04:05"), level, m.Text))
	}
	return lines, next, err
}

// matches 看 host 是不是這筆網域的，*.shop.localhost 會對到所有子網域。
func matches(domains, host string) bool {
	for d := range strings.SplitSeq(domains, ",") {
		if d == host {
			return true
		}
		if suffix, ok := strings.CutPrefix(d, "*"); ok && strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
