package filter

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/cors"
	"devdomain/internal/host/control"
)

// mock 是一個假回應，內容和路徑都先解開。
type mock struct {
	config.Mock
	path  pattern
	delay time.Duration
	body  []byte
}

func newMocks(list []config.Mock) (out []*mock) {
	for _, m := range list {
		if !m.Off {
			out = append(out, &mock{m, newPattern(m.Path), length(m.Delay), m.Content()})
		}
	}
	return out
}

// mocked 找出第一個符合的假回應。
func (t *trip) mocked(method string, u *url.URL) *mock {
	if t.site == nil {
		return nil
	}
	if method == http.MethodHead { // 問 HEAD 是想知道 GET 會得到什麼
		method = http.MethodGet
	}
	i := slices.IndexFunc(t.site.mocks, func(m *mock) bool { return (m.Method == "" || m.Method == method) && m.path.match(u) })
	if i < 0 {
		return nil
	}
	return t.site.mocks[i]
}

// 長度和怎麼傳由伺服器決定，寫錯的話瀏覽器會讀不完。
var notInMocks = []string{"Content-Length", "Transfer-Encoding", "Connection", "Trailer"}

// answerMock 用假回應回答，沒有符合的回傳 false。
func (f *Filter) answerMock(w http.ResponseWriter, r *http.Request, t *trip) bool {
	if cors.Asking(r) && t.settings.isLocal(r.Header.Get("Origin")) && t.mocked(r.Header.Get("Access-Control-Request-Method"), r.URL) != nil {
		w.Header().Set(control.ServedHeader, control.ByMock)
		cors.Agree(w, r, r.Header.Get("Origin")) // 後端沒開時沒有人回答，瀏覽器會先擋掉
		return true
	}
	m := t.mocked(r.Method, r.URL)
	if m == nil {
		return false
	}
	f.note(t, func(x *record) { x.mock = &MockUse{m.Method, m.Path} })
	drain(r, t)
	if sleep(r.Context(), m.delay) != nil {
		return true // 瀏覽器不等了
	}
	h := w.Header()
	for _, x := range m.Headers {
		if !slices.Contains(notInMocks, http.CanonicalHeaderKey(x.Name)) {
			h.Add(x.Name, x.Value)
		}
	}
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-store") // 瀏覽器存了假的，關掉之後還是會看到
	}
	h.Set(control.ServedHeader, control.ByMock)
	t.allow(h, r)
	if m.Status == http.StatusNoContent || m.Status == http.StatusNotModified {
		w.WriteHeader(m.Status)
		return true
	}
	h.Set("Content-Length", strconv.Itoa(len(m.body)))
	w.WriteHeader(m.Status)
	if r.Method != http.MethodHead {
		w.Write(m.body) // 瀏覽器已經斷線的話，寫不進去也沒關係
	}
	return true
}

// drain 收完請求的內容再回答，跟真的伺服器一樣。太大的不等。
func drain(r *http.Request, t *trip) {
	io.CopyN(io.Discard, r.Body, size(t.settings.config.HoldSize)) // 收到一半斷線的話，後面寫回應時會知道
}

// allow 讓別的網域的頁面讀得到中間層自己回答的內容，不然瀏覽器只會說被 CORS 擋掉。
func (t *trip) allow(h http.Header, r *http.Request) {
	if origin := r.Header.Get("Origin"); t.settings.isLocal(origin) {
		cors.Allow(h, origin)
	}
}

// isLocal 只認這台電腦上的網址和自己新增的網域。
func (s *settings) isLocal(origin string) bool {
	host, local := cors.Host(origin)
	if local || host == "" {
		return local
	}
	for _, x := range s.sites {
		if x.Covers(host) {
			return true
		}
	}
	return false
}
