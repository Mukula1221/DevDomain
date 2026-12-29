// Package cli 是 DevDomain 的指令。有介面的版本和 cmd 版都能用。
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/term"
	"devdomain/lang"
)

// App 是執行一次指令需要的東西。
type App struct {
	Engine  *engine.Engine
	Version string
	Lang    lang.Code // 輸出用哪一種語言
	In      io.Reader
	Out     io.Writer
	Err     io.Writer
}

// Caddy 起不來的原因只會印在 container 的記錄裡，不會在連線記錄裡。
var whyDown = lang.T("Caddy 沒有在執行。原因在 container 的記錄裡，用 docker logs devdomain 或 podman logs devdomain 看")

type command struct {
	name  string
	usage *lang.Text
	help  *lang.Text
	run   func(a *App, ctx context.Context, args []string) error
}

// 照這個順序顯示在 help 裡。空白的 name 是分隔用的標題。
func commands() []command {
	return []command{
		{help: lang.T("網域")},
		{"list", lang.T("list"), lang.T("列出所有網域，還有目標連不連得到"), (*App).list},
		{"add", lang.T("add <網域> <目標> [參數=值 ...]"), lang.T("新增網域，例如 add shop 5173"), (*App).add},
		{"save", lang.T("save <專案> [網域]"), lang.T("把專案的網域存起來，之後可以設定路徑規則、標頭和密碼"), (*App).save},
		{"edit", lang.T("edit <網域> [參數=值 ...]"), lang.T("修改網域。不寫參數就列出目前的值"), (*App).edit},
		{"rule", lang.T("rule <網域> <路徑> <目標|off> [--when 條件] [--rewrite 路徑] [--strip] [--exact]"), lang.T("設定路徑規則，例如 rule shop /api 5000。條件寫成 --when \"header X-Version is 2\""), (*App).rule},
		{"target", lang.T("target <網域> [<目標> <比重|on|off>]"), lang.T("看每個目標現在怎樣。改比重，或先不用其中一個，例如 target shop 5174 off"), (*App).target},
		{"rm", lang.T("rm <網域>"), lang.T("刪除網域"), (*App).remove},
		{help: lang.T("Port 轉送和信件")},
		{"port", portUsage, lang.T("把這台電腦的 port 接到別的地方，例如 port add 5433 db.internal:5432。不寫就列出全部"), (*App).port},
		{"mail", mailUsage, lang.T("收下開發中的程式寄出的信，不會真的寄出去。不寫就列出收到的信"), (*App).mail},
		{"share", shareUsage, lang.T("暫時開給同一個網路，用手機掃 QR code 就能看。1 小時後自己關掉"), (*App).share},
		{help: lang.T("控制")},
		{"start", lang.T("start [網域]"), lang.T("啟動。不寫網域就是全部"), (*App).start},
		{"pause", lang.T("pause [網域]"), lang.T("暫停。不寫網域就是全部"), (*App).pause},
		{"restart", lang.T("restart"), lang.T("重新啟動 Caddy"), (*App).restart},
		{"reset", lang.T("reset [--all] [--yes]"), lang.T("重設設定，網域和 port 轉送留著。加 --all 全部清掉"), (*App).reset},
		{help: lang.T("查看")},
		{"status", lang.T("status [--quiet]"), lang.T("看目前的狀態。加 --quiet 只用結束代碼回答 Caddy 有沒有在執行"), (*App).status},
		{"check", lang.T("check"), lang.T("檢查每個目標連不連得到，並說明怎麼修"), (*App).check},
		{"logs", lang.T("logs [網域|--caddy] [-n 筆數] [-f]"), lang.T("看連線記錄。加 --caddy 看 Caddy 訊息，加 -f 會持續顯示"), (*App).logs},
		{"logs export", lang.T("logs export [網域|--caddy] [-o 檔案]"), lang.T("匯出連線記錄。--format csv 選格式，--since 1h 選時間，--raw 不遮掉密碼和 token"), (*App).exportLogs},
		{"stats", lang.T("stats [網域] [--since 24h]"), lang.T("看每個網域的次數、錯誤和速度"), (*App).stats},
		{"stats export", lang.T("stats export [網域] [-o 檔案]"), lang.T("把統計匯出成 CSV。--since 7d 選時間"), (*App).exportStats},
		{"bench", lang.T("bench [網域] [路徑] [-c 人數] [-t 時間] [-n 次數]"), lang.T("量速度，例如 bench shop /api -c 10 -t 10s。不寫網域就列出最近量過的"), (*App).bench},
		{"events", lang.T("events [-n 筆數] [-f]"), lang.T("看發生過的事，例如伺服器自己停掉、誰改了設定"), (*App).events},
		{"events export", lang.T("events export [-o 檔案]"), lang.T("匯出事件。--format 選 csv、jsonl 或 syslog"), (*App).exportEvents},
		{"caddyfile", lang.T("caddyfile"), lang.T("印出目前的 Caddyfile"), (*App).caddyfile},
		{help: lang.T("設定")},
		{"settings", lang.T("settings [參數=值 ...]"), lang.T("修改整體設定。不寫參數就列出目前的值"), (*App).settings},
		{"password", passwordUsage, lang.T("重設管理畫面的密碼，會印出新的。off 拿掉密碼，token 產生給 AI 工具用的 token"), (*App).password},
		{"history", lang.T("history"), lang.T("列出變更紀錄"), (*App).history},
		{"restore", lang.T("restore <編號>"), lang.T("還原到某一筆變更紀錄"), (*App).restore},
		{"export", lang.T("export [檔案]"), lang.T("匯出設定。不寫檔案就直接印出來"), (*App).export},
		{"import", lang.T("import [--add] [--from nginx|caddy] <檔案>"), lang.T("匯入設定，取代目前的。加 --add 只加進沒有的。--from 讀 nginx 或 Caddy 的設定檔，先列出來再問"), (*App).importConfig},
		{help: lang.T("憑證和版本")},
		{"cert", certUsage, lang.T("印出根憑證。new 簽一張給別的程式用，use 讓網域用你自己的憑證"), (*App).cert},
		{"update", lang.T("update [check|apply|skip|rollback]"), lang.T("檢查、更新、略過這一版、換回上一版 Caddy"), (*App).update},
		{"version", lang.T("version"), lang.T("看 DevDomain 和 Caddy 的版本"), (*App).version},
		{"help", lang.T("help"), lang.T("顯示這份說明"), (*App).help},
	}
}

var aliases = map[string]string{"ls": "list", "stop": "pause", "resume": "start", "delete": "rm", "remove": "rm", "set": "edit", "log": "logs", "doctor": "check", "-h": "help", "--help": "help", "-v": "version", "--version": "version"}

// Run 執行指令並回傳結束代碼：0 成功，1 失敗，2 用法不對。
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		args = []string{"help"}
	}
	name := args[0]
	if full, ok := aliases[name]; ok {
		name = full
	}
	all := commands()
	named := func(name string) int {
		return slices.IndexFunc(all, func(c command) bool { return c.name != "" && c.name == name })
	}
	i := -1
	if len(args) > 1 { // 兩個字的，例如 logs export
		if i = named(name + " " + args[1]); i >= 0 {
			args = args[1:]
		}
	}
	if i < 0 {
		i = named(name)
	}
	if i < 0 {
		fmt.Fprintln(a.Err, a.t("沒有「{command}」這個指令。執行 devdomain help 看可以用的指令。", args[0]))
		return 2
	}
	err := all[i].run(a, events.With(ctx, events.Command), args[1:])
	var usage term.UsageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &usage):
		if usage.Why != nil {
			fmt.Fprintln(a.Err, usage.In(a.Lang))
		}
		fmt.Fprintln(a.Err, a.t("用法：devdomain {command}", all[i].usage))
		return 2
	default:
		a.explain(err)
		return 1
	}
}

// errQuiet 是結束代碼要是 1，但是什麼都不用印。
var errQuiet = errors.New("quiet")

func (a *App) explain(err error) {
	if errors.Is(err, errQuiet) {
		return
	}
	var problems config.Problems
	if errors.As(err, &problems) {
		for _, p := range problems.Said(a.Lang) {
			fmt.Fprintln(a.Err, a.t("{name}：{why}", p.Field, p.Message))
		}
		return
	}
	fmt.Fprintln(a.Err, lang.Say(a.Lang, err))
}

func (a *App) t(source string, args ...any) string { return lang.T(source, args...).In(a.Lang) }

func (a *App) say(source string, args ...any) { fmt.Fprintln(a.Out, a.t(source, args...)) }

func (a *App) help(_ context.Context, _ []string) error {
	a.say("DevDomain：在這台電腦上用 https 網域開發。")
	a.say("")
	a.say("用法：devdomain <指令>")
	rows, titles := [][]string{}, map[int]bool{}
	for _, c := range commands() {
		if c.name == "" {
			rows = append(rows, nil, []string{c.help.In(a.Lang)})
			titles[len(rows)-1] = true
			continue
		}
		rows = append(rows, []string{"  " + c.usage.In(a.Lang), c.help.In(a.Lang)})
	}
	paint := term.Painter(a.Out)
	term.Table(a.Out, rows, func(row, _ int, s string) string {
		if titles[row] {
			return paint(term.Bold, s)
		}
		return s
	})
	return nil
}
