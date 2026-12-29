package edge

import (
	"errors"
	"io"
	"net"
	"strconv"
	"time"

	"devdomain/lang"
)

// place 是開在哪個 port。沒有開是空的。
type place struct {
	protocol string
	port     int
}

// claim 把一個 port 開起來。開不起來時 doors 是 nil，busy 是等對方放掉就會好。
// 會回頭問是誰佔住，呼叫時不能拿著任何鎖。
func (e *Edge) claim(p place, open func(host string, port int) (io.Closer, error)) (doors []io.Closer, why *lang.Text, busy bool) {
	if e.o.Who != nil {
		if by := e.o.Who(p.protocol, p.port); by != nil {
			return nil, lang.T("{port}被{by}佔住", p.port, by), true
		}
	}
	for _, host := range e.listens() {
		d, err := open(host, p.port)
		if err != nil { // 每個位址都要開成功。只開一邊的話，localhost 可能會連到別人那裡
			closeAll(doors)
			why, busy = whyClosed(p.port, err)
			return nil, why, busy
		}
		doors = append(doors, d)
	}
	return doors, nil, false
}

func closeAll(doors []io.Closer) {
	for _, d := range doors {
		d.Close()
	}
}

// whyClosed 說明 port 為什麼開不起來。busy 是等對方放掉就會好。
func whyClosed(port int, err error) (why *lang.Text, busy bool) {
	switch {
	case errors.Is(err, addressInUse):
		return lang.T("{port}被{by}佔住", port, lang.T("別的程式")), true
	case errors.Is(err, noPermission):
		return forbidden(port), false
	}
	return lang.T("{port}開不起來：{why}", port, bare(err)), false
}

// bare 只留最裡面的原因。外面那幾層是英文的函式名稱和位址。
func bare(err error) error {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return err
		}
		err = inner
	}
}

// tcp 開一個 TCP 的 port，每條連線交給 serve。
func (e *Edge) tcp(serve func(*net.TCPConn)) func(host string, port int) (io.Closer, error) {
	return func(host string, port int) (io.Closer, error) {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, err
		}
		go e.accept(l, serve)
		return l, nil
	}
}

func (e *Edge) accept(l net.Listener, serve func(*net.TCPConn)) {
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(50 * time.Millisecond) // 例如暫時開不了更多連線
			continue
		}
		if !e.enter() {
			c.Close()
			return
		}
		go func() {
			defer e.conns.Done()
			serve(c.(*net.TCPConn))
		}()
	}
}
