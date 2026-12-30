package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/engine"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/qr"
	"devdomain/internal/term"
	"devdomain/lang"
)

var shareUsage = lang.T("share [<網域或專案> [--for 30m] [--address 位址]|off [網域或專案]]")

func (a *App) share(ctx context.Context, args []string) error {
	var names []string
	var long, address string
	for i := 0; i < len(args); i++ {
		into := map[string]*string{"--for": &long, "--address": &address}[args[i]]
		switch {
		case into == nil && strings.HasPrefix(args[i], "-"):
			return term.Usage(nil)
		case into == nil:
			names = append(names, args[i])
		case i+1 == len(args):
			return term.Usage(nil)
		default:
			i++
			*into = args[i]
		}
	}
	if len(names) == 0 {
		return a.shares(ctx)
	}
	off := names[0] == "off"
	if off {
		names = names[1:]
	}
	keys, err := a.keysOf(ctx, names)
	if err != nil {
		return err
	}
	if off {
		return a.unshare(ctx, keys)
	}
	l, err := a.Engine.Share(ctx, keys, long, address, a.Lang)
	if err != nil {
		return err
	}
	a.say("開始分享{name}，將於 {time} 自動關閉。請使用手機掃描，或開啟以下網址：", l.Host, l.Until.Local().Format("15:04"))
	fmt.Fprintf(a.Out, "%s\n\n", l.URL)
	code, err := qr.Encode(l.URL)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "%s\n", code.Text())
	a.say("手機必須與這台電腦在同一個網路。無法開啟時，請確認防火牆未封鎖 devdomain-host。")
	return nil
}

// keysOf 找出說的是哪個網域或哪個專案。名稱一樣時，自己新增的網域優先，跟打開網址一樣。
func (a *App) keysOf(ctx context.Context, names []string) (keys []string, err error) {
	for _, name := range names {
		if s, err := a.find(name); err == nil {
			keys = append(keys, engine.SiteKey(s.ID))
			continue
		}
		host := a.Engine.Host(a.settingsOrDefault())
		if host == nil {
			return nil, engine.ErrNoShare
		}
		state, err := host.In(a.Lang).State(ctx)
		if err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(state.Containers, func(c registry.Container) bool {
			return c.Domain != "" && (c.Domain == name || c.Domain == name+".localhost")
		}); i >= 0 {
			keys = append(keys, view.ContainerKey+state.Containers[i].Domain)
			continue
		}
		p, err := state.Find(name)
		if err != nil {
			return nil, err
		}
		keys = append(keys, engine.ProjectKey(p.ID))
	}
	return keys, nil
}

func (a *App) shares(ctx context.Context) error {
	host := a.Engine.Host(a.settingsOrDefault())
	if host == nil {
		return engine.ErrNoShare
	}
	host = host.In(a.Lang)
	var now view.Sharing
	if err := host.Call(ctx, http.MethodGet, "share", nil, &now); err != nil {
		return err
	}
	if len(now.Shares) == 0 {
		a.say("目前沒有分享。執行 devdomain share shop 即可用手機預覽。")
		return nil
	}
	rows := [][]string{{a.t("網域"), a.t("到期時間"), a.t("已瀏覽的裝置"), a.t("網址")}}
	for _, x := range now.Shares {
		var l view.Link
		if err := host.Call(ctx, http.MethodGet, "share/"+x.ID, nil, &l); err != nil {
			return err
		}
		rows = append(rows, []string{x.Host, x.Until.Local().Format("15:04"), strconv.Itoa(x.Seen), l.URL})
	}
	term.Table(a.Out, rows, nil)
	return nil
}

func (a *App) unshare(ctx context.Context, keys []string) error {
	host := a.Engine.Host(a.settingsOrDefault())
	if host == nil {
		return engine.ErrNoShare
	}
	if len(keys) == 0 {
		keys = []string{""} // 全部
	}
	for _, key := range keys {
		if err := host.In(a.Lang).Call(ctx, http.MethodDelete, "share?"+url.Values{"of": {key}}.Encode(), nil, nil); err != nil {
			return err
		}
	}
	a.say("已停止分享。")
	return nil
}
