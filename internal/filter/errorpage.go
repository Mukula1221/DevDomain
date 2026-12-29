package filter

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/webtext"
)

// errorPage 是某些狀態碼時要換成的網頁。
type errorPage struct {
	config.ErrorPage
	codes []string
}

func newErrorPages(list []config.ErrorPage) (out []*errorPage) {
	for _, p := range list {
		if !p.Off {
			out = append(out, &errorPage{p, strings.Fields(p.Status)})
		}
	}
	return out
}

// covers 認得 404 和 4xx 兩種寫法。
func (p *errorPage) covers(status int) bool {
	text := strconv.Itoa(status)
	return slices.Contains(p.codes, text) || slices.Contains(p.codes, text[:1]+"xx")
}

// pager 在狀態碼符合時，把回應換成使用者自己的網頁。狀態碼照原本的。
type pager struct {
	http.ResponseWriter
	f     *Filter
	r     *http.Request
	t     *trip
	wrote bool
	mute  bool // 已經換掉了，原本的內容不用送
}

func (p *pager) Unwrap() http.ResponseWriter { return p.ResponseWriter }

func (p *pager) WriteHeader(code int) {
	if p.wrote || code < 200 {
		p.ResponseWriter.WriteHeader(code)
		return
	}
	p.wrote = true
	body, kind, ok := p.f.errorPage(p.r, p.t, code, p.Header())
	if !ok {
		p.ResponseWriter.WriteHeader(code)
		return
	}
	p.mute = true
	h := p.Header()
	webtext.Changed(h)
	h.Del("Content-Encoding")
	h.Del("X-DevDomain-Page")
	h.Set("Content-Type", kind)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	p.ResponseWriter.WriteHeader(code)
	if p.r.Method != http.MethodHead {
		p.ResponseWriter.Write(body) // 瀏覽器已經斷線的話，寫不進去也沒關係
	}
}

func (p *pager) Write(b []byte) (int, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	if p.mute {
		return len(b), nil
	}
	return p.ResponseWriter.Write(b)
}

// errorPage 找出這個回應要換成什麼。
//
// 「伺服器沒有在跑」這些提示頁說的是怎麼處理，不能換掉。只有資料夾裡沒有這個檔案的那一種，跟網站自己的 404 一樣。
func (f *Filter) errorPage(r *http.Request, t *trip, status int, h http.Header) (body []byte, kind string, ok bool) {
	if notice := h.Get("X-DevDomain-Page"); (notice != "" && notice != "nofile") || h.Get(control.ServedHeader) == control.ByMock { // 假回應是使用者自己寫好的
		return nil, "", false
	}
	i := slices.IndexFunc(t.site.errors, func(p *errorPage) bool { return p.covers(status) })
	if i < 0 {
		return nil, "", false
	}
	page := t.site.errors[i]
	if page.Path == "" {
		return []byte(page.Body), "text/html; charset=utf-8", true
	}
	body, kind, err := f.fetchPage(r, page.Path, size(t.settings.config.HoldSize))
	return body, kind, err == nil // 拿不到就照原本的，不然會看不出真正的錯誤
}

var errNoPage = errors.New("the error page is not available")

// 拿錯誤頁的時候要一起帶的標頭，頁面可能要登入，或照語言給不一樣的。
var aboutVisitor = append([]string{"Accept-Language", "Authorization", "Cookie", "User-Agent"}, forwarded...)

// fetchPage 跟網站要它自己的錯誤頁。
func (f *Filter) fetchPage(r *http.Request, path string, most int64) (body []byte, kind string, err error) {
	u, err := url.ParseRequestURI(path)
	if err != nil {
		return nil, "", err
	}
	u.Scheme, u.Host = "http", "inner"
	req := &http.Request{Method: http.MethodGet, URL: u, Host: r.Host, Header: http.Header{"Accept": {"text/html"}, "Accept-Encoding": {"identity"}}}
	for _, name := range aboutVisitor {
		if v, ok := r.Header[name]; ok {
			req.Header[name] = v
		}
	}
	res, err := f.proxy.Transport.RoundTrip(req.WithContext(r.Context()))
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Encoding") != "" {
		return nil, "", errNoPage
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, most+1))
	if err == nil && int64(len(body)) > most {
		err = errNoPage
	}
	return body, res.Header.Get("Content-Type"), err
}
