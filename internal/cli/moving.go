package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/host/view"
	"devdomain/internal/moving"
	"devdomain/internal/term"
	"devdomain/lang"
)

// importForeign 匯入 nginx 或 Caddy 的設定檔。先列出會新增什麼，再問要不要。
// 內容從 stdin 來的沒辦法問，只列出來，加 --yes 才會加進來。從本機執行時，問的是電腦上的腳本。
func (a *App) importForeign(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] != moving.FromNginx && args[0] != moving.FromCaddy {
		return term.Usage(lang.T("--from 後面要寫 nginx 或 caddy。"))
	}
	from, yes, file := args[0], false, ""
	for _, arg := range args[1:] {
		switch {
		case arg == "--yes" || arg == "-y":
			yes = true
		case strings.HasPrefix(arg, "-") || file != "":
			return term.Usage(nil)
		default:
			file = arg
		}
	}
	read := func() ([]byte, error) { return io.ReadAll(a.In) }
	if file != "" {
		read = func() ([]byte, error) { return os.ReadFile(file) }
	}
	text, err := read()
	if err != nil {
		return err
	}
	plan, err := a.Engine.ReadForeign(ctx, from, filepath.Base(file), string(text))
	if err != nil {
		return err
	}
	if !yes {
		a.showPlan(plan.Said(a.Lang))
	}
	chosen := []config.Site{}
	for _, f := range plan.Sites {
		if len(f.Taken) == 0 && len(f.Wrong) == 0 {
			chosen = append(chosen, f.Site)
		}
	}
	switch {
	case len(chosen) == 0:
		return lang.T("沒有可以加進來的網域")
	case !yes && file == "":
		return nil
	case !yes:
		a.say("")
		if !term.Confirm(a.In, a.Out, a.t("要加進這{n}個網域嗎？", len(chosen))) {
			a.say("沒有加進來。")
			return nil
		}
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	c.Sites, c.Forwards = chosen, nil
	got, err := a.Engine.Merge(ctx, c)
	if err != nil {
		return err
	}
	waiting := got.Waiting
	got.Waiting = nil
	a.sayImported(got)
	if len(waiting) > 0 {
		a.say("{names}先暫停了。看過資料夾和密碼，再用 devdomain start 啟動。", lang.Join(waiting))
	}
	return nil
}

// showPlan 列出看到了什麼。
func (a *App) showPlan(plan moving.Plan) {
	paint := term.Painter(a.Out)
	left := func(indent string, all []moving.Left) {
		for _, l := range all {
			a.write(indent + a.t("第{line}行：{why}", l.Line, l.Why))
			a.write(indent + "  " + paint(term.Gray, l.Text))
		}
	}
	for _, f := range plan.Sites {
		title := strings.Join(f.Site.Domains, " ")
		if names := strings.Join(f.Names, " "); names != "" && names != title {
			title = a.t("{name}（原本是{old}）", title, names)
		}
		a.write(paint(term.Bold, title))
		a.write("  " + describe(f.Site.Action, view.State{}).In(a.Lang))
		for _, r := range f.Site.Rules {
			a.write("  " + ruleText(r) + " → " + describe(r.Action, view.State{}).In(a.Lang))
		}
		switch {
		case len(f.Taken) > 0:
			a.write("  " + paint(term.Yellow, a.t("已經有{names}了，不會加進來", lang.Join(f.Taken))))
		case len(f.Problems) > 0:
			a.write("  " + paint(term.Yellow, a.t("不能加進來：{why}", strings.Join(f.Problems, " "))))
		case f.Waits:
			a.write("  " + a.t("會先暫停。資料夾和密碼要看過，再用 devdomain start 啟動"))
		}
		left("  ", f.Left)
		a.write("")
	}
	if len(plan.Left) > 0 {
		a.say("這幾行沒有加進來：")
		left("  ", plan.Left)
	}
	if len(plan.Unused) > 0 {
		a.say("在這裡用不到的：{names}", strings.Join(plan.Unused, " "))
	}
}

func (a *App) write(text string) { io.WriteString(a.Out, text+"\n") }
