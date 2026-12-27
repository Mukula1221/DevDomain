package caddyfile

import (
	"net"
	"strconv"
	"strings"

	"devdomain/internal/config"
)

// askPath 是 Caddy 簽新憑證之前問「這個網域可以簽嗎」的地方，由 Caddy 自己回答。
const askPath = "/.devdomain/ask"

// renderAuto 把沒有手動設定的網域交給使用者電腦上的 devdomain-host。
// 規則是固定的，專案增加或減少都不用重新載入設定。
//
// 網址要寫 https:// 代表全部，不能寫 https://*.localhost。寫成萬用網域時，
// Caddy 會以為手動新增的 shop.localhost 已經有憑證了，結果連不上。
func renderAuto(w *writer, c config.Config, env Env) {
	w.p("")
	w.p("# 自動接上的專案")
	w.p("https:// {")
	w.p("tls {")
	w.p("on_demand")
	w.p("}")
	w.p("import dd_log")
	if c.Paused {
		w.p("import dd_paused all")
	} else {
		w.p("@dd_check header X-DevDomain-Check *")
		w.p("log_skip @dd_check")
		w.p("encode zstd gzip")
		w.p("reverse_proxy %s {", net.JoinHostPort(env.HostAddr, strconv.Itoa(env.HostPort)))
		w.p("header_up Host {hostport}")
		w.p("stream_close_delay 24h") // 跟手動新增的網域一樣，改設定時不要中斷熱更新
		w.p("transport http {")
		w.p("dial_timeout 3s")
		w.p("}")
		w.p("@dd_page header X-DevDomain-Page *")
		w.p("handle_response @dd_page {")
		// 這裡的標頭名稱要用標準的大小寫，不然 Caddy 找不到
		w.p("vars {")
		w.p("dd_page {rp.header.X-Devdomain-Page}")
		w.p("dd_detail {rp.header.X-Devdomain-Detail}")
		if list := addresses(c, env); list != "" {
			w.p("dd_sites %s", quote(list))
		}
		w.p("}")
		w.p("header X-DevDomain-Page {rp.header.X-Devdomain-Page}")
		renderPage(w, env, "auto", "{rp.status_code}", "DevDomain: {host} 沒有內容（{rp.header.X-Devdomain-Page}）")
		w.p("}")
		w.p("}")
		w.p("handle_errors 502 503 504 {")
		w.p("vars dd_page nohost")
		w.p("header X-DevDomain-Page nohost")
		renderPage(w, env, "auto", "{err.status_code}", "DevDomain: devdomain-host 沒有在跑。執行 devdomain up")
		w.p("}")
	}
	w.p("}")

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

// renderPage 瀏覽器打開時給提示頁，程式呼叫時只給一行文字。
func renderPage(w *writer, env Env, name, status, text string) {
	w.p("header Cache-Control no-store")
	w.p("@dd_html header Accept *text/html*")
	w.p("handle @dd_html {")
	w.p("root * %s", quote(env.PagesDir))
	w.p("rewrite * /%s.html", name)
	w.p("templates")
	w.p("file_server {")
	w.p("status %s", status)
	w.p("}")
	w.p("}")
	w.p("handle {")
	w.p("respond %s %s", quote(text), status)
	w.p("}")
}
