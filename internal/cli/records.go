package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/export"
	"devdomain/internal/stats"
	"devdomain/internal/term"
	"devdomain/lang"
)

// flags 取出 --format csv 和 --raw 這種參數，回傳剩下的。values 後面要有值，switches 沒有。
func flags(args []string, values map[string]*string, switches map[string]*bool) (rest []string, err error) {
	for i := 0; i < len(args); i++ {
		value, takes := values[args[i]]
		on, known := switches[args[i]]
		switch {
		case takes && i+1 < len(args):
			i++
			*value = args[i]
		case known:
			*on = true
		case args[i] == "-o": // 腳本處理的，走到這裡代表是直接在 container 裡執行
			return nil, term.Usage(lang.T("-o 僅能在電腦上執行 devdomain 時使用，無法從 container 內儲存到電腦。"))
		case strings.HasPrefix(args[i], "-"):
			return nil, term.Usage(nil)
		default:
			rest = append(rest, args[i])
		}
	}
	return rest, nil
}

// hosts 是使用者指定的網域。自動偵測的專案沒有存過，記錄裡看過也可以。沒有指定是空的。
func (a *App) hosts(args []string) ([]string, error) {
	switch len(args) {
	case 0:
		return nil, nil
	case 1:
	default:
		return nil, term.Usage(nil)
	}
	site, err := a.find(args[0])
	if err == nil {
		return site.Domains, nil
	}
	domain, bad := config.NormalizeDomain(args[0])
	if bad != nil {
		return nil, err
	}
	seen := accesslog.Each(a.Engine.AccessLog(), a.Engine.Here(), time.Time{}, func(r accesslog.Request) error {
		if r.Host == domain || r.Host == domain+".localhost" { // api.shop 這種的，後面可以不寫
			domain = r.Host
			return io.EOF // 找到一筆就夠了
		}
		return nil
	})
	if errors.Is(seen, io.EOF) {
		return []string{domain}, nil
	}
	return nil, errors.Join(err, seen)
}

func (a *App) exportLogs(_ context.Context, args []string) error {
	format, since, until, raw, caddyOnly := "", "", "", false, false
	source := export.Source{Path: a.Engine.AccessLog(), Here: a.Engine.Here(), Version: a.Version, Lang: a.Lang}
	rest, err := flags(args, map[string]*string{"--format": &format, "--since": &since, "--until": &until, "--status": &source.Filter.Status, "--method": &source.Filter.Method, "--search": &source.Filter.Search}, map[string]*bool{"--raw": &raw, "--caddy": &caddyOnly})
	if err != nil {
		return err
	}
	if caddyOnly && len(rest) > 0 {
		return term.Usage(lang.T("--caddy 不能跟網域一起用。"))
	}
	for _, x := range []struct {
		text string
		at   *time.Time
	}{{since, &source.Filter.Since}, {until, &source.Filter.Until}} {
		if x.text != "" {
			if *x.at, err = accesslog.Moment(x.text, time.Now()); err != nil {
				return err
			}
		}
	}
	if caddyOnly {
		f, err := export.Find(export.Notes, cmp.Or(format, "csv"))
		if err != nil {
			return err
		}
		return export.WriteMessages(a.Out, f, a.Lang, a.Engine.RuntimeLog(), source.Filter, nil)
	}
	f, err := export.Find(export.Requests, cmp.Or(format, "combined"))
	if err == nil {
		err = source.Filter.Check()
	}
	if err != nil {
		return err
	}
	if source.Filter.Hosts, err = a.hosts(rest); err != nil {
		return err
	}
	source.Raw = raw
	return export.Write(a.Out, f, source)
}

// last 是要印最後幾行，和要不要持續看下去。
type last struct {
	count  string
	follow bool
}

// print 印出 read 給的每一行，none 是一行都沒有時要說的。持續看下去的話，到使用者按 Ctrl+C 為止。
func (l last) print(ctx context.Context, a *App, none *lang.Text, read func() ([]string, error)) error {
	limit, err := strconv.Atoi(l.count)
	if err != nil || limit < 1 {
		return term.Usage(lang.T("-n 後面必須是筆數。"))
	}
	for first := true; ; first = false {
		lines, err := read()
		if err != nil {
			return err
		}
		if first {
			lines = lines[max(0, len(lines)-limit):]
		}
		for _, line := range lines {
			fmt.Fprintln(a.Out, line)
		}
		if !l.follow {
			if len(lines) == 0 {
				fmt.Fprintln(a.Out, none.In(a.Lang))
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (a *App) events(ctx context.Context, args []string) error {
	l := last{count: "50"}
	rest, err := flags(args, map[string]*string{"-n": &l.count}, map[string]*bool{"-f": &l.follow})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return term.Usage(nil)
	}
	paint, at := term.Painter(a.Out), engine.EventCursor{}
	return l.print(ctx, a, lang.T("尚無事件。"), func() (lines []string, err error) {
		var list []events.Entry
		list, at, err = a.Engine.EventsAfter(ctx, at, 10_000, a.Lang)
		for _, e := range list {
			text := e.Text
			if e.Bad {
				text = paint(term.Red, text)
			}
			if e.By != events.Self {
				text = a.t("{what}（{why}）", text, paint(term.Gray, events.Who(e.By).In(a.Lang)))
			}
			lines = append(lines, e.At.Local().Format("01/02 15:04:05")+"  "+text)
		}
		return lines, err
	})
}

func (a *App) exportEvents(ctx context.Context, args []string) error {
	format := "csv"
	rest, err := flags(args, map[string]*string{"--format": &format}, nil)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return term.Usage(nil)
	}
	f, err := export.Find(export.Notes, format)
	if err != nil {
		return err
	}
	return export.WriteEvents(a.Out, f, a.Lang, func(add func(events.Entry) error) error { return a.Engine.EachEvent(ctx, a.Lang, add) })
}

// statsOf 讀要看哪個網域、從多久以前開始。沒寫是全部的最近 24 小時。
func (a *App) statsOf(args []string, more map[string]*string) (hosts []string, ago time.Duration, err error) {
	since := "24h"
	values := map[string]*string{"--since": &since}
	maps.Copy(values, more)
	rest, err := flags(args, values, nil)
	if err != nil {
		return nil, 0, err
	}
	if ago, err = config.ParseDuration(since); err != nil {
		return nil, 0, lang.T("無法辨識時間「{what}」，格式例如 1h、24h 或 7d", since)
	}
	hosts, err = a.hosts(rest)
	return hosts, ago, err
}

func (a *App) stats(_ context.Context, args []string) error {
	hosts, ago, err := a.statsOf(args, nil)
	if err != nil {
		return err
	}
	window := stats.Since(ago, time.Now())
	r, err := a.Engine.Stats.Report(window, hosts)
	if err != nil {
		return err
	}
	a.say("從{when}到現在", window.Starts[0].Local().Format("01/02 15:04"))
	if r.Total.Count == 0 {
		a.say("這段時間沒有連線。")
		return nil
	}
	fmt.Fprintln(a.Out)
	failed := comma(r.Total.Failed)
	if r.Total.Failed > 0 {
		failed = a.t("{failed}（{percent}）", failed, percent(r.Total.Failed, r.Total.Count))
	}
	term.Table(a.Out, [][]string{{a.t("請求數"), comma(r.Total.Count)}, {a.t("錯誤"), failed}, {a.t("中位數"), speed(r.Total.P50)}, {"P95", speed(r.Total.P95)}}, nil)
	for _, x := range []struct {
		title string
		rows  []stats.Row
	}{{a.t("每個網域"), r.Hosts}, {a.t("請求最多的路徑"), r.Most}, {a.t("回應最慢的路徑"), r.Slow}, {a.t("錯誤最多的路徑"), r.Failed}} {
		if len(x.rows) == 0 {
			continue
		}
		rows := [][]string{{x.title, a.t("請求數"), a.t("錯誤"), a.t("中位數"), "P95"}}
		for _, row := range x.rows {
			rows = append(rows, []string{nameOf(row), comma(row.Count), comma(row.Failed), speed(row.P50), speed(row.P95)})
		}
		fmt.Fprintln(a.Out)
		term.Headed(a.Out, term.Bold, rows)
	}
	return nil
}

// nameOf 是一個網域，或加上路徑。路徑前面有方法時，方法要放到最前面。
func nameOf(r stats.Row) string {
	method, path, found := strings.Cut(r.Path, " ")
	if !found {
		return r.Host + r.Path
	}
	return method + " " + r.Host + path
}

func speed(ms *float64) string {
	switch {
	case ms == nil:
		return "-"
	case *ms >= 1000:
		return strconv.FormatFloat(*ms/1000, 'f', 1, 64) + " s"
	}
	return strconv.Itoa(max(1, int(*ms+0.5))) + " ms"
}

// comma 三位一逗號。
func comma(n int64) string {
	s := strconv.FormatInt(n, 10)
	var parts []string
	for len(s) > 3 {
		parts, s = append(parts, s[len(s)-3:]), s[:len(s)-3]
	}
	parts = append(parts, s)
	slices.Reverse(parts)
	return strings.Join(parts, ",")
}

// percent 有錯就不會是 0%，有對的就不會是 100%。
func percent(part, all int64) string {
	if part == all {
		return "100%"
	}
	return strconv.FormatFloat(min(99.9, max(0.1, float64(part)/float64(all)*100)), 'f', 1, 64) + "%"
}

func (a *App) exportStats(_ context.Context, args []string) error {
	format := "csv"
	hosts, ago, err := a.statsOf(args, map[string]*string{"--format": &format})
	if err != nil {
		return err
	}
	f, err := export.Find(export.Tables, format)
	if err != nil {
		return err
	}
	table, err := a.Engine.Stats.Table(stats.Series(ago, time.Now()), hosts)
	if err != nil {
		return err
	}
	return export.WriteStats(a.Out, f, a.Lang, table)
}
