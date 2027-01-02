package caddyfile

import (
	"path"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// phpFiles 是直接指到 .php 的，後面可以再接一段，例如 /index.php/cart。
const phpFiles = "@dd_php path *.php *.php/*"

// renderPHP 把 .php 交給 PHP-FPM，圖片和 CSS 這些檔案直接給。其他的網址由最上層的 index.php 決定。
func renderPHP(w *writer, a config.Action, o config.Options, env Env) {
	if !a.OnComputer() {
		folder := path.Join(env.SitesDir, a.Folder)
		w.p("root * %s", quote(folder))
		w.p("@dd_bare {") // 結尾沒有 / 的話，頁面裡的相對位置會少一層
		w.p("file {path}/index.php")
		w.p("not path */")
		w.p("}")
		w.p("redir @dd_bare {http.request.orig_uri.path}/{http.request.orig_uri.prefixed_query} 307")
		w.p("@dd_try file {")
		w.p("try_files {path} {path}/index.php /index.php")
		w.p("split_path .php")
		w.p("}")
		w.p("rewrite @dd_try {http.matchers.file.relative}")
		w.p(phpFiles)
		w.p("handle @dd_php {")
		renderFPM(w, a, o, folder, env)
		w.p("}")
		w.p("handle {")
		w.p("file_server")
		w.p("}")
		return
	}
	if env.HostPort == 0 {
		renderNoHost(w, env)
		w.p("import dd_notice 502")
		return
	}
	w.p(phpFiles)
	w.p("handle @dd_php {")
	renderFPM(w, a, o, a.Folder, env)
	w.p("}")
	w.p("handle {")
	renderNoHost(w, env)
	w.p("reverse_proxy %s {", env.hostProgram())
	w.p("method GET") // 只是問要由誰回答。不改的話，表單的內容會在這裡就送掉，PHP 收不到
	w.p("header_up Host {hostport}")
	w.p("header_up %s %s", control.ToHeader, quote(control.To{Folder: a.Folder, PHP: true}.String()))
	w.p("header_up %s %s", control.TokenHeader, hostToken)
	w.p("@dd_run header %s *", control.RunHeader)
	w.p("handle_response @dd_run {")
	w.p("rewrite * {rp.header.X-Devdomain-Run}") // 標頭名稱要用標準的大小寫，不然 Caddy 找不到
	renderFPM(w, a, o, a.Folder, env)
	w.p("}")
	w.p("import dd_from_host")
	w.p("}")
	w.p("}")
}

// renderFPM 用 FastCGI 跟 PHP-FPM 說話。folder 是網站的資料夾，PHP-FPM 在 container 裡時看到的位置不一樣。
func renderFPM(w *writer, a config.Action, o config.Options, folder string, env Env) {
	upstreams, labels := []string{}, []string{}
	targets, _, _, _ := env.targets(a, o)
	for _, t := range targets {
		upstreams, labels = append(upstreams, t.addr), append(labels, t.host)
	}
	renderSilent(w, a, o, labels, env)
	root := folder
	if a.PHPRoot != "" {
		root = a.PHPRoot
	}
	windows := strings.Contains(root, `\`)
	if windows {
		root = strings.ReplaceAll(root, `\`, "/")
		w.p("map {http.request.uri.path} {dd_script} {")
		w.p(`~(?i)^(.+?\.php)(/.*)?$ ${1}`)
		w.p("}")
	}
	if env.inner { // 內層的連線來自中間層，看不出瀏覽器用的是不是 https
		w.p("map {http.request.header.X-Forwarded-Proto} {dd_https} {")
		w.p("https on")
		w.p("default off")
		w.p("}")
	}
	w.p("reverse_proxy %s {", strings.Join(upstreams, " "))
	if o.HostHeader == config.HostCustom {
		w.p("header_up Host %s", quote(o.HostHeaderValue))
	}
	switch {
	case len(upstreams) > 1:
		renderBalance(w, a, o, env)
	case o.WaitFor != "":
		renderWait(w, o)
	}
	w.p("transport fastcgi {")
	w.p("split .php")
	if windows { // Caddy 在 Linux 上，不認得 Windows 的完整位置，會自己在前面多加一段
		w.p("env DOCUMENT_ROOT %s", quote(root))
		w.p("env SCRIPT_FILENAME %s", quote(root+"{dd_script}"))
	} else {
		w.p("root %s", quote(root))
	}
	if env.inner {
		w.p("env HTTPS {dd_https}")
		w.p("env REMOTE_ADDR {client_ip}")
	}
	if o.DialTimeout != "" {
		w.p("dial_timeout %s", o.DialTimeout)
	}
	if o.ResponseTimeout != "" {
		w.p("read_timeout %s", o.ResponseTimeout)
	}
	w.p("capture_stderr") // PHP-FPM 有把錯誤送過來的話，寫進 Caddy 的訊息
	w.p("}")
	if env.inner {
		renderUp(w)
	}
	w.p("}")
}

// renderSilent 先寫好目標沒有回應時，提示頁要說什麼。
func renderSilent(w *writer, a config.Action, o config.Options, labels []string, env Env) {
	silent := lang.T("{targets}沒有回應", lang.Join(labels))
	if len(labels) > 1 {
		silent = lang.T("{targets}都沒有回應", lang.Join(labels)) // 少了「都」，看起來像只有最後一個
	}
	page := "unreachable"
	if broken(a, o) {
		page, silent = "broken", lang.T("{targets}都沒有回應，或傳回錯誤的狀態碼", lang.Join(labels))
	}
	detail := ""
	if page == "broken" {
		detail = o.FailStatus
	}
	renderPage(w, page, detail, labels, silent, env)
}

// renderPage 先寫好連不到時要顯示哪一種提示頁。
func renderPage(w *writer, page, detail string, labels []string, text *lang.Text, env Env) {
	w.p("vars {")
	w.p("dd_page %s", page)
	if detail != "" {
		w.p("dd_detail %s", quote(detail))
	}
	w.p("dd_target %s", quote(strings.Join(labels, "、"))) // i18n-ignore 提示頁會換成那個語言的
	w.p("dd_text %s", quote(text.In(env.Lang)))
	w.p("}")
}
