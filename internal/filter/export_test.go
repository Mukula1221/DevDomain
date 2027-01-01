package filter

import (
	"net/http"
	"slices"
)

// Through 換掉送到 Caddy 內層的那一段，測試用。
func (f *Filter) Through(by http.RoundTripper) { f.proxy.Transport = by }

// List 是記下的全部請求，新的在前面。測試用，真的用的時候太多，不能一次全部拿。
func (f *Filter) List() []Summary { return slices.Collect(f.Newest()) }
