package api

import (
	"net"
	"net/http"
	"slices"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/reply"
	"devdomain/lang"
)

func (s *Server) onlyLocalHost(next http.Handler) http.Handler {
	allowed := []string{"localhost", "127.0.0.1", "::1", config.ReservedDomain}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !slices.Contains(allowed, strings.Trim(strings.ToLower(host), "[]")) {
			s.writeError(w, r, reply.Because(http.StatusForbidden, lang.T("管理畫面只能從 localhost 開啟")))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func secure(next http.Handler) http.Handler {
	// 畫面要連一次 https 的保留網域，才知道瀏覽器信不信任憑證。其他地方都不用連。
	const policy = "default-src 'self'; img-src 'self' data:; connect-src 'self' https://" + config.ReservedDomain + ":*; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
