package gate

import (
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// isLocalOrigin 只認這台電腦上的網址，還有接到專案的網域，例如 shop.test。外部網站的請求不插手，由後端自己決定。
func (g *Gate) isLocalOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || (err == nil && ip.IsLoopback()) || g.registry.Linked(host)
}

// allow 讓瀏覽器把回應交給 origin 的頁面。蓋掉後端送的，因為後端看到的是平常的網址。
func allow(h http.Header, origin string) {
	h.Set("Access-Control-Allow-Origin", origin)
	h.Set("Access-Control-Allow-Credentials", "true")
	if !slices.ContainsFunc(h.Values("Vary"), func(v string) bool { return strings.Contains(strings.ToLower(v), "origin") }) {
		h.Add("Vary", "Origin")
	}
}

// preflight 直接同意瀏覽器的事前詢問，不去問後端。
func preflight(w http.ResponseWriter, r *http.Request, origin string) {
	h := w.Header()
	allow(h, origin)
	h.Set("Access-Control-Allow-Methods", r.Header.Get("Access-Control-Request-Method"))
	if v := r.Header.Get("Access-Control-Request-Headers"); v != "" {
		h.Set("Access-Control-Allow-Headers", v)
	}
	if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
		h.Set("Access-Control-Allow-Private-Network", "true")
	}
	h.Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}
