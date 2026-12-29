package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/term"
	"devdomain/lang"
)

func (a *App) settings(ctx context.Context, args []string) error {
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		shown := c.Settings.Masked()
		a.show(params(&shown))
		return nil
	}
	if err := assign(params(&c.Settings), args, a.stdin); err != nil {
		return err
	}
	if err := a.Engine.SaveSettings(ctx, c.Settings); err != nil {
		return err
	}
	a.say("已修改設定。")
	return nil
}

func (a *App) caddyfile(_ context.Context, args []string) error {
	if len(args) > 0 {
		return term.Usage(nil)
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	fmt.Fprint(a.Out, a.Engine.Render(c).Text)
	return nil
}

func (a *App) history(_ context.Context, args []string) error {
	if len(args) > 0 {
		return term.Usage(nil)
	}
	h, err := a.Engine.Store.History()
	if err != nil {
		return err
	}
	if len(h) == 0 {
		a.say("還沒有變更紀錄。")
		return nil
	}
	rows := [][]string{{a.t("編號"), a.t("時間"), a.t("變更"), a.t("網域")}}
	for i, e := range h {
		label := e.Said(a.Lang).Label
		if i == 0 {
			label = a.t("{what}（目前）", label)
		}
		rows = append(rows, []string{strconv.Itoa(i + 1), e.At.Local().Format("01/02 15:04:05"), label, a.t("{n}個", e.Sites)})
	}
	term.Table(a.Out, rows, nil)
	return nil
}

func (a *App) restore(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return term.Usage(lang.T("要寫編號，用 devdomain history 查。"))
	}
	h, err := a.Engine.Store.History()
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > len(h) {
		return lang.T("沒有編號{what}的變更紀錄，用 devdomain history 查", args[0])
	}
	if err := a.Engine.Restore(ctx, h[n-1].ID); err != nil {
		return err
	}
	a.say("已還原到{when}（{label}）。", h[n-1].At.Local().Format("01/02 15:04:05"), h[n-1].Said(a.Lang).Label)
	return nil
}

func (a *App) export(_ context.Context, args []string) error {
	if len(args) > 1 {
		return term.Usage(nil)
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(c.Shared(), "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if len(args) == 1 {
		return os.WriteFile(args[0], b, 0o600)
	}
	_, err = a.Out.Write(b)
	return err
}

// importConfig 沒寫檔案時從 stdin 讀。從本機執行時，檔案內容就是這樣送進 container 的。
func (a *App) importConfig(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "--from" {
		return a.importForeign(ctx, args[1:])
	}
	in, load := a.In, a.Engine.Import
	if len(args) > 0 && args[0] == "--add" {
		load, args = a.Engine.Merge, args[1:]
	}
	switch len(args) {
	case 0:
	case 1:
		f, err := os.Open(args[0])
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	default:
		return term.Usage(nil)
	}
	c, err := config.Decode(in)
	if err != nil {
		return err
	}
	got, err := load(ctx, c)
	if err != nil {
		return err
	}
	a.sayImported(got)
	return nil
}

func (a *App) sayImported(got engine.Imported) {
	if got.Added > 0 || got.Forwards == 0 {
		a.say("已匯入{n}個網域。", got.Added)
	}
	if got.Forwards > 0 {
		a.say("已匯入{n}筆 port 轉送。", got.Forwards)
	}
	if len(got.Skipped) > 0 {
		a.say("已經有的沒有動：{names}。", lang.Join(got.Skipped))
	}
	if len(got.Waiting) > 0 {
		a.say("{names}先暫停了。密碼和標頭裡的 token 不會匯出，用 devdomain edit 重新填好，再用 devdomain start 啟動。", lang.Join(got.Waiting))
	}
	if len(got.Held) > 0 {
		a.say("{names}先暫停了。看過接到哪裡之後，用 devdomain port start 啟動。", lang.Join(got.Held))
	}
}
