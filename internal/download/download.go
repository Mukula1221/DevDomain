// Package download 是下載新版時共用的：用哪個 proxy 連出去，和說下載了多少。
package download

import (
	"io"
	"net/http"
	"net/url"

	"devdomain/lang"
)

// Client 用 proxy 連出去，空白是直接連。
func Client(proxy string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return nil, lang.T("proxy 網址不對：{why}", err)
		}
		transport.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Transport: transport}, nil
}

// Progress 邊讀邊說讀了多少。report 是 nil 就不說。
func Progress(r io.Reader, total int64, report func(done, total int64)) io.Reader {
	return &counter{r: r, total: total, report: report}
}

type counter struct {
	r           io.Reader
	done, total int64
	report      func(done, total int64)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.report != nil && n > 0 {
		c.report(c.done, c.total)
	}
	return n, err
}
