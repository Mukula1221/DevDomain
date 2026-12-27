// Package caddyfile 把 DevDomain 的設定轉成 Caddy 看得懂的 Caddyfile。
package caddyfile

import (
	"cmp"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
)

// Env 是跟執行環境有關的值，不屬於使用者的設定。
type Env struct {
	HostAddr    string // 從 container 連回使用者電腦的位址
	ListenHint  string // 建議開發 server 監聽的位址，顯示在提示頁
	HTTPPort    int
	HTTPSPort   int
	UIPort      int
	UI          bool // 有沒有管理畫面
	LogDir      string
	PagesDir    string
	SitesDir    string
	AdminSocket string
	HostPort    int // devdomain-host 開在哪個 port，0 代表沒有自動接上的功能
}

// Origin 記錄 Caddyfile 某一行是使用者在哪裡寫的，Caddy 報錯時才指得出位置。
type Origin struct {
	Site  string // 網域的 ID，空白代表整體設定
	Field string
	Line  int
}

type Output struct {
	Text    string
	Origins map[int]Origin
}

// TrustPath 是檢查瀏覽器有沒有信任憑證用的網址路徑。
const TrustPath = "/.devdomain/trust"

type writer struct {
	b       strings.Builder
	depth   int
	line    int
	origins map[int]Origin
}

func (w *writer) p(format string, args ...any) {
	text := format
	if len(args) > 0 {
		text = fmt.Sprintf(format, args...)
	}
	if text == "}" {
		w.depth--
	}
	if text != "" {
		w.b.WriteString(strings.Repeat("\t", w.depth))
	}
	w.b.WriteString(text)
	w.b.WriteString("\n")
	w.line += 1 + strings.Count(text, "\n")
	if strings.HasSuffix(text, "{") {
		w.depth++
	}
}

// custom 原封不動寫入使用者的內容，並記住每一行的出處。
func (w *writer) custom(lines []sourceLine, site, field string) {
	for _, l := range lines {
		w.b.WriteString(strings.Repeat("\t", w.depth))
		w.b.WriteString(l.text)
		w.b.WriteString("\n")
		w.line++
		w.origins[w.line] = Origin{Site: site, Field: field, Line: l.number}
	}
}

func Render(c config.Config, env Env) Output {
	w := &writer{origins: map[int]Origin{}}
	w.p("# 這份檔案由 DevDomain 產生。直接改會在下次儲存時被蓋掉。")
	renderGlobal(w, c.Settings, env)
	renderSnippets(w, c.Settings, env)
	renderBuiltin(w, env)
	for _, s := range c.Sites {
		renderSite(w, s, c.Paused, env)
	}
	if env.HostPort > 0 {
		renderAuto(w, c.Paused, env)
	}
	if c.Settings.ExtraCaddyfile != "" {
		w.p("")
		w.p("# 自訂 Caddyfile")
		w.custom(split(c.Settings.ExtraCaddyfile), "", "settings.extraCaddyfile")
	}
	return Output{Text: w.b.String(), Origins: w.origins}
}

// RenderSite 只產生一筆網域的內容，給編輯畫面預覽。
func RenderSite(s config.Site, allPaused bool, env Env) string {
	w := &writer{origins: map[int]Origin{}}
	renderSite(w, s, allPaused, env)
	return strings.TrimSpace(w.b.String()) + "\n"
}

func renderGlobal(w *writer, s config.Settings, env Env) {
	w.p("{")
	w.p("admin unix/%s", env.AdminSocket)
	w.p("persist_config off")
	w.p("skip_install_trust")
	w.p("http_port %d", env.HTTPPort)
	w.p("https_port %d", env.HTTPSPort)
	if env.HTTPSPort != 443 {
		// Caddy 自動轉址時會把 port 省略，瀏覽器會連到錯的地方，所以改成自己轉。
		w.p("auto_https disable_redirects")
	}
	if s.GracePeriod != "" {
		w.p("grace_period %s", s.GracePeriod)
	}
	if env.HostPort > 0 {
		w.p("on_demand_tls {")
		w.p("ask http://127.0.0.1:%d%s", env.HTTPPort, askPath)
		w.p("}")
	}
	w.p("cert_issuer internal {")
	w.p("lifetime %s", s.CertLifetime)
	w.p("}")
	w.p("pki {")
	w.p("ca local {")
	w.p("name %s", quote(s.CAName))
	w.p("intermediate_lifetime %s", s.IntermediateLifetime)
	w.p("}")
	w.p("}")

	w.p("log default {")
	w.p("output stderr")
	w.p("format console {")
	w.p("level_format upper") // 預設會加顏色碼，在 docker logs 裡會變成亂碼
	w.p("}")
	w.p("level %s", s.LogLevel)
	w.p("}")
	w.p("log dd_runtime {")
	renderLogFile(w, s, env.LogDir+"/caddy.log")
	w.p("format json")
	w.p("level %s", s.LogLevel)
	w.p("exclude http.log.access admin.api") // admin.api 是 DevDomain 自己在控制 Caddy，使用者不用看
	w.p("}")

	w.p("servers {")
	w.p("protocols %s", strings.Join(s.Protocols, " "))
	timeouts := [][2]string{{"read_header", s.ReadHeaderTimeout}, {"read_body", s.ReadBodyTimeout}, {"write", s.WriteTimeout}, {"idle", s.IdleTimeout}}
	if slices.ContainsFunc(timeouts, func(t [2]string) bool { return t[1] != "" }) {
		w.p("timeouts {")
		for _, t := range timeouts {
			if t[1] != "" {
				w.p("%s %s", t[0], t[1])
			}
		}
		w.p("}")
	}
	if s.MaxHeaderSize != "" {
		w.p("max_header_size %s", s.MaxHeaderSize)
	}
	w.p("}")
	if s.GlobalOptions != "" {
		w.custom(split(s.GlobalOptions), "", "settings.globalOptions")
	}
	w.p("}")
}

func renderLogFile(w *writer, s config.Settings, file string) {
	w.p("output file %s {", quote(file))
	w.p("roll_size %s", s.LogMaxSize)
	w.p("roll_keep %d", s.LogKeep)
	w.p("}")
}

func renderSnippets(w *writer, s config.Settings, env Env) {
	w.p("")
	w.p("(dd_log) {")
	w.p("log {")
	renderLogFile(w, s, env.LogDir+"/access.log")
	// 標頭裡可能有登入用的 cookie 和 token，不寫進記錄檔。
	w.p("format filter {")
	w.p("wrap json")
	w.p("fields {")
	w.p("request>headers delete")
	w.p("request>tls delete")
	w.p("resp_headers delete")
	w.p("}")
	w.p("}")
	w.p("}")
	w.p("}")

	w.p("")
	w.p("(dd_unreachable) {")
	// 提示頁會一直檢查 server 開了沒，這種請求不寫進連線記錄。
	w.p("@dd_check header X-DevDomain-Check *")
	w.p("log_skip @dd_check")
	w.p("handle_errors 502 503 504 {")
	w.p("vars dd_listen %s", quote(env.ListenHint))
	renderPage(w, env, "unreachable", "{err.status_code}", "DevDomain: {vars.dd_target} 沒有回應")
	w.p("}")
	w.p("}")
	w.p("")
	w.p("(dd_paused) {")
	w.p("@dd_check header X-DevDomain-Check *")
	w.p("log_skip @dd_check")
	w.p("vars dd_scope {args[0]}")
	renderPage(w, env, "paused", "503", "DevDomain: {host} 暫停中")
	w.p("}")
}

func renderBuiltin(w *writer, env Env) {
	w.p("")
	w.p("# 管理畫面和憑證檢查")
	w.p("https://%s {", config.ReservedDomain)
	w.p("handle %s {", TrustPath)
	w.p("header Access-Control-Allow-Origin *")
	w.p("header Cache-Control no-store")
	w.p("respond 204")
	w.p("}")
	w.p("handle {")
	if env.UI {
		w.p("reverse_proxy 127.0.0.1:%d", env.UIPort)
	} else {
		w.p("respond %s 404", quote("cmd 版沒有管理畫面。執行 devdomain help 看可以用的指令。"))
	}
	w.p("}")
	w.p("}")
	if env.HTTPSPort != 443 {
		renderRedirect(w, []string{config.ReservedDomain}, env)
	}
}

func renderRedirect(w *writer, domains []string, env Env) {
	w.p("%s {", strings.Join(prefixed("http://", domains), ", "))
	w.p("redir https://{host}:%d{uri} 308", env.HTTPSPort)
	w.p("}")
}

func prefixed(prefix string, in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = prefix + s
	}
	return out
}

func renderSite(w *writer, s config.Site, allPaused bool, env Env) {
	if len(s.Domains) == 0 {
		return
	}
	w.p("")
	w.p("# %s", strings.Join(strings.Fields(s.Title()), " "))
	switch s.Options.HTTPS {
	case config.HTTPSOff:
		renderBlock(w, s, "http://", allPaused, env)
	case config.HTTPSBoth:
		// 要分成兩個區塊。http 的區塊裡出現 TLS 設定，Caddy 會整份不接受。
		renderBlock(w, s, "http://", allPaused, env)
		renderBlock(w, s, "https://", allPaused, env)
	default:
		renderBlock(w, s, "https://", allPaused, env)
		if env.HTTPSPort != 443 {
			renderRedirect(w, s.Domains, env)
		}
	}
}

func renderBlock(w *writer, s config.Site, scheme string, allPaused bool, env Env) {
	w.p("%s {", strings.Join(prefixed(scheme, s.Domains), ", "))
	defer w.p("}")

	secure := scheme == "https://"
	tls, siteLevel, inRoute := partition(split(s.Options.Custom))
	if s.Options.AccessLog {
		w.p("import dd_log")
	}
	if s.Options.MinTLS != "" && secure {
		w.p("tls {")
		w.p("protocols %s", s.Options.MinTLS)
		w.p("}")
	}

	if allPaused || s.Paused {
		scope := "site"
		if allPaused {
			scope = "all"
		}
		w.p("import dd_paused %s", scope)
		return
	}

	renderOptions(w, s.Options)
	// 只開 http 時照樣寫進去，讓 Caddy 告訴使用者這一行不能用。
	if secure || s.Options.HTTPS == config.HTTPSOff {
		w.custom(tls, s.ID, "options.custom")
	}
	w.custom(siteLevel, s.ID, "options.custom")

	// route 裡面照寫的順序處理：自訂指令先，再來是路徑規則，最後是整個網域。
	w.p("route {")
	w.custom(inRoute, s.ID, "options.custom")
	rules := slices.Clone(s.Rules)
	slices.SortStableFunc(rules, func(a, b config.Rule) int { return cmp.Compare(len(b.Path), len(a.Path)) })
	for i, r := range rules {
		w.p("@dd_rule%d path %s %s", i+1, quote(r.Path), quote(r.Path+"/*"))
		w.p("handle @dd_rule%d {", i+1)
		if r.StripPrefix {
			w.p("uri strip_prefix %s", quote(r.Path))
		}
		renderAction(w, r.Action, s.Options, env)
		w.p("}")
	}
	w.p("handle {")
	renderAction(w, s.Action, s.Options, env)
	w.p("}")
	w.p("}")

	if s.Type == config.TypeProxy || slices.ContainsFunc(s.Rules, func(r config.Rule) bool { return r.Type == config.TypeProxy }) {
		w.p("import dd_unreachable")
	}
}

func renderOptions(w *writer, o config.Options) {
	if o.CORS {
		renderCORS(w, o.CORSOrigins)
	}
	if o.Username != "" {
		if o.CORS {
			// 瀏覽器送跨網域的事前詢問時不會帶帳密，擋下來的話正式的請求也送不出去。
			w.p("@dd_auth not {")
			w.p("method OPTIONS")
			w.p("header Access-Control-Request-Method *")
			w.p("}")
			w.p("basic_auth @dd_auth {")
		} else {
			w.p("basic_auth {")
		}
		w.p("%s %s", quote(o.Username), quote(o.PasswordHash))
		w.p("}")
	}
	if o.MaxBody != "" {
		w.p("request_body {")
		w.p("max_size %s", o.MaxBody)
		w.p("}")
	}
	if o.Compress {
		w.p("encode zstd gzip")
	}
	for _, h := range o.RequestHeaders {
		w.p("request_header %s", headerArgs(h))
	}
	if len(o.ResponseHeaders) > 0 {
		w.p("header {")
		for _, h := range o.ResponseHeaders {
			w.p("%s", headerArgs(h))
		}
		w.p("defer") // 等目標回應之後才改，才蓋得過目標自己送的標頭
		w.p("}")
	}
}

func headerArgs(h config.HeaderRule) string {
	switch h.Op {
	case "remove":
		return "-" + h.Name
	case "add":
		return "+" + h.Name + " " + quote(h.Value)
	default:
		return h.Name + " " + quote(h.Value)
	}
}

func renderCORS(w *writer, origins []string) {
	match := "header Origin *"
	if len(origins) > 0 {
		escaped := make([]string, len(origins))
		for i, o := range origins {
			escaped[i] = regexp.QuoteMeta(o)
		}
		match = "header_regexp Origin " + quote("^("+strings.Join(escaped, "|")+")$")
	}
	w.p("@dd_cors %s", match)
	w.p("header @dd_cors {")
	w.p("Access-Control-Allow-Origin {header.Origin}")
	w.p("Access-Control-Allow-Credentials true")
	w.p("+Vary Origin")
	w.p("defer")
	w.p("}")
	w.p("@dd_preflight {")
	w.p("method OPTIONS")
	w.p("header Access-Control-Request-Method *")
	w.p("%s", match)
	w.p("}")
	w.p("handle @dd_preflight {")
	w.p("header Access-Control-Allow-Methods %s", quote("GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS"))
	w.p("header Access-Control-Allow-Headers {header.Access-Control-Request-Headers}")
	w.p("header Access-Control-Max-Age 600")
	w.p("respond 204")
	w.p("}")
}

func renderAction(w *writer, a config.Action, o config.Options, env Env) {
	switch a.Type {
	case config.TypeFiles:
		root := env.SitesDir
		if a.Folder != "" {
			root += "/" + a.Folder
		}
		w.p("root * %s", quote(root))
		if a.SPA {
			w.p("try_files {path} /index.html")
		}
		if a.Browse {
			w.p("file_server browse")
		} else {
			w.p("file_server")
		}
	case config.TypeRedirect:
		to := a.RedirectTo
		if a.KeepPath {
			to = strings.TrimSuffix(to, "/") + "{uri}"
		}
		w.p("redir * %s %d", quote(to), a.RedirectCode)
	case config.TypeRespond:
		w.p("header Content-Type %s", quote(a.ContentType))
		w.p("respond %s %d", quote(a.Body), a.Status)
	default:
		renderProxy(w, a, o, env)
	}
}

func renderProxy(w *writer, a config.Action, o config.Options, env Env) {
	upstreams, labels := []string{}, []string{}
	allLocal, public := true, false
	for _, raw := range a.Targets {
		t, err := config.ParseTarget(raw)
		if err != nil {
			continue // Validate 已經擋掉了，走不到這裡
		}
		labels = append(labels, t.String())
		if t.Local {
			t.Host = env.HostAddr
		} else {
			allLocal = false
			public = public || isPublicName(t.Host)
		}
		upstreams = append(upstreams, a.Scheme+"://"+net.JoinHostPort(t.Host, strconv.Itoa(t.Port)))
	}
	w.p("vars dd_target %s", quote(strings.Join(labels, ", ")))
	w.p("reverse_proxy %s {", strings.Join(upstreams, " "))

	host := o.HostHeader
	if host == config.HostAuto {
		if host = config.HostKeep; public {
			host = config.HostTarget
		}
	}
	switch {
	case host == config.HostCustom:
		w.p("header_up Host %s", quote(o.HostHeaderValue))
	case host == config.HostTarget && allLocal:
		// 開發 server 認得的是 localhost，不是 container 看到的位址。
		w.p("header_up Host localhost:{http.reverse_proxy.upstream.port}")
	case host == config.HostTarget:
		w.p("header_up Host {upstream_hostport}")
	default:
		// 目標是 https 時 Caddy 會自動把 Host 改成目標位址，所以要明確寫出來。
		w.p("header_up Host {hostport}")
	}

	if len(upstreams) > 1 {
		w.p("lb_policy %s", o.Balance)
		w.p("lb_try_duration 2s")
		w.p("fail_duration 5s")
	}
	if o.StreamCloseDelay != "" {
		w.p("stream_close_delay %s", o.StreamCloseDelay)
	}

	verify := o.VerifyTarget == config.VerifyOn || (o.VerifyTarget == config.VerifyAuto && public)
	skipVerify := a.Scheme == "https" && !verify
	if o.DialTimeout != "" || o.ResponseTimeout != "" || skipVerify {
		w.p("transport http {")
		if o.DialTimeout != "" {
			w.p("dial_timeout %s", o.DialTimeout)
		}
		if o.ResponseTimeout != "" {
			w.p("response_header_timeout %s", o.ResponseTimeout)
		}
		if skipVerify {
			w.p("tls_insecure_skip_verify")
			if allLocal {
				w.p("tls_server_name localhost")
			}
		}
		w.p("}")
	}
	w.p("}")
}

// isPublicName 判斷是不是外部的正式網域。container 名稱和 IP 不算。
func isPublicName(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	return strings.Contains(host, ".")
}
