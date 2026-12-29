package cli

import (
	"context"
	"fmt"
	"time"

	"devdomain/internal/term"
	"devdomain/lang"
)

func (a *App) start(ctx context.Context, args []string) error { return a.setPaused(ctx, args, false) }

func (a *App) pause(ctx context.Context, args []string) error { return a.setPaused(ctx, args, true) }

func (a *App) setPaused(ctx context.Context, args []string, paused bool) error {
	switch len(args) {
	case 0:
		if err := a.Engine.PauseAll(ctx, paused); err != nil {
			return err
		}
		if paused {
			a.say("已暫停全部網域。")
		} else {
			a.say("已啟動全部網域。")
		}
	case 1:
		s, err := a.find(args[0])
		if err != nil {
			return err
		}
		if err := a.Engine.PauseSite(ctx, s.ID, paused); err != nil {
			return err
		}
		if paused {
			a.say("已暫停 {name}。", s.Title())
		} else {
			a.say("已啟動 {name}。", s.Title())
		}
		if c, err := a.Engine.Store.Load(); err == nil && c.Paused && !paused {
			a.say("不過目前全部暫停中，要再執行 devdomain start 才會生效。")
		}
	default:
		return term.Usage(nil)
	}
	return nil
}

// waitBack 等 Caddy 重新啟動完成。cmd 版會連 container 一起重開，等不到結果。
func (a *App) waitBack(ctx context.Context) error {
	if !a.Engine.UI {
		a.say("container 會重新啟動，大約需要幾秒。用 devdomain status 確認。")
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	wait := func(ready func() bool) error {
		for !ready() {
			select {
			case <-ctx.Done():
				return lang.T("等太久了，{why}", whyDown)
			case <-time.After(20 * time.Millisecond):
			}
		}
		return nil
	}
	// 舊的 Caddy 要過一下才會真的結束，先等到停了，再等新的起來。
	if err := wait(func() bool { return !a.Engine.Caddy.Running(ctx) }); err != nil {
		return err
	}
	return wait(func() bool { return !a.Engine.Caddy.Versions.OnTrial() && a.Engine.Caddy.Running(ctx) })
}

func (a *App) restart(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return term.Usage(nil)
	}
	if err := a.Engine.Restart(ctx); err != nil {
		return err
	}
	if err := a.waitBack(ctx); err != nil {
		return err
	}
	if a.Engine.UI {
		a.say("已重新啟動。")
	}
	return nil
}

func (a *App) reset(ctx context.Context, args []string) error {
	all, yes := false, false
	for _, x := range args {
		switch x {
		case "--all":
			all = true
		case "--yes", "-y":
			yes = true
		default:
			return term.Usage(nil)
		}
	}
	question, act := a.t("要把整體設定換回預設值嗎？網域會留著。"), a.Engine.ResetSettings
	if all {
		question, act = a.t("要清掉所有網域、port 轉送和設定嗎？憑證會留著。"), a.Engine.ResetAll
	}
	if !yes && !term.Confirm(a.In, a.Out, question) {
		return lang.T("沒有重設")
	}
	if err := act(ctx); err != nil {
		return err
	}
	a.say("已重設。要復原的話，執行 devdomain restore 2。")
	return nil
}

func (a *App) status(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "--quiet" {
		if !a.Engine.Caddy.Running(ctx) {
			return errQuiet
		}
		return nil
	}
	if len(args) > 0 {
		return term.Usage(nil)
	}
	c, err := a.Engine.Store.Load()
	if err != nil {
		return err
	}
	service := lang.T("執行中")
	switch {
	case !a.Engine.Caddy.Running(ctx):
		service = whyDown
	case c.Paused:
		service = lang.T("全部暫停中")
	}
	mode := lang.T("cmd 版")
	if a.Engine.UI {
		mode = lang.T("有介面的版本，{url}", fmt.Sprintf("http://localhost:%d", a.Engine.UIPort))
	}
	paused := 0
	for _, s := range c.Sites {
		if s.Paused {
			paused++
		}
	}
	addr, detected := a.Engine.HostAddress(c.Settings)
	if detected {
		addr = a.t("{address}（自動偵測）", addr)
	}
	_, version := a.Engine.Caddy.Versions.Active()
	rows := [][]string{
		{a.t("服務"), service.In(a.Lang)},
		{a.t("版本"), mode.In(a.Lang)},
		{a.t("網域"), a.t("{sites}，暫停{paused}個", lang.T("{n}個", len(c.Sites)), paused)},
		{"Caddy", version},
		{a.t("本機位址"), addr},
	}
	if info, err := a.Engine.CertInfo(); err == nil {
		rows = append(rows, []string{a.t("根憑證"), a.t("{name}，{date}到期", info.Name, info.NotAfter.Local().Format("2006/01/02"))})
	}
	term.Table(a.Out, rows, nil)
	a.remindUpdate(ctx)
	return nil
}
