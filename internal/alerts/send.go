package alerts

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

// answerLimit 是最多等對方多久。
const answerLimit = 10 * time.Second

// Sender 把通知送出去。
type Sender struct {
	HTTP *http.Client // 送到網路上，可能要經過公司的 proxy
	// Computer 連到使用者電腦的某個 port。這裡的 localhost 是 container 自己，不是使用者要的
	Computer func(ctx context.Context, port int) (net.Conn, error)
}

// Failure 是沒有送出去。說明裡不會有網址。
type Failure struct {
	*lang.Text
	Again bool          // 再試可能會好
	After time.Duration // 對方說要等多久
}

func (s Sender) client(u *url.URL) *http.Client {
	c := &http.Client{Transport: cmp.Or(s.HTTP, http.DefaultClient).Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if config.OnThisComputer(u) {
		port, _ := strconv.Atoi(cmp.Or(u.Port(), map[string]string{"http": "80", "https": "443"}[u.Scheme])) // 網址檢查過了
		c.Transport = &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return s.Computer(ctx, port) }}
	}
	return c
}

// Send 送一則，只試一次。送出去了是 nil。
func (s Sender) Send(ctx context.Context, to, address string, m Message) *Failure {
	u, err := config.ParseAlertURL(address)
	if err != nil {
		return &Failure{Text: lang.Wrap(err)}
	}
	body, err := m.body(to)
	if err != nil {
		return &Failure{Text: lang.Wrap(err)}
	}
	ctx, cancel := context.WithTimeout(ctx, answerLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return &Failure{Text: lang.T("網址格式錯誤，請貼上以 https:// 開頭的完整網址")} // 原本的錯誤裡有網址
	}
	m.headers(to, req.Header)
	res, err := s.client(u).Do(req)
	if err != nil {
		return &Failure{Text: reason(err), Again: true}
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10)) // 讀完，連線才能再用。內容不重要
	switch code := res.StatusCode; {
	case code < 300:
		return nil
	case code < 400:
		return &Failure{Text: lang.T("對方回應{code}，要求轉址到其他網址", code)}
	case code == http.StatusUnauthorized, code == http.StatusForbidden, code == http.StatusNotFound, code == http.StatusGone:
		return &Failure{Text: lang.T("對方回應{code}，網址可能已停用", code)}
	default:
		seconds, _ := strconv.ParseFloat(res.Header.Get("Retry-After"), 64) // 沒寫或寫成日期的，照平常的間隔
		return &Failure{Text: lang.T("對方回應{code}", code), Again: code == http.StatusTooManyRequests || code >= 500, After: time.Duration(seconds * float64(time.Second))}
	}
}

// reason 拿掉錯誤裡的網址。
func reason(err error) *lang.Text {
	var outer *url.Error
	if errors.As(err, &outer) {
		if outer.Timeout() {
			return lang.T("等待{time}仍無回應", config.AmountOf(answerLimit))
		}
		err = outer.Err
	}
	return lang.Wrap(err)
}
