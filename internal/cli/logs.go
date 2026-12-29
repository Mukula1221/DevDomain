package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"devdomain/internal/accesslog"
	"devdomain/internal/term"
	"devdomain/lang"
)

func (a *App) logs(ctx context.Context, args []string) error {
	l, caddyOnly := last{count: "50"}, false
	rest, err := flags(args, map[string]*string{"-n": &l.count}, map[string]*bool{"-f": &l.follow, "--caddy": &caddyOnly})
	if err != nil {
		return err
	}
	if caddyOnly && len(rest) > 0 {
		return term.Usage(lang.T("--caddy 不能跟網域一起用。"))
	}
	hosts, err := a.hosts(rest)
	if err != nil {
		return err
	}
	cursor := ""
	return l.print(ctx, a, lang.T("還沒有記錄。"), func() (lines []string, err error) {
		if caddyOnly {
			lines, cursor, err = a.messageLines(cursor)
		} else {
			lines, cursor, err = a.requestLines(cursor, hosts)
		}
		return lines, err
	})
}

func (a *App) requestLines(cursor string, hosts []string) ([]string, string, error) {
	entries, next, err := accesslog.Requests(a.Engine.AccessLog(), a.Engine.Here(), cursor, 0)
	paint := term.Painter(a.Out)
	var lines []string
	for _, r := range entries {
		if !accesslog.Among(hosts, r.Host) {
			continue
		}
		color := term.Green
		if r.Status >= 500 {
			color = term.Red
		} else if r.Status >= 400 {
			color = term.Yellow
		}
		took := fmt.Sprintf("%.0f ms", r.Millis)
		if r.Cut() { // 傳到一半斷線，不知道花了多久
			took = "-"
		}
		line := fmt.Sprintf("%s  %s  %-6s %s%s  %s", r.Time.Local().Format("15:04:05"), paint(color, strconv.Itoa(r.Status)), r.Method, r.Host, r.URI, took)
		if at := strings.TrimSpace(r.Target + " " + r.Branch); at != "" {
			line += "  " + paint(term.Gray, at)
		}
		lines = append(lines, line)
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
