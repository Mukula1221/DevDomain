// Package cors 讓這台電腦上的頁面可以呼叫別的網域。devdomain-host 和中間層用同一份規則。
package cors

import (
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// Host 是來源的主機名稱，不是網址時是空白。local 是一看就知道在這台電腦上的，例如 shop.localhost。
// 外部網站的請求不插手，由後端自己決定。
func Host(origin string) (host string, local bool) {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	host = strings.ToLower(u.Hostname())
	ip, err := netip.ParseAddr(host)
	return host, host == "localhost" || strings.HasSuffix(host, ".localhost") || (err == nil && ip.IsLoopback())
}

// Allow 讓瀏覽器把回應交給 origin 的頁面。蓋掉原本有的，因為後端看到的是平常的網址。
func Allow(h http.Header, origin string) {
	h.Set("Access-Control-Allow-Origin", origin)
	h.Set("Access-Control-Allow-Credentials", "true")
	if !slices.ContainsFunc(h.Values("Vary"), func(v string) bool { return strings.Contains(strings.ToLower(v), "origin") }) {
		h.Add("Vary", "Origin")
	}
}

// Asking 是瀏覽器在送出跨網域的請求之前先問。
func Asking(r *http.Request) bool {
	return r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
}

// Agree 直接同意瀏覽器的事前詢問，不去問後端。
func Agree(w http.ResponseWriter, r *http.Request, origin string) {
	h := w.Header()
	Allow(h, origin)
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
