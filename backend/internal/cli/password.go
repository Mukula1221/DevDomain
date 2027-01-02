package cli

import (
	"context"
	"fmt"

	"devdomain/internal/events"
	"devdomain/internal/login"
	"devdomain/internal/term"
	"devdomain/lang"
)

var passwordUsage = lang.T("password [off|token]")

// password 重設管理畫面的密碼。能執行指令的人本來就拿得到全部的資料，所以不用先輸入舊的。
// 新的密碼是隨機的，不讓使用者打在指令裡，不然會留在終端機的紀錄。
func (a *App) password(ctx context.Context, args []string) error {
	if len(args) > 1 {
		return term.Usage(nil)
	}
	if !a.Engine.UI {
		return lang.T("cmd 版沒有管理畫面，不需設定密碼")
	}
	note := func(say *lang.Text) { a.Engine.Note(ctx, events.Event{Kind: events.Settings, Say: say}) }
	l := a.Engine.Login
	switch {
	case len(args) == 0:
		plain := login.Generate()
		if err := l.Set(plain); err != nil {
			return err
		}
		note(lang.T("設定管理畫面的密碼"))
		a.say("管理畫面的新密碼：")
		fmt.Fprintf(a.Out, "\n  %s\n\n", plain)
		a.say("所有使用者需重新登入。登入後可在「設定」的「密碼」變更密碼。")
	case args[0] == "off":
		if err := l.Off(); err != nil {
			return err
		}
		note(lang.T("移除管理畫面的密碼"))
		a.say("已移除密碼，開啟管理畫面不需登入。")
	case args[0] == "token":
		if on, err := l.On(); err != nil {
			return err
		} else if !on {
			return lang.T("尚未設定密碼，程式不需提供 token")
		}
		token, err := l.NewToken()
		if err != nil {
			return err
		}
		note(lang.T("產生程式用的 token，舊的 token 失效"))
		a.say("AI 工具和 Prometheus 用的 token，僅顯示這一次：")
		fmt.Fprintf(a.Out, "\n  %s\n\n", token)
		a.say("請放在 Authorization 標頭：{example}", "Authorization: Bearer <token>")
	default:
		return term.Usage(nil)
	}
	return nil
}
