package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"devdomain/internal/term"
	"devdomain/internal/versions"
)

func (a *App) cert(_ context.Context, args []string) error {
	switch {
	case len(args) == 0:
		b, err := a.Engine.RootCert()
		if err != nil {
			return err
		}
		_, err = a.Out.Write(b)
		return err
	case len(args) == 1 && args[0] == "--info":
		info, err := a.Engine.CertInfo()
		if err != nil {
			return err
		}
		term.Table(a.Out, [][]string{
			{"名稱", info.Name},
			{"到期日", info.NotAfter.Local().Format("2006/01/02")},
			{"SHA-1", info.SHA1},
			{"SHA-256", info.SHA256},
		}, nil)
		return nil
	}
	return term.UsageError("")
}

func (a *App) update(ctx context.Context, args []string) error {
	action := "check"
	if len(args) > 1 {
		return term.UsageError("")
	}
	if len(args) == 1 {
		action = args[0]
	}
	v := a.Engine.Versions
	switch action {
	case "check":
		s, err := v.Check(ctx)
		if err != nil {
			return err
		}
		if !s.Newer {
			a.say("Caddy %s 已經是最新的穩定版。", s.Current)
			return nil
		}
		a.say("有新版 Caddy %s，目前是 %s。\n更新內容：%s\n要更新的話，執行 devdomain update apply。", s.Latest, s.Current, s.NotesURL)
		return nil
	case "apply":
		s, err := v.Check(ctx)
		if err != nil {
			return err
		}
		if !s.Newer {
			a.say("Caddy %s 已經是最新的穩定版。", s.Current)
			return nil
		}
		return a.switchTo(ctx, s.Latest)
	case "rollback":
		s := v.Status()
		if s.Previous == "" {
			return errors.New("沒有上一版可以換回去")
		}
		return a.switchTo(ctx, s.Previous)
	case "skip":
		s := v.Status()
		if !s.Newer {
			return errors.New("目前沒有新版可以略過")
		}
		if err := v.Skip(s.Latest); err != nil {
			return err
		}
		a.say("不會再提醒 %s。下一版出來時會再通知。", s.Latest)
		return nil
	}
	return term.UsageError("")
}

func (a *App) switchTo(ctx context.Context, version string) error {
	a.say("正在換成 Caddy %s……", version)
	if err := a.Engine.Update(ctx, version, nil); err != nil {
		return err
	}
	if err := a.waitBack(ctx); err != nil {
		return err
	}
	if !a.Engine.UI {
		return nil
	}
	if _, now := a.Engine.Versions.Active(); now != version {
		return fmt.Errorf("Caddy %s 起不來，已經換回 %s", version, now)
	}
	a.say("現在是 Caddy %s。", version)
	return nil
}

func (a *App) version(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return term.UsageError("")
	}
	_, v := a.Engine.Versions.Active()
	term.Table(a.Out, [][]string{{"DevDomain", a.Version}, {"Caddy", v}}, nil)
	a.remindUpdate(ctx)
	return nil
}

// remindUpdate 有新版時提醒一行。cmd 版沒有背景程式，所以順便在這裡檢查。
func (a *App) remindUpdate(ctx context.Context) {
	s := a.Engine.Versions.Status()
	hours := a.settingsOrDefault().UpdateCheckHours
	if !a.Engine.UI && hours > 0 && time.Since(s.CheckedAt) > time.Duration(hours)*time.Hour {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if fresh, err := a.Engine.Versions.Check(ctx); err == nil { // 查不到就下次再查，不打斷使用者
			s = fresh
		}
	}
	if line := updateLine(s); line != "" {
		a.say("\n%s", line)
	}
}

func updateLine(s versions.Status) string {
	if !s.Newer || s.Skipped {
		return ""
	}
	return fmt.Sprintf("有新版 Caddy %s，目前是 %s。更新：devdomain update apply。不要再提醒：devdomain update skip。", s.Latest, s.Current)
}
