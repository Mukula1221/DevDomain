package engine

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/moving"
	"devdomain/internal/moving/nginx"
	"devdomain/lang"
)

var nginxRE = regexp.MustCompile(`(?m)^\s*((server_name|proxy_pass|listen)\s[^\n]*;|(server|http|events|upstream\s+\S+)\s*\{\s*$)`)

// ReadForeign 看 nginx 或 Caddy 的設定檔裡有哪些網域，不會加進來。from 空白是自己判斷，file 是檔名。
func (e *Engine) ReadForeign(ctx context.Context, from, file, text string) (plan moving.Plan, err error) {
	c, err := e.Store.Load()
	if err != nil {
		return plan, err
	}
	text = strings.ToValidUTF8(text, "\ufffd") // 註解可能是 Big5 寫的
	names := moving.NewNamer(file, func(d string) bool { return c.SiteIndex(d) >= 0 })
	if from == "" {
		from = moving.FromCaddy
		if nginx.Looks(text) || nginxRE.MatchString(text) { // 少了一個 ; 的也算，才說得出是哪一行
			from = moving.FromNginx
		}
	}
	switch from {
	case moving.FromNginx:
		plan, err = nginx.Read(text, names)
	case moving.FromCaddy:
		plan, err = e.Caddy.ReadCaddyfile(ctx, text, names)
	default:
		return plan, lang.T("「{what}」不是可以選的值", from)
	}
	if err != nil {
		return plan, err
	}
	for i := range plan.Sites {
		e.judge(c, &plan.Sites[i])
	}
	return plan, nil
}

// judge 看加不加得進來：已經有了、要先暫停，或有地方不能用。
func (e *Engine) judge(now config.Config, f *moving.Found) {
	next := now.Clone()
	f.Site.ID = config.NewID() // 有編號才分得出是網域的問題，還是整體設定的
	next.Sites, next.Forwards = []config.Site{f.Site}, nil
	f.Waits = len(next.Refill(now)) > 0
	f.Wrong = slices.DeleteFunc(config.Validate(next, e.ports()), func(p config.Problem) bool { return p.Site != f.Site.ID })
	if b, err := json.Marshal(f.Site); err != nil || moving.ReadsInside(string(b)) {
		f.Wrong = append(f.Wrong, config.NewProblem(f.Site.ID, "options.custom", lang.T("裡面有變數，換不過來")))
	}
	f.Site = next.Sites[0]
	f.Site.ID, f.Site.Paused = "", false // 要不要暫停，加進來的時候才決定
	f.Taken = []string{}
	for _, d := range f.Site.Domains {
		if now.SiteIndex(d) >= 0 {
			f.Taken = append(f.Taken, d)
		}
	}
}
