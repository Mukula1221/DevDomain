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
	"devdomain/internal/term"
)

// App 是執行一次指令需要的東西。
type App struct {
	Engine  *engine.Engine
	Version string
	In      io.Reader
	Out     io.Writer
	Err     io.Writer
}

// Caddy 起不來的原因只會印在 container 的記錄裡，不會在連線記錄裡。
const whyDown = "Caddy 沒有在執行。原因在 container 的記錄裡，用 docker logs devdomain 或 podman logs devdomain 看"

type command struct {
	name  string
	usage string
	help  string
	run   func(a *App, ctx context.Context, args []string) error
}

// 照這個順序顯示在 help 裡。空白的 name 是分隔用的標題。
func commands() []command {
	return []command{
		{help: "網域"},
		{"list", "list", "列出所有網域，還有目標連不連得到", (*App).list},
		{"add", "add <網域> <目標> [參數=值 ...]", "新增網域，例如 add shop 5173", (*App).add},
		{"save", "save <專案> [網域]", "把自動接上的專案存成自己新增的，之後可以設定路徑規則、標頭和密碼", (*App).save},
		{"edit", "edit <網域> [參數=值 ...]", "修改網域。不寫參數就列出目前的值", (*App).edit},
		{"rule", "rule <網域> <路徑> <目標|off>", "設定路徑規則，例如 rule shop /api 5000", (*App).rule},
		{"rm", "rm <網域>", "刪除網域", (*App).remove},
		{help: "控制"},
		{"start", "start [網域]", "啟動。不寫網域就是全部", (*App).start},
		{"pause", "pause [網域]", "暫停。不寫網域就是全部", (*App).pause},
		{"restart", "restart", "重新啟動 Caddy", (*App).restart},
		{"reset", "reset [--all] [--yes]", "重設設定，網域留著。加 --all 連網域一起清掉", (*App).reset},
		{help: "查看"},
		{"status", "status", "看目前的狀態", (*App).status},
		{"check", "check", "檢查每個目標連不連得到，並說明怎麼修", (*App).check},
		{"logs", "logs [網域|--caddy] [-n 筆數] [-f]", "看連線記錄。加 --caddy 看 Caddy 訊息，加 -f 會持續顯示", (*App).logs},
		{"caddyfile", "caddyfile", "印出目前的 Caddyfile", (*App).caddyfile},
		{help: "設定"},
		{"settings", "settings [參數=值 ...]", "修改整體設定。不寫參數就列出目前的值", (*App).settings},
		{"history", "history", "列出變更紀錄", (*App).history},
		{"restore", "restore <編號>", "還原到某一筆變更紀錄", (*App).restore},
		{"export", "export [檔案]", "匯出設定。不寫檔案就直接印出來", (*App).export},
		{"import", "import [--add] <檔案>", "匯入設定，取代目前的。加 --add 只加進沒有的網域", (*App).importConfig},
		{help: "憑證和版本"},
		{"cert", "cert [--info]", "印出根憑證。加 --info 看名稱和到期日", (*App).cert},
		{"update", "update [check|apply|skip|rollback]", "檢查、更新、略過這一版、換回上一版 Caddy", (*App).update},
		{"version", "version", "看 DevDomain 和 Caddy 的版本", (*App).version},
		{"help", "help", "顯示這份說明", (*App).help},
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
	i := slices.IndexFunc(all, func(c command) bool { return c.name != "" && c.name == name })
	if i < 0 {
		fmt.Fprintf(a.Err, "沒有「%s」這個指令。執行 devdomain help 看可以用的指令。\n", args[0])
		return 2
	}
	err := all[i].run(a, ctx, args[1:])
	var usage term.UsageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &usage):
		if usage != "" {
			fmt.Fprintln(a.Err, usage)
		}
		fmt.Fprintf(a.Err, "用法：devdomain %s\n", all[i].usage)
		return 2
	default:
		a.explain(err)
		return 1
	}
}

func (a *App) explain(err error) {
	var problems config.Problems
	if errors.As(err, &problems) {
		for _, p := range problems {
			fmt.Fprintf(a.Err, "%s：%s\n", p.Field, p.Message)
		}
		return
	}
	fmt.Fprintln(a.Err, err)
}

func (a *App) say(format string, args ...any) { fmt.Fprintf(a.Out, format+"\n", args...) }

func (a *App) help(_ context.Context, _ []string) error {
	a.say("DevDomain：在這台電腦上用 https 網域開發。\n")
	a.say("用法：devdomain <指令>")
	rows, titles := [][]string{}, map[int]bool{}
	for _, c := range commands() {
		if c.name == "" {
			rows = append(rows, nil, []string{c.help})
			titles[len(rows)-1] = true
			continue
		}
		rows = append(rows, []string{"  " + c.usage, c.help})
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
