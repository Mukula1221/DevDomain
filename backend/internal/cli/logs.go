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
	limit, _ := strconv.Atoi(l.count) // 寫錯的，print 會說
	return l.print(ctx, a, lang.T("尚無記錄。"), func() (lines []string, err error) {
		if caddyOnly {
			lines, cursor, err = a.messageLines(cursor, limit)
		} else {
			lines, cursor, err = a.requestLines(cursor, hosts, limit)
		}
		limit = 0 // 第一次才要限制，之後有多少印多少
		return lines, err
	})
}

func (a *App) requestLines(cursor string, hosts []string, limit int) ([]string, string, error) {
	page, err := accesslog.Requests(a.Engine.AccessLog(), a.Engine.Here(), cursor, accesslog.Filter{Hosts: hosts}, limit)
	paint := term.Painter(a.Out)
	var lines []string
	for _, r := range page.Entries {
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
	return lines, page.Next, err
}

func (a *App) messageLines(cursor string, limit int) ([]string, string, error) {
	page, err := accesslog.Messages(a.Engine.RuntimeLog(), cursor, accesslog.Filter{}, limit)
	paint := term.Painter(a.Out)
	colors := map[string]string{"ERROR": term.Red, "WARN": term.Yellow}
	var lines []string
	for _, m := range page.Entries {
		level := fmt.Sprintf("%-5s", m.Level)
		if c := colors[m.Level]; c != "" {
			level = paint(c, level)
		}
		lines = append(lines, fmt.Sprintf("%s  %s  %s", m.Time.Local().Format("15:04:05"), level, m.Text))
	}
	return lines, page.Next, err
}
