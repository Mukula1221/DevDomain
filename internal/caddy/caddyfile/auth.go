package caddyfile

import (
	"strings"

	"devdomain/internal/config"
	"devdomain/lang"
)

// renderAuth 打開之前先問登入服務。要寫在 route 的最前面，沒有放行的，連使用者自己寫的指令都到不了。
func renderAuth(w *writer, o config.Options, env Env) {
	if o.AuthURL == "" {
		return
	}
	service, ask, err := o.AuthService()
	if err != nil {
		w.p("respond 503") // Validate 已經擋掉了，走不到這裡。真的走到時不能放行
		return
	}
	from, to := o.AuthNames()
	for _, name := range to {
		// 瀏覽器自己帶的要先拿掉，不用問的路徑也一樣，不然誰都能假裝成別的使用者。
		// 很多後端會把 Remote_User 也當成 Remote-User
		w.p("request_header -%s", name)
		if other := strings.ReplaceAll(name, "-", "_"); other != name {
			w.p("request_header -%s", other)
		}
	}
	directive := "forward_auth"
	if len(o.AuthSkip) > 0 {
		skip := make([]string, len(o.AuthSkip))
		for i, p := range o.AuthSkip {
			skip[i] = quote(p)
		}
		w.p("@dd_ask not path %s", strings.Join(skip, " "))
		directive += " @dd_ask"
	}
	say := func(target string) *lang.Text { return lang.T("登入服務{target}沒有回應", target) }
	renderConnect(w, directive, service, config.DefaultOptions(), env, say, func() {
		w.p("uri %s", quote(ask))
		if len(from) > 0 {
			w.p("copy_headers %s", strings.Join(o.AuthHeaders, " "))
		}
		if o.AuthSignIn != "" {
			w.p("@dd_signin status 401")
			w.p("handle_response @dd_signin {")
			// 一定要寫 *。沒有寫的話，Caddy 會把 / 開頭的網址當成「哪些路徑才要轉」，其他的就直接放行
			w.p("redir * %s 302", quote(strings.ReplaceAll(o.AuthSignIn, config.ReturnTo, "{scheme}%3A%2F%2F{hostport}{http.request.uri_escaped}")))
			w.p("}")
		}
	})
}
