package host

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"time"
)

type answer int

const (
	silent  answer = iota // 還沒回答
	plain                 // http
	secure                // https
	notHTTP               // 不是網站
	closed                // 接了又不說話就斷線。container 裡的程式還沒好時也會這樣
)

// 用不存在的版本號問。網站在最外層就會拒絕，不會進到專案的程式。
// 正常的請求會讓 Next.js 這類 server 多編譯一次頁面，log 也會多一行。
const (
	question = "GET / HTTP/9.9\r\nHost: localhost\r\n\r\n"
	fallback = "OPTIONS * HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" // 有些 server 看不懂就直接斷線，再正常問一次
)

// probe 問一個 port 是不是網站。
func probe(ctx context.Context, addrs []string) answer {
	for _, addr := range addrs {
		first, got := ask(ctx, addr, question)
		if got == silent {
			return silent
		}
		// 對 https 的 port 說 http，有的會直接斷線，有的會回 400
		if got == notHTTP || bytes.HasPrefix(first[8:], []byte(" 400")) {
			if speaksTLS(ctx, addr) {
				return secure
			}
		}
		if got == notHTTP {
			before := first[0] // 斷線時還沒讀到的內容可能會不見，兩次都沒說話才算
			if first, got = ask(ctx, addr, fallback); got == notHTTP && first[0] == 0 && before == 0 {
				return closed
			}
		}
		return got
	}
	return silent
}

func dial(ctx context.Context, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		c.SetDeadline(time.Now().Add(2 * time.Second))
	}
	return c, err
}

func speaksTLS(ctx context.Context, addr string) bool {
	c, err := dial(ctx, addr)
	if err != nil {
		return false
	}
	defer c.Close()
	return tls.Client(c, &tls.Config{InsecureSkipVerify: true}).HandshakeContext(ctx) == nil // 只看對方說不說 https，不傳資料
}

func ask(ctx context.Context, addr, text string) (first []byte, got answer) {
	first = make([]byte, 12) // HTTP/1.1 200
	c, err := dial(ctx, addr)
	if err != nil {
		return first, silent
	}
	defer c.Close()
	if _, err := io.WriteString(c, text); err != nil {
		return first, notHTTP
	}
	n, err := io.ReadFull(c, first)
	if e, ok := err.(net.Error); ok && e.Timeout() && n == 0 {
		return first, silent
	}
	if n == len(first) && bytes.HasPrefix(first, []byte("HTTP/")) {
		return first, plain
	}
	return first, notHTTP
}
