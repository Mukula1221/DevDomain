package caddyfile

import (
	"net"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// hostProgram 是使用者電腦上的 devdomain-host。
func (e Env) hostProgram() string {
	return "http://" + net.JoinHostPort(e.HostAddr, strconv.Itoa(e.HostPort))
}

// hostToken 在執行的時候才讀，不寫進 Caddyfile，匯出和預覽都看不到。
const hostToken = "{env.DEVDOMAIN_HOST_TOKEN}"

// renderHost 交給 devdomain-host：自動接上的專案，或電腦上的資料夾。專案現在是哪一份由 devdomain-host 決定，切換之後不用重新載入設定。
func renderHost(w *writer, to control.To, o config.Options, env Env) {
	renderNoHost(w, env)
	if env.HostPort == 0 {
		w.p("import dd_notice 502")
		return
	}
	w.p("reverse_proxy %s {", env.hostProgram())
	switch o.HostHeader {
	case config.HostCustom:
		w.p("header_up Host %s", quote(o.HostHeaderValue))
	case config.HostTarget:
		w.p("header_up Host localhost") // port 由 devdomain-host 補上，這裡不知道現在開在哪裡
	default:
		w.p("header_up Host {hostport}")
	}
	w.p("header_up %s %s", control.ToHeader, quote(to.String()))
	w.p("header_up %s %s", control.TokenHeader, hostToken)
	renderHostWait(w, o)
	renderTransport(w, o, transport{})
	w.p("import dd_from_host")
	w.p("}")
}

// renderHostWait 伺服器重開時先等，由 devdomain-host 等。它知道伺服器什麼時候開好。
func renderHostWait(w *writer, o config.Options) {
	if o.WaitFor != "" {
		w.p("header_up %s %s", control.WaitHeader, o.WaitFor)
	}
}

// renderNoHost 先寫好連不到 devdomain-host 時要說什麼。
func renderNoHost(w *writer, env Env) {
	w.p("vars {")
	w.p("dd_page nohost")
	w.p("dd_text %s", quote(env.say("devdomain-host 沒有在跑。執行 devdomain up")))
	w.p("}")
}

func renderProxy(w *writer, a config.Action, o config.Options, env Env) {
	renderConnect(w, "reverse_proxy", a, o, env, nil, nil)
}

// renderConnect 寫怎麼連到目標。directive 是 reverse_proxy 或 forward_auth。
// 問登入服務時，say 是連不到要說什麼，more 寫只有這裡才有的。平常的目標都是 nil。
func renderConnect(w *writer, directive string, a config.Action, o config.Options, env Env, say func(target string) *lang.Text, more func()) {
	upstreams, labels := []string{}, []string{}
	targets, allLocal, public, viaSocket := env.targets(a, o)
	for _, t := range targets {
		labels = append(labels, t.host)
		if !viaSocket { // socket 不能寫協定，全部都改寫在 transport
			t.addr = a.Scheme + "://" + t.addr
		}
		upstreams = append(upstreams, t.addr)
	}
	label := strings.Join(labels, "、") // i18n-ignore 提示頁會換成那個語言的
	silent := lang.T("{targets}沒有回應", lang.Join(labels))
	if len(labels) > 1 {
		silent = lang.T("{targets}都沒有回應", lang.Join(labels)) // 少了「都」，看起來像只有最後一個
	}
	page := "unreachable"
	if broken(a, o) {
		page, silent = "broken", lang.T("{targets}都沒有回應，或回了錯誤的狀態碼", lang.Join(labels))
	}
	if say != nil {
		page, silent = "signin", say(label)
	}
	w.p("vars {")
	w.p("dd_page %s", page)
	if page == "broken" {
		w.p("dd_detail %s", quote(o.FailStatus))
	}
	w.p("dd_target %s", quote(label))
	w.p("dd_text %s", quote(silent.In(env.Lang)))
	w.p("}")

	// 先請 devdomain-host 連，server 只開在 ::1 時 container 連不到。devdomain-host 沒開時才直接連。
	port, through := a.Through()
	through = through && env.HostPort > 0
	if through {
		w.p("map {http.reverse_proxy.upstream.port} {dd_token} {")
		w.p("%d %s", env.HostPort, hostToken)
		w.p(`default ""`) // 直接連開發 server 時不能把 token 交出去
		w.p("}")
		upstreams = append([]string{env.hostProgram()}, upstreams...)
	}
	host := o.HostHeader
	if host == config.HostAuto {
		if host = config.HostKeep; public {
			host = config.HostTarget
		}
	}
	if viaSocket && host == config.HostTarget { // 看 socket 的位置，看不出是哪個目標
		w.p("map {http.reverse_proxy.upstream.address} {dd_host} {")
		for _, t := range targets {
			w.p("%s %s", t.addr, t.host)
		}
		w.p("}")
	}
	w.p("%s %s {", directive, strings.Join(upstreams, " "))
	if more != nil {
		more()
	}

	switch {
	case host == config.HostCustom:
		w.p("header_up Host %s", quote(o.HostHeaderValue))
	case host == config.HostTarget && through:
		w.p("header_up Host %s", label)
	case host == config.HostTarget && viaSocket:
		w.p("header_up Host {dd_host}")
	case host == config.HostTarget && allLocal:
		// 開發 server 認得的是 localhost，不是 container 看到的位址。
		w.p("header_up Host localhost:{http.reverse_proxy.upstream.port}")
	case host == config.HostTarget:
		w.p("header_up Host {upstream_hostport}")
	default:
		// 目標是 https 時 Caddy 會自動把 Host 改成目標位址，所以要明確寫出來。
		w.p("header_up Host {hostport}")
	}

	switch {
	case through:
		w.p("header_up %s %s", control.ToHeader, control.To{Port: port})
		w.p("header_up %s {dd_token}", control.TokenHeader)
		renderHostWait(w, o)
		// 連不到 devdomain-host 就馬上換成直接連，之後 1 秒內都不再試。
		// 開發 server 沒開時也會被記著 1 秒，太久的話開好之後還要等
		w.p("lb_policy first")
		w.p("lb_retries 1")
		w.p("fail_duration 1s")
	case len(upstreams) > 1:
		if viaSocket && a.Scheme == "h2c" {
			o.HealthPath = "" // HTTP/2 沒辦法不共用連線，檢查會問錯目標，全部都被當成壞掉
		}
		renderBalance(w, a, o, env)
	case o.WaitFor != "":
		renderWait(w, o)
	}
	secure := a.Scheme == "https"
	renderTransport(w, o, transport{tls: viaSocket && secure, h2c: viaSocket && a.Scheme == "h2c", anyCert: secure && !o.Verifies(public), local: allLocal})
	if env.inner {
		renderUp(w)
	}
	switch {
	case through && say != nil:
		w.p("@dd_page header X-DevDomain-Page *")
		w.p("handle_response @dd_page {")
		w.p("error 502") // devdomain-host 不知道這是登入服務，換成自己的提示頁
		w.p("}")
	case through:
		w.p("import dd_from_host")
	}
	w.p("}")
}

// transport 是怎麼連到目標。tls 和 h2c 只有目標沒有寫協定時才要填。
type transport struct{ tls, h2c, anyCert, local bool }

func renderTransport(w *writer, o config.Options, t transport) {
	if o.StreamCloseDelay != "" {
		w.p("stream_close_delay %s", o.StreamCloseDelay)
	}
	if o.DialTimeout == "" && o.ResponseTimeout == "" && t == (transport{local: t.local}) {
		return
	}
	w.p("transport http {")
	if o.DialTimeout != "" {
		w.p("dial_timeout %s", o.DialTimeout)
	}
	if o.ResponseTimeout != "" {
		w.p("response_header_timeout %s", o.ResponseTimeout)
	}

	if t.h2c {
		w.p("versions h2c")
	}
	if t.tls && !t.anyCert {
		w.p("tls")
	}
	if t.anyCert {
		w.p("tls_insecure_skip_verify")
	}
	if t.local && (t.anyCert || t.tls) {
		w.p("tls_server_name localhost")
	}
	w.p("}")
}
