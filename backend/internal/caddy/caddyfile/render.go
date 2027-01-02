// Package caddyfile 把 DevDomain 的設定轉成 Caddy 看得懂的 Caddyfile。
package caddyfile

import (
	"cmp"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/lang"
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
	HostPort    int       // devdomain-host 開在哪個 port，0 代表沒有自動偵測的功能
	RelayDir    string    // 替每個目標開的 socket 放在哪裡。空白是沒有人開，例如 cmd 版
	site        string    // 正在寫哪一筆網域
	Lang        lang.Code // 註解和給程式看的一行文字用哪一種語言
	Chosen      lang.Code // 使用者選的，提示頁一律用這一種。空白是跟著瀏覽器

	FilterSocket string   // 中間層收請求的 socket。空白是沒有中間層，例如 cmd 版
	InnerSocket  string   // 中間層做完，交回內層的 socket
	Watched      []string // 正在記錄完整內容的網域，用編號找
	WatchedHosts []string // 正在記的，專案自動的網域
	Kept         []string // 剛剛才不用經過中間層的網域，內層先留著，已經送進去的請求才出得來
	KeptHosts    []string // 同上，專案自動的網域
	inner        bool     // 正在寫的是內層

	Certs map[string]CertFiles // 使用者自己的憑證放在哪裡，用編號找。讀不到的不在裡面，會改用 DevDomain 簽的
}

// CertFiles 是一張憑證和私鑰的位置。
type CertFiles struct{ Cert, Key string }

func (e Env) say(source string, args ...any) string { return lang.T(source, args...).In(e.Lang) }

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
	w.p("# %s", env.say("這份檔案由 DevDomain 產生。直接改會在下次儲存時被蓋掉。"))
	filtering := env.filtering(c)
	renderGlobal(w, c.Settings, filtering, env)
	renderLogging(w, c.Settings, env)
	renderBench(w)
	renderNotices(w, env)
	if filtering {
		renderFilter(w, env)
	}
	renderBuiltin(w, env)
	for _, s := range c.Sites {
		renderSite(w, s, c.Paused, env)
	}
	if env.HostPort > 0 {
		renderAuto(w, c, env)
	}
	if c.Settings.ExtraCaddyfile != "" {
		w.p("")
		w.p("# %s", env.say("自訂 Caddyfile"))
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

func renderGlobal(w *writer, s config.Settings, filtering bool, env Env) {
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
	if filtering {
		renderFilterServer(w, s, env)
	}
	if s.GlobalOptions != "" {
		w.custom(split(s.GlobalOptions), "", "settings.globalOptions")
	}
	w.p("}")
}

func renderLogFile(w *writer, s config.Settings, file string) {
	w.p("output file %s {", quote(file))
	w.p("roll_size %s", s.LogMaxSize)
	keep := s.LogKeep
	if keep == 0 { // 不刪除。新舊版的 Caddy 對 0 和 -1 的解釋不一樣，寫很大的數字最保險
		keep = config.MostKept
	}
	w.p("roll_keep %d", keep)
	w.p("roll_keep_for 36500d") // 不寫的話，Caddy 會把 90 天以前的刪掉
	w.p("}")
}

func renderLogging(w *writer, s config.Settings, env Env) {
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
	w.p("uuid delete") // 跟 dd_id 一樣，用到編號時 Caddy 會自己多寫一次
	w.p("}")
	w.p("}")
	w.p("}")
	// 寫在網域這一層，登入失敗和內容太大的才記得到，那種請求走不到 route。
	// 前面有 < 的一收到請求就寫。傳到一半斷線時，Caddy 不會回來寫後面那幾個
	w.p("log_append <dd_id {http.request.uuid}")
	w.p("log_append <dd_tls {http.request.tls.version}")
	w.p("log_append <dd_ua {header.User-Agent}")
	w.p("log_append <dd_ref {header.Referer}")
	w.p("log_append dd_up {http.reverse_proxy.upstream.hostport}")
	w.p("log_append dd_up_ms {http.reverse_proxy.upstream.latency_ms}") // 多久開始回應
	w.p("log_append dd_at {http.response.header.%s}", http.CanonicalHeaderKey(control.ServedHeader))
	renderAnswer(w)
	w.p("handle_errors {")
	w.p("import dd_why")
	w.p("}")
	w.p("}")

	w.p("")
	w.p("(dd_why) {") // 出錯時另外走 handle_errors，回應的標頭要在那裡面才看得到
	w.p("log_append dd_err {err.message}")
	renderAnswer(w)
	w.p("}")
}

func renderAnswer(w *writer) {
	w.p("log_append dd_type {http.response.header.Content-Type}")
	w.p("log_append dd_page {http.response.header.X-Devdomain-Page}") // DevDomain 的提示頁是哪一種
}

func renderBuiltin(w *writer, env Env) {
	w.p("")
	w.p("# %s", env.say("管理畫面和憑證檢查"))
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
		w.p("respond %s 404", quote(env.say("cmd 版沒有管理畫面。執行 devdomain help 檢視可用的指令。")))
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
	w.p("# %s", strings.Join(strings.Fields(cmp.Or(s.Name, s.Title())), " "))
	env.site = s.ID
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
	if !allPaused && (env.filters(s) || env.keeps(s)) {
		w.p("# %s", env.say("DevDomain 處理完，從這裡接到目標"))
		renderInner(w, s, env)
	}
}

func renderBlock(w *writer, s config.Site, scheme string, allPaused bool, env Env) {
	w.p("%s {", strings.Join(prefixed(scheme, s.Domains), ", "))
	defer w.p("}")

	secure := scheme == "https://"
	tls, siteLevel, inRoute := partition(split(s.Options.Custom))
	w.p("import dd_bench")
	if s.Options.AccessLog {
		w.p("import dd_log")
	}
	renderTLS(w, s.Options, secure, env)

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
	renderAuth(w, s.Options, env)
	w.custom(inRoute, s.ID, "options.custom")
	if env.filters(s) {
		w.p("handle {") // 自己寫的指令裡可能也有 handle，同一層的只會執行一個
		grpc := slices.ContainsFunc(s.Actions(), func(a *config.Action) bool { return a.Type == config.TypeProxy && a.Scheme == "h2c" })
		renderToFilter(w, s.ID, s.Options, grpc, env)
		w.p("}")
	} else {
		renderRoutes(w, s, env)
	}
	w.p("}")
	renderErrors(w, s, env)
}

// renderTLS 寫用哪一張憑證、TLS 最低版本。都照預設的就不用寫。
func renderTLS(w *writer, o config.Options, secure bool, env Env) {
	line := "tls"
	if own, ok := env.Certs[o.Cert]; ok && o.Cert != "" {
		line += " " + quote(own.Cert) + " " + quote(own.Key)
	}
	switch {
	case !secure || (o.MinTLS == "" && line == "tls"):
	case o.MinTLS == "":
		w.p("%s", line)
	default:
		w.p("%s {", line)
		w.p("protocols %s", o.MinTLS)
		w.p("}")
	}
}

// renderRoutes 是路徑規則和整個網域要做的事。
func renderRoutes(w *writer, s config.Site, env Env) {
	for i, r := range ordered(s.Rules) {
		name := fmt.Sprintf("dd_rule%d", i+1)
		renderMatch(w, name, r)
		w.p("handle @%s {", name)
		renderPath(w, name, r)
		renderAction(w, r.Action, s.Options, env, true)
		w.p("}")
	}
	w.p("handle {")
	renderAction(w, s.Action, s.Options, env, false)
	w.p("}")
}

func renderErrors(w *writer, s config.Site, env Env) {
	if s.Options.AuthURL != "" || s.Forwards() || slices.ContainsFunc(s.Rules, func(r config.Rule) bool { return r.Forwards() }) {
		w.p("import %s %s", env.errors(), errorCodes(s))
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

// renderAction 寫收到請求之後要做什麼。rule 是路徑規則的，不是整個網域。
func renderAction(w *writer, a config.Action, o config.Options, env Env, rule bool) {
	switch a.Type {
	case config.TypeFiles:
		if a.OnComputer() {
			renderHost(w, control.To{Folder: a.Folder, SPA: a.SPA, Browse: a.Browse}, o, env)
			return
		}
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
	case config.TypePHP:
		w.p("route {") // 沒有的話 Caddy 會照自己的順序做，還沒去掉路徑規則的開頭就先找檔案
		renderPHP(w, a, o, env)
		w.p("}")
	case config.TypeRedirect:
		to := a.RedirectTo
		if a.KeepPath {
			to = strings.TrimSuffix(to, "/") + "{uri}"
		}
		w.p("redir * %s %d", quote(to), a.RedirectCode)
	case config.TypeRespond:
		w.p("header Content-Type %s", quote(a.ContentType))
		w.p("respond %s %d", quote(a.Body), a.Status)
	case config.TypeProject:
		renderHost(w, control.To{Project: a.Project, Server: a.Server, Rule: rule}, o, env)
	default:
		renderProxy(w, a, o, env)
	}
}
