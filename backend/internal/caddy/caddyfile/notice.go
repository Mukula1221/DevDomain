package caddyfile

import (
	"net/http"

	"devdomain/internal/host/control"
)

// renderNotices 是沒有內容可以看的時候要顯示的提示頁，每個網域共用。
//
// dd_page 是哪一種提示，pages/notice.html 照著寫不同的說明。dd_text 是給程式看的一行文字。
func renderNotices(w *writer, env Env) {
	w.p("")
	w.p("(dd_notice) {")
	w.p("header Cache-Control no-store")
	w.p("header X-DevDomain-Page {vars.dd_page}") // 提示頁用這個標頭分辨恢復了沒
	w.p("@dd_html header Accept *text/html*")
	w.p("handle @dd_html {")
	if env.Chosen != "" {
		w.p("vars dd_lang %s", env.Chosen)
	} else if env.Lang != "" {
		w.p("vars dd_own %s", env.Lang) // 對方沒有說要用哪一種語言時用的
	}
	w.p("root * %s", quote(env.PagesDir))
	w.p("rewrite * /notice.html")
	w.p("templates")
	w.p("file_server {")
	w.p("status {args[0]}")
	w.p("}")
	w.p("}")
	w.p("handle {")
	w.p("respond %s {args[0]}", quote("DevDomain: {vars.dd_text}"))
	w.p("}")
	w.p("}")

	renderErrorPages(w, env)

	w.p("")
	w.p("(dd_paused) {")
	renderQuietCheck(w)
	w.p("vars {")
	w.p("dd_page paused")
	w.p("dd_scope {args[0]}")
	w.p("dd_text %s", quote(env.say("{name}已暫停", "{host}")))
	w.p("}")
	w.p("import dd_notice 503")
	w.p("}")

	if env.HostPort == 0 {
		return
	}
	w.p("")
	w.p("(dd_from_host) {")
	w.p("@dd_page header X-DevDomain-Page *")
	w.p("handle_response @dd_page {")
	w.p("@dd_browser header Accept *text/html*")
	w.p("handle @dd_browser {")
	w.p("vars {")
	// 這裡的標頭名稱要用標準的大小寫，不然 Caddy 找不到
	w.p("dd_page {rp.header.X-Devdomain-Page}")
	w.p("dd_detail {rp.header.X-Devdomain-Detail}")
	w.p("}")
	w.p("header %s {rp.header.%s}", control.ServedHeader, http.CanonicalHeaderKey(control.ServedHeader))
	w.p("import dd_notice {rp.status_code}")
	w.p("}")
	w.p("handle {")
	w.p("copy_response") // 給程式看的那一行，devdomain-host 已經寫好原因了
	w.p("}")
	w.p("}")
	w.p("}")
}

// errors 是出錯時換成提示頁的那一段叫什麼。
func (e Env) errors() string {
	if e.inner {
		return "dd_errors_inner"
	}
	return "dd_errors"
}

func renderErrorPages(w *writer, env Env) {
	w.p("")
	w.p("(%s) {", env.errors())
	renderQuietCheck(w)
	w.p("handle_errors {args[:]} {")
	if env.inner {
		w.p("header %s {http.reverse_proxy.upstream.hostport}", UpHeader)
	}
	w.p("import dd_why")
	if env.HostPort == 0 {
		w.p("vars dd_listen %s", quote(env.ListenHint)) // 沒有 devdomain-host 幫忙連，server 要開在這個位址
	}
	w.p("import dd_notice {err.status_code}")
	w.p("}")
	w.p("}")
}

// renderQuietCheck 提示頁會一直檢查 server 開了沒，這種請求不寫進連線記錄。
func renderQuietCheck(w *writer) {
	w.p("@dd_check header X-DevDomain-Check *")
	w.p("log_skip @dd_check")
}
