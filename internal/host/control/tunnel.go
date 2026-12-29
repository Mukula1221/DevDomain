package control

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"devdomain/lang"
)

// Ports 是要看哪幾個 port 有伺服器，回答裡只有 Open。
type Ports struct {
	Ports []int `json:"ports"`
	Open  []int `json:"open"` // 上次的答案。跟現在一樣的話，等到有變化才回答
	Wait  bool  `json:"wait"`
}

// WatchLimit 是一直沒有變化時，最多等多久才回答。太久的話，中間的連線可能會被切斷。
const WatchLimit = 25 * time.Second

// Listening 問哪幾個 port 有伺服器。給了 before，就等到不一樣才回答。
func (c *Client) Listening(ctx context.Context, ports, before []int) ([]int, error) {
	ctx, cancel := context.WithTimeout(ctx, WatchLimit+10*time.Second)
	defer cancel()
	got := Ports{}
	err := c.Call(ctx, http.MethodPost, "ports", Ports{Ports: ports, Open: before, Wait: before != nil}, &got)
	return got.Open, err
}

// Tunnel 請 devdomain-host 接到這台電腦的某個 port。連不到 devdomain-host 時，錯誤是 ErrDown。
func (c *Client) Tunnel(ctx context.Context, port int) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.Address)
	if err != nil {
		return nil, ErrDown
	}
	if until, ok := ctx.Deadline(); ok {
		conn.SetDeadline(until)
	}
	to := net.JoinHostPort("localhost", strconv.Itoa(port))
	_, err = fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n%s: %s\r\n\r\n", to, to, TokenHeader, c.Token)
	if err != nil {
		conn.Close()
		return nil, err
	}
	// 一次只讀一個 byte，才不會把後面伺服器說的也讀走
	res, err := http.ReadResponse(bufio.NewReaderSize(oneByOne{conn}, 16), &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		return nil, err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		conn.Close()
		return nil, lang.T("{targets}沒有回應", to)
	}
	conn.SetDeadline(time.Time{})
	return conn, nil
}

type oneByOne struct{ io.Reader }

func (r oneByOne) Read(p []byte) (int, error) { return r.Reader.Read(p[:min(1, len(p))]) }
