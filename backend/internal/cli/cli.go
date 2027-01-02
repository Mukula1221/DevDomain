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
var whyDown = lang.T("Caddy 未執行。請使用 docker logs devdomain 或 podman logs devdomain 檢視原因")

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
		{"list", lang.T("list"), lang.T("列出所有網域和目標的連線狀態"), (*App).list},
		{"add", lang.T("add <網域> <目標> [參數=值 ...]"), lang.T("新增網域，例如 add shop 5173"), (*App).add},
		{"save", lang.T("save <專案> [網域]"), lang.T("儲存專案的網域，以便設定路徑規則、標頭和密碼"), (*App).save},
		{"edit", lang.T("edit <網域> [參數=值 ...]"), lang.T("修改網域。不加參數時列出目前的值"), (*App).edit},
		{"rule", lang.T("rule <網域> <路徑> <目標|off> [--when 條件] [--rewrite 路徑] [--strip] [--exact]"), lang.T("設定路徑規則，例如 rule shop /api 5000。條件寫成 --when \"header X-Version is 2\""), (*App).rule},
		{"target", lang.T("target <網域> [<目標> <比重|on|off>]"), lang.T("檢視每個目標的狀態。可變更比重或停用目標，例如 target shop 5174 off"), (*App).target},
		{"rm", lang.T("rm <網域>"), lang.T("刪除網域"), (*App).remove},
		{help: lang.T("Port 轉送和信件")},
		{"port", portUsage, lang.T("將本機 port 轉送到其他主機，例如 port add 5433 db.internal:5432。不加參數時列出全部"), (*App).port},
		{"mail", mailUsage, lang.T("攔截開發中程式寄出的信件，不會實際寄出。不加參數時列出收到的信件"), (*App).mail},
		{"share", shareUsage, lang.T("暫時分享給同一個網路，以手機掃描 QR code 即可瀏覽。1 小時後自動關閉"), (*App).share},
		{help: lang.T("控制")},
		{"start", lang.T("start [網域]"), lang.T("啟動。不寫網域就是全部"), (*App).start},
		{"pause", lang.T("pause [網域]"), lang.T("暫停。不寫網域就是全部"), (*App).pause},
		{"restart", lang.T("restart"), lang.T("重新啟動 Caddy｜指令"), (*App).restart},
		{"reset", lang.T("reset [--all] [--yes]"), lang.T("重設設定，保留網域和 port 轉送。加上 --all 會全部清除"), (*App).reset},
		{help: lang.T("查看")},
		{"status", lang.T("status [--quiet]"), lang.T("檢視目前狀態。加上 --quiet 時，僅以結束代碼表示 Caddy 是否執行"), (*App).status},
		{"check", lang.T("check"), lang.T("檢查每個目標的連線，並提供修正方式"), (*App).check},
		{"logs", lang.T("logs [網域|--caddy] [-n 筆數] [-f]"), lang.T("檢視連線記錄。加上 --caddy 檢視 Caddy 訊息，加上 -f 持續顯示"), (*App).logs},
		{"logs export", lang.T("logs export [網域|--caddy] [-o 檔案]"), lang.T("匯出連線記錄。--format csv 指定格式，--since 1h 指定時間，--raw 不遮蔽密碼和 token"), (*App).exportLogs},
		{"stats", lang.T("stats [網域] [--since 24h]"), lang.T("檢視每個網域的請求數、錯誤和回應時間"), (*App).stats},
		{"stats export", lang.T("stats export [網域] [-o 檔案]"), lang.T("匯出統計。--format 選 xlsx、csv 或 jsonl，--since 7d 選時間"), (*App).exportStats},
		{"bench", lang.T("bench [網域] [路徑] [-c 連線數] [-t 時間] [-n 請求數]"), lang.T("壓力測試，例如 bench shop /api -c 10 -t 10s。不指定網域時列出最近的測試"), (*App).bench},
		{"events", lang.T("events [-n 筆數] [-f]"), lang.T("檢視事件，例如伺服器異常停止、設定變更"), (*App).events},
		{"events export", lang.T("events export [-o 檔案]"), lang.T("匯出事件。--format 選 xlsx、csv、jsonl 或 syslog"), (*App).exportEvents},
		{"caddyfile", lang.T("caddyfile"), lang.T("顯示目前的 Caddyfile"), (*App).caddyfile},
		{help: lang.T("設定")},
		{"settings", lang.T("settings [參數=值 ...]"), lang.T("修改整體設定。不加參數時列出目前的值"), (*App).settings},
		{"password", passwordUsage, lang.T("重設管理畫面的密碼，並顯示新密碼。off 移除密碼，token 產生 AI 工具用的 token"), (*App).password},
		{"history", lang.T("history"), lang.T("列出變更紀錄"), (*App).history},
		{"restore", lang.T("restore <編號>"), lang.T("還原到某一筆變更紀錄"), (*App).restore},
		{"export", lang.T("export [檔案]"), lang.T("匯出設定。不指定檔案時直接顯示"), (*App).export},
		{"import", lang.T("import [--add] [--from nginx|caddy] <檔案>"), lang.T("匯入設定並取代目前的設定。加上 --add 僅加入不存在的項目。--from 讀取 nginx 或 Caddy 設定檔，列出內容後再確認"), (*App).importConfig},
		{help: lang.T("憑證和版本")},
		{"cert", certUsage, lang.T("顯示根憑證。new 簽發憑證給其他程式，use 讓網域使用自訂憑證"), (*App).cert},
		{"update", lang.T("update [check|apply|skip|rollback]"), lang.T("檢查、更新、略過或還原 Caddy 版本"), (*App).update},
		{"version", lang.T("version"), lang.T("顯示 DevDomain 和 Caddy 的版本"), (*App).version},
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
		fmt.Fprintln(a.Err, a.t("沒有「{command}」這個指令。執行 devdomain help 檢視可用的指令。", args[0]))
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
