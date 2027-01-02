package caddyfile

import (
	"slices"
	"strings"

	"devdomain/internal/config"
)

// askPath 是 Caddy 簽新憑證之前問「這個網域可以簽嗎」的地方，由 Caddy 自己回答。
const askPath = "/.devdomain/ask"

// renderAuto 把沒有手動設定的網域交給使用者電腦上的 devdomain-host。
// 規則是固定的，專案增加或減少都不用重新載入設定。
//
// 網址要寫 https:// 代表全部，不能寫 https://*.localhost。寫成萬用網域時，
// Caddy 會以為自己新增的 shop.localhost 已經有憑證了，結果連不上。
func renderAuto(w *writer, c config.Config, env Env) {
	watched := env.autoHosts(c, env.WatchedHosts)
	w.p("")
	w.p("# %s", env.say("自動偵測的專案"))
	w.p("https:// {")
	w.p("tls {")
	w.p("on_demand")
	w.p("}")
	w.p("import dd_bench")
	w.p("import dd_log")
	if c.Paused {
		w.p("import dd_paused all")
	} else {
		w.p("encode zstd gzip")
		w.p("route {")
		if len(watched) > 0 {
			w.p("@dd_watched host %s", strings.Join(watched, " "))
			w.p("handle @dd_watched {")
			renderToFilter(w, AutoSite, config.DefaultOptions(), false, env)
			w.p("}")
			w.p("handle {")
			renderAutoProxy(w, c, env)
			w.p("}")
		} else {
			renderAutoProxy(w, c, env)
		}
		w.p("}")
		w.p("import dd_errors %s", errorCodes(config.Site{}))
	}
	w.p("}")
	if inside := env.autoHosts(c, slices.Concat(env.WatchedHosts, env.KeptHosts)); len(inside) > 0 {
		inner := env
		inner.inner = true
		w.p("%s {", strings.Join(prefixed("http://", inside), ", "))
		w.p("bind unix/%s", env.InnerSocket)
		w.p("route {")
		renderAutoProxy(w, c, inner)
		w.p("}")
		w.p("import %s %s", inner.errors(), errorCodes(config.Site{}))
		w.p("}")
	}

	w.p("http:// {")
	w.p("handle %s {", askPath)
	w.p("@dd_local vars_regexp {query.domain} %s", quote(`^([a-z0-9-]+\.){0,2}localhost$`))
	w.p("respond @dd_local 200")
	w.p("respond 403")
	w.p("}")
	w.p("handle {")
	if env.HTTPSPort == 443 {
		w.p("redir https://{host}{uri} 308")
	} else {
		w.p("redir https://{host}:%d{uri} 308", env.HTTPSPort)
	}
	w.p("}")
	w.p("}")
}

func renderAutoProxy(w *writer, c config.Config, env Env) {
	if list := addresses(c, env); list != "" {
		w.p("vars dd_sites %s", quote(list))
	}
	renderNoHost(w, env)
	w.p("reverse_proxy %s {", env.hostProgram())
	w.p("header_up Host {hostport}")
	o := config.DefaultOptions()
	renderTransport(w, config.Options{DialTimeout: o.DialTimeout, StreamCloseDelay: o.StreamCloseDelay}, transport{}) // 跟自己新增的網域一樣，改設定時不要中斷熱更新
	w.p("import dd_from_host")
	w.p("}")
}

// addresses 是自己新增的網域的網址，用空白隔開。暫停的和萬用網域打不開，不列。
func addresses(c config.Config, env Env) string {
	var out []string
	for _, s := range c.Sites {
		for _, d := range s.Domains {
			if !s.Paused && !strings.HasPrefix(d, "*") {
				out = append(out, s.URL(d, config.Ports{HTTP: env.HTTPPort, HTTPS: env.HTTPSPort}))
			}
		}
	}
	return strings.Join(out, " ")
}
