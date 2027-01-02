package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/bench"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/stats"
	"devdomain/internal/term"
	"devdomain/lang"
)

func (a *App) bench(ctx context.Context, args []string) error {
	var in engine.BenchInput
	var clients, count, rate string
	rest, err := flags(args, map[string]*string{"-c": &clients, "-t": &in.Time, "-n": &count, "-r": &rate, "-X": &in.Method, "--data": &in.Body, "--type": &in.Type}, nil)
	if err != nil {
		return err
	}
	for _, x := range []struct {
		flag, text string
		into       *int
	}{{"-c", clients, &in.Clients}, {"-n", count, &in.Count}, {"-r", rate, &in.Rate}} {
		if x.text == "" {
			continue
		}
		if *x.into, err = strconv.Atoi(x.text); err != nil || *x.into < 1 {
			return term.Usage(lang.T("{flag}後面必須是數字。", x.flag))
		}
	}
	switch len(rest) {
	case 0:
		return a.benches()
	case 1: // 整個網址貼上也可以
		_, address, found := strings.Cut(rest[0], "://")
		if !found {
			address = rest[0]
		}
		host, path, _ := strings.Cut(address, "/")
		rest = []string{host, "/" + path}
	case 2:
	default:
		return term.Usage(nil)
	}
	in.Host, in.Path = rest[0], rest[1]
	if found, err := a.hosts(rest[:1]); err == nil && len(found) > 0 && !strings.HasPrefix(found[0], "*") { // 名稱，或 api.shop 這種省略後面的
		in.Host = found[0]
	}

	b, err := a.Engine.PrepareBench(ctx, in)
	var problems config.Problems
	if errors.As(err, &problems) {
		for _, p := range problems.Said(a.Lang) {
			fmt.Fprintln(a.Err, p.Message)
		}
		return errQuiet
	}
	if err != nil {
		return err
	}
	a.say("測試 {url}，{plan}。", methodURL(b.Plan), a.planOf(b.Plan))
	if b.Target != "" {
		a.say("目標：{target}。", b.Target)
	}
	before, err := a.Engine.Benches()
	if err != nil {
		b.Close()
		return err
	}
	r, err := b.Do(ctx)
	if err != nil {
		return err
	}
	a.report(r)
	if i := slices.IndexFunc(before, func(x bench.Result) bool { return x.P50 != nil && x.Comparable(r.Plan) }); i >= 0 {
		fmt.Fprintln(a.Out)
		a.compare(before[i], r)
	}
	if r.Ended == bench.Silent || r.Ended == bench.Away {
		return errQuiet
	}
	return nil
}

func methodURL(p bench.Plan) string {
	if p.Method == "GET" {
		return p.URL
	}
	return p.Method + " " + p.URL
}

// planOf 是同時幾個人、多久、幾次。
func (a *App) planOf(p bench.Plan) string {
	parts := []string{a.t("{n}個連線", p.Clients)}
	if p.Count > 0 {
		parts = append(parts, a.t("{n}次", p.Count))
	} else if p.Seconds == 0 {
		parts = append(parts, a.t("不限時間"))
	} else {
		parts = append(parts, a.t("{seconds}秒", trim(p.Seconds)))
	}
	if p.Rate > 0 {
		parts = append(parts, a.t("每秒{n}次", p.Rate))
	}
	return lang.Join(parts).In(a.Lang)
}

func trim(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func (a *App) report(r bench.Result) {
	fmt.Fprintln(a.Out)
	switch r.Ended {
	case bench.Stopped:
		a.say("測試提前停止，以下為目前的結果。")
	case bench.Silent:
		a.say("伺服器持續沒有回應，測試已停止。")
	case bench.Away:
		a.say("部分請求會送到外部網站，測試已停止。")
	}
	if r.Sent == 0 {
		a.say("尚無結果。")
		return
	}
	rows := [][]string{{a.t("每秒請求數"), perSecond(r.PerSecond)}, {a.t("請求數"), comma(r.Sent)}}
	if n := r.Failed(); n > 0 {
		rows = append(rows, []string{a.t("錯誤"), a.t("{failed}（{percent}）", comma(n), percent(n, r.Sent))})
	}
	if r.Late > 0 {
		rows = append(rows, []string{a.t("未送出"), comma(r.Late)})
	}
	if r.P50 != nil {
		rows = append(rows, []string{a.t("平均"), exact(r.Average)}, []string{a.t("最快"), exact(r.Fastest)}, []string{a.t("中位數"), exact(*r.P50)}, []string{"P95", exact(*r.P95)}, []string{a.t("最慢的 1%"), exact(*r.P99)}, []string{a.t("最慢"), exact(r.Slowest)})
	}
	term.Table(a.Out, rows, nil)

	if len(r.Buckets) > 0 {
		most := slices.MaxFunc(r.Buckets, func(x, y stats.Bucket) int { return cmp.Compare(x.Count, y.Count) }).Count
		rows = [][]string{{a.t("回應時間"), "", a.t("請求數")}}
		for _, b := range r.Buckets {
			name := a.t("{time}以內", speed(&b.To))
			if b.To == 0 {
				name = a.t("超過{time}", speed(&b.Over))
			}
			rows = append(rows, []string{name, strings.Repeat("█", int(math.Ceil(float64(b.Count)/float64(most)*30))), comma(b.Count)})
		}
		fmt.Fprintln(a.Out)
		term.Headed(a.Out, term.Bold, rows)
	}

	rows = [][]string{{a.t("狀態碼"), a.t("請求數")}}
	for _, code := range slices.Sorted(maps.Keys(r.Codes)) {
		rows = append(rows, []string{strconv.Itoa(code), comma(r.Codes[code])})
	}
	for _, x := range [][2]string{{"timeout", a.t("逾時")}, {"closed", a.t("中斷連線")}} {
		if n := r.Errors[x[0]]; n > 0 {
			rows = append(rows, []string{x[1], comma(n)})
		}
	}
	fmt.Fprintln(a.Out)
	term.Headed(a.Out, term.Bold, rows)
}

// compare 用每秒幾次和平均比，這兩個是實際的數字，百分位是用區間估的。
func (a *App) compare(old, now bench.Result) {
	a.say("與上一次（{when}）比較：", old.At.Local().Format("01/02 15:04"))
	rows := [][]string{{a.t("每秒請求數"), perSecond(old.PerSecond) + " → " + perSecond(now.PerSecond), a.change(old.PerSecond, now.PerSecond)}}
	if old.P50 != nil && now.P50 != nil {
		rows = append(rows, []string{a.t("平均"), exact(old.Average) + " → " + exact(now.Average), a.change(old.Average, now.Average)})
	}
	if old.Failed()+now.Failed() > 0 {
		rows = append(rows, []string{a.t("錯誤"), comma(old.Failed()) + " → " + comma(now.Failed()), ""})
	}
	term.Table(a.Out, rows, nil)
}

// alike 是差多少以內算差不多。同樣的程式量兩次本來就會差一點。
const alike = 0.1

func (a *App) change(old, now float64) string {
	if old == 0 {
		return ""
	}
	switch by := now/old - 1; {
	case math.Abs(by) < alike:
		return a.t("相近")
	default:
		return fmt.Sprintf("%+.0f%%", by*100)
	}
}

func perSecond(n float64) string {
	if n < 100 {
		return strconv.FormatFloat(n, 'f', 1, 64)
	}
	return comma(int64(n + 0.5))
}

// exact 是實際量到的花費，很快的也要分得出來。
func exact(ms float64) string {
	if ms < 10 {
		return strconv.FormatFloat(ms, 'f', 1, 64) + " ms"
	}
	return speed(&ms)
}

// benches 列出最近量過的。
func (a *App) benches() error {
	list, err := a.Engine.Benches()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		a.say("尚無測試結果。執行 devdomain bench shop /api/orders 進行測試。")
		return nil
	}
	rows := [][]string{{a.t("時間"), a.t("網址"), a.t("測試方式"), a.t("每秒請求數"), a.t("平均"), "P95", a.t("錯誤")}}
	for _, r := range list {
		average := "-"
		if r.P50 != nil {
			average = exact(r.Average)
		}
		rows = append(rows, []string{r.At.Local().Format("01/02 15:04"), methodURL(r.Plan), a.planOf(r.Plan), perSecond(r.PerSecond), average, speed(r.P95), comma(r.Failed())})
	}
	term.Headed(a.Out, term.Bold, rows)
	return nil
}
