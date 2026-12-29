package host

import (
	"errors"

	"devdomain/internal/host/registry"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// advise 補上 AI 可以照著打的指令。不能請 AI「照平常的方式開」：AI 工具常用系統管理員身分在跑，
// 一般身分的 devdomain-host 看不到那種程式在哪個資料夾，開了也認不出是哪個專案。
func (a *agent) advise(err error) error {
	var unlisted registry.Unlisted
	var fixable *reply.Error
	run := a.o.Command() + " run"
	how := lang.T("在伺服器的資料夾執行 {run} 加上平常的啟動指令，例如 {example}。", run, run+" npm run dev")
	switch {
	case errors.As(err, &unlisted):
		return lang.T("{why}。{how}開過一次就會記住，之後可以用 start_server。", err, how)
	case errors.As(err, &fixable) && fixable.Code == registry.NoCommand:
		return lang.T("DevDomain {why}。{how}使用者在 DevDomain 到這個專案的「設定」填好啟動指令之後，就能用 start_server。", err, how)
	case errors.As(err, &fixable) && fixable.Code == registry.NothingToStart:
		return lang.T("{why}。用 server 指定要啟動哪一個。", err)
	}
	return err
}
