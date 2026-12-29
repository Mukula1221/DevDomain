package caddyfile

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/relay"
)

// upstream 是一個目標。addr 是 Caddy 要連的地方，host 是目標自己的位址。
type upstream struct{ addr, host string }

// targets 是這個動作要送去哪裡。viaSocket 是有沒有透過管理程式開的 unix socket。
func (e Env) targets(a config.Action, o config.Options) (out []upstream, allLocal, public, viaSocket bool) {
	var parsed []config.Target
	allLocal = true
	for _, raw := range a.Active() {
		t, err := config.ParseTarget(raw)
		if err != nil {
			continue // Validate 已經擋掉了，走不到這裡
		}
		parsed = append(parsed, t)
		allLocal = allLocal && t.Local
		public = public || t.Public()
	}
	// 要檢查憑證時，憑證的名稱只能指定一個。電腦上的和別台主機混著填，就照舊直接連
	checked := a.Scheme == "https" && o.Verifies(public)
	viaSocket = e.RelayDir != "" && len(parsed) > 1 && !(checked && !allLocal)
	used := false
	for _, t := range parsed {
		u := upstream{addr: t.String(), host: t.String()}
		switch {
		case t.Local && viaSocket:
			u.addr, used = "unix/"+relay.Socket(e.RelayDir, e.site, t.Port), true
		case t.Local:
			u.addr = net.JoinHostPort(e.HostAddr, strconv.Itoa(t.Port))
		}
		out = append(out, u)
	}
	return out, allLocal, public, used
}

// Addresses 是每個目標實際連的位址，看 Caddy 的統計時要用這個對。只有要在好幾個目標之間分的才有。
func Addresses(s config.Site, env Env) map[string]string {
	env.site = s.ID
	out := map[string]string{}
	for _, a := range s.Actions() {
		if a.Splits() {
			targets, _, _, _ := env.targets(*a, s.Options)
			for _, t := range targets {
				out[t.host] = t.addr
			}
		}
	}
	return out
}

// policy 是怎麼分。
func (e Env) policy(a config.Action, o config.Options) string {
	switch o.Balance {
	case "ip_hash":
		if e.inner { // 內層的連線都來自中間層，要看外層說的來源位址
			return "client_ip_hash"
		}
	case "round_robin":
		if weights := a.Weights(); weights != nil {
			return "weighted_" + o.Balance + " " + strings.Trim(fmt.Sprint(weights), "[]")
		}
	case "header", "query":
		return o.Balance + " " + quote(o.BalanceKey)
	case "cookie":
		if o.BalanceKey != "" {
			return o.Balance + " " + quote(o.BalanceKey)
		}
	}
	return o.Balance
}

// tryEvery 是等伺服器重開時，多久看一次好了沒。
const tryEvery = "100ms"

// broken 是目標回了某些狀態碼也算壞掉。只有一個目標時沒有別的可以換，照原樣給。
func broken(a config.Action, o config.Options) bool { return o.FailStatus != "" && a.Splits() }

// errorCodes 是哪些錯誤要換成提示頁。每個目標都壞的時候，Caddy 只留下最後那一個的狀態碼。
func errorCodes(s config.Site) string {
	codes := "502 503 504"
	for _, a := range s.Actions() {
		if broken(*a, s.Options) {
			return codes + " " + s.Options.FailStatus
		}
	}
	return codes
}

// renderBalance 寫好幾個目標怎麼分、壞掉時怎麼辦。
func renderBalance(w *writer, a config.Action, o config.Options, env Env) {
	w.p("lb_policy %s", env.policy(a, o))
	if o.WaitFor != "" {
		renderWait(w, o)
	} else { // 只算次數，不算時間。算時間的話，連線逾時的目標會把時間用完，輪不到下一個
		w.p("lb_retries %d", (len(a.Active())-1)*o.MaxFails)
	}
	w.p("fail_duration %s", o.RetryAfter)
	if o.MaxFails > 1 {
		w.p("max_fails %d", o.MaxFails)
	}
	if o.FailStatus != "" {
		w.p("unhealthy_status %s", o.FailStatus)
		w.p("lb_retry_match method GET HEAD")
		w.p("lb_retry_match expression %s", quote("{http.request.method} in ['GET', 'HEAD'] && ("+anyStatus(o.FailStatus)+")"))
	}
	if o.HealthPath != "" {
		w.p("health_uri %s", quote(o.HealthPath))
		w.p("health_interval %s", o.HealthEvery)
		w.p("health_timeout %s", o.HealthTimeout)
		w.p("health_status %s", o.HealthStatus)
		// Caddy 檢查時分不出不同的 socket，會用同一條連線問每一個目標，停掉的也以為還開著。每次都開新的才會問對
		w.p("health_headers {")
		w.p("Connection close")
		w.p("}")
	}
}

// renderWait 沒有目標可以用時先等。
func renderWait(w *writer, o config.Options) {
	w.p("lb_try_duration %s", o.WaitFor)
	w.p("lb_try_interval %s", tryEvery)
}

// anyStatus 把「502 5xx」寫成 Caddy 的條件。
func anyStatus(list string) string {
	var out []string
	for _, s := range strings.Fields(list) {
		if first, class := strings.CutSuffix(s, "xx"); class {
			out = append(out, fmt.Sprintf("({http.reverse_proxy.status_code} >= %s00 && {http.reverse_proxy.status_code} <= %s99)", first, first))
		} else {
			out = append(out, "{http.reverse_proxy.status_code} == "+s)
		}
	}
	return strings.Join(out, " || ")
}
