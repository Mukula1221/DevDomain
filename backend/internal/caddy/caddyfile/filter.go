package caddyfile

import (
	"slices"
	"strings"

	"devdomain/internal/config"
)

// 中間層是 internal/filter，做官方版 Caddy 沒有的事。用到的網域分成兩層：
// 外層處理憑證、登入、標頭和連線記錄，再交給中間層。中間層做完交回內層，由內層接到目標。

const (
	// SiteHeader 是外層告訴中間層的：哪一個網域、請求的編號、瀏覽器用的協定和 TLS 版本。
	SiteHeader = "X-DevDomain-Site"
	// AutoSite 是專案自動的網域。沒有存過，所以沒有編號。
	AutoSite = "auto"
	// UpHeader 是內層告訴中間層的：Caddy 連到哪個位址，跟連線記錄的 dd_up 一樣。
	UpHeader = "X-DevDomain-Up"
	// DropHeader 是中間層請外層直接斷線。
	DropHeader = "X-DevDomain-Drop"
)

// filters 是這個網域要不要經過中間層。
func (e Env) filters(s config.Site) bool {
	return e.FilterSocket != "" && !s.Paused && (s.Options.Filtered() || slices.Contains(e.Watched, s.ID))
}

// keeps 是這個網域剛剛才不用經過中間層，內層先留著。
func (e Env) keeps(s config.Site) bool {
	return e.FilterSocket != "" && !s.Paused && slices.Contains(e.Kept, s.ID)
}

// Through 是要經過中間層的有哪些，sites 是網域的編號，hosts 是專案自動的網域。
func (e Env) Through(c config.Config) (sites, hosts []string) {
	if c.Paused {
		return nil, nil
	}
	for _, s := range c.Sites {
		if e.filters(s) {
			sites = append(sites, s.ID)
		}
	}
	return sites, e.autoHosts(c, e.WatchedHosts)
}

// autoHosts 留下 hosts 裡的專案自動的網域。自己新增的優先，那些不會走到這裡。
func (e Env) autoHosts(c config.Config, hosts []string) []string {
	if e.FilterSocket == "" || e.HostPort == 0 || c.Paused {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(hosts), func(host string) bool {
		return slices.ContainsFunc(c.Sites, func(s config.Site) bool { return s.Covers(host) })
	})
}

func (e Env) filtering(c config.Config) bool {
	inside := slices.Concat(e.WatchedHosts, e.KeptHosts)
	return !c.Paused && (len(e.autoHosts(c, inside)) > 0 || slices.ContainsFunc(c.Sites, func(s config.Site) bool { return e.filters(s) || e.keeps(s) }))
}

func renderFilterServer(w *writer, s config.Settings, env Env) {
	w.p("servers unix/%s {", env.InnerSocket)
	w.p("trusted_proxies_unix") // 來源位址和 https 由外層說，連線本身看不出來
	w.p("protocols h1 h2c")
	if s.MaxHeaderSize != "" {
		w.p("max_header_size 64MB") // 外層已經擋過了，中間還會多幾個標頭
	}
	w.p("}")
}

func renderFilter(w *writer, env Env) {
	w.p("")
	w.p("(dd_filter) {")
	w.p("header_up Host {hostport}")
	w.p(`header_up %s "{args[0]} {http.request.uuid} {http.request.proto} {http.request.tls.version}"`, SiteHeader)
	w.p("header_up %s {vars.dd_quiet}", QuietHeader)
	w.p("@dd_drop header %s *", DropHeader)
	w.p("handle_response @dd_drop {")
	w.p("abort")
	w.p("}")
	w.p("}")
	w.p("http:// {")
	w.p("bind unix/%s", env.InnerSocket)
	w.p("respond 503") // 剛好在換設定的那一瞬間才會走到。不寫的話會回空白的 200
	w.p("}")
	env.inner = true
	renderErrorPages(w, env)
}

// renderUp 告訴中間層接到哪裡。換成 WebSocket 的回應，Caddy 不會套用 header_down，要另外寫。
func renderUp(w *writer) {
	const up = "{http.reverse_proxy.upstream.hostport}"
	w.p("header_down %s %s", UpHeader, up)
	w.p("@dd_upgraded status 101")
	w.p("handle_response @dd_upgraded {")
	w.p("header %s %s", UpHeader, up)
	w.p("copy_response")
	w.p("}")
}

// renderToFilter 交給中間層。id 是網域的編號。
func renderToFilter(w *writer, id string, o config.Options, grpc bool, env Env) {
	to := func(match, scheme string) {
		w.p("reverse_proxy %sunix%s/%s {", match, scheme, env.FilterSocket)
		w.p("import dd_filter %s", id)
		if o.StreamCloseDelay != "" {
			w.p("stream_close_delay %s", o.StreamCloseDelay)
		}
		w.p("}")
	}
	if grpc { // gRPC 一定要用 HTTP/2 才能同時收和送
		w.p("@dd_grpc header Content-Type application/grpc*")
		to("@dd_grpc ", "+h2c")
	}
	to("", "")
}

// renderInner 是內層：只有路徑規則和接到哪裡，其他的外層都做過了。
func renderInner(w *writer, s config.Site, env Env) {
	w.p("%s {", strings.Join(prefixed("http://", s.Domains), ", "))
	w.p("bind unix/%s", env.InnerSocket)
	// 目標沒有回應的錯誤發生在這一層，外層收到的已經是一般的回應
	_, siteLevel, _ := partition(split(s.Options.Custom))
	w.custom(only(siteLevel, "handle_errors"), s.ID, "options.custom")
	env.inner = true
	w.p("route {")
	renderRoutes(w, s, env)
	w.p("}")
	renderErrors(w, s, env)
	w.p("}")
}

// only 留下某一種指令的整個區塊。
func only(lines []sourceLine, directive string) (out []sourceLine) {
	depth, keep := 0, false
	for _, l := range lines {
		if depth == 0 {
			name, _, _ := strings.Cut(strings.TrimSpace(l.text), " ")
			keep = name == directive
		}
		if keep {
			out = append(out, l)
		}
		depth = max(0, depth+BraceChange(l.text))
	}
	return out
}
