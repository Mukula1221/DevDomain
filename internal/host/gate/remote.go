package gate

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DetailHeader 是提示頁要多寫的內容：連不到別台主機的原因，或目前有哪些網域。
const DetailHeader = "X-DevDomain-Detail"

// distantTransport 連到別台主機。跟連本機的分開，因為要檢查憑證，也可能要走 proxy。
func distantTransport(anyCert bool) *http.Transport {
	return &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext, ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 90 * time.Second, DisableCompression: true,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: anyCert}, // 使用者關掉檢查時才會是 true
	}
}

// RoundTrip 依目標選要用哪一種連線。
func (g *Gate) RoundTrip(r *http.Request) (*http.Response, error) {
	target := tripOf(r.Context()).target
	switch {
	case target.Remote == nil:
		return g.transport.RoundTrip(r)
	case target.AnyCert:
		return g.trusting.RoundTrip(r)
	}
	return g.distant.RoundTrip(r)
}

// comeBack 讓別台主機的轉址留在本機的網址，不然瀏覽器會直接跑到那台去。
func comeBack(h http.Header, remote *url.URL) {
	to, err := url.Parse(h.Get("Location"))
	if err != nil || h.Get("Location") == "" || (to.Host != "" && !strings.EqualFold(to.Host, remote.Host)) {
		return
	}
	path, ok := strings.CutPrefix(to.EscapedPath(), strings.TrimSuffix(remote.EscapedPath(), "/"))
	if !ok || (path != "" && path[0] != '/') {
		return
	}
	if path == "" {
		path = "/"
	}
	if to.RawQuery != "" {
		path += "?" + to.RawQuery
	}
	if to.Fragment != "" {
		path += "#" + to.EscapedFragment()
	}
	h.Set("Location", path)
}

// whyNot 說明為什麼連不到別台主機。憑證的問題使用者可以自己決定不檢查，所以是另一種提示。
func whyNot(host string, err error) (page, reason string) {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var slow net.Error
	switch {
	case errors.As(err, &dns):
		return "away", "找不到 " + host + " 這台主機"
	case errors.As(err, &cert):
		return "untrusted", host + " 的憑證不被這台電腦信任"
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &slow) && slow.Timeout()):
		return "away", host + " 沒有回應"
	}
	return "away", "連不上 " + host
}
