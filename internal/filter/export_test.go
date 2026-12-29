package filter

import "net/http"

// Through 換掉送到 Caddy 內層的那一段，測試用。
func (f *Filter) Through(by http.RoundTripper) { f.proxy.Transport = by }
