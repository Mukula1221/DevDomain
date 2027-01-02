package edge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

const (
	// 系統先幫忙收著的空間。一次來很多個時，來不及處理的才不會掉。
	// 送的也要開大，不然 macOS 一次最多只能送 9 KB
	udpBuffer   = 1 << 20
	mostWaiting = 64   // 還沒接上目標之前，每個來源最多先留幾個
	mostRefused = 1000 // 記住幾個擋掉的來源
)

// udpDoor 收 UDP 的 port。UDP 沒有連線，用來源的位址分成一段一段。
type udpDoor struct {
	f    *forward
	conn *net.UDPConn
	ctx  context.Context
	stop context.CancelCauseFunc

	mu      sync.Mutex
	flows   map[netip.AddrPort]*datagrams
	refused map[netip.AddrPort]time.Time // 擋掉的。每個封包都記一筆的話，最近的連線會被洗掉
}

// datagrams 是同一個來源的一段來回。
type datagrams struct {
	link *link
	from netip.AddrPort

	mu      sync.Mutex
	to      *net.UDPConn // 還沒接上是 nil
	waiting [][]byte
}

func (f *forward) openUDP(host string, port int) (io.Closer, error) {
	c, err := net.ListenPacket("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	d := &udpDoor{f: f, conn: c.(*net.UDPConn), flows: map[netip.AddrPort]*datagrams{}, refused: map[netip.AddrPort]time.Time{}}
	roomy(d.conn)
	f.mu.Lock()
	d.ctx, d.stop = context.WithCancelCause(f.round)
	f.mu.Unlock()
	go d.run()
	return d, nil
}

// roomy 把收和送的空間都開大。系統不給這麼多也沒關係。
func roomy(c *net.UDPConn) {
	c.SetReadBuffer(udpBuffer)
	c.SetWriteBuffer(udpBuffer)
}

// Close 回答要從同一個 port 送出去，所以 port 關掉時，每一段都要跟著結束。
func (d *udpDoor) Close() error {
	d.stop(lang.T("port 已變更"))
	return d.conn.Close()
}

func (d *udpDoor) run() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := d.conn.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if g := d.flow(from); g != nil {
			g.link.sent.Add(int64(n))
			g.link.touch()
			g.send(buf[:n])
		}
	}
}

// flow 找出這個來源的那一段，沒有就開一段新的。不收的回傳 nil。
func (d *udpDoor) flow(from netip.AddrPort) *datagrams {
	d.mu.Lock()
	defer d.mu.Unlock()
	if g := d.flows[from]; g != nil {
		return g
	}
	s := d.f.now.Load()
	if d.f.refuses(s, from) != nil && time.Since(d.refused[from]) < s.patience() {
		return nil
	}
	l := d.f.begin(s, from)
	if l == nil {
		if len(d.refused) >= mostRefused {
			clear(d.refused)
		}
		d.refused[from] = time.Now()
		return nil
	}
	if !d.f.edge.enter() {
		d.f.finish(s, l, errClosed, false)
		return nil
	}
	l.round = d.ctx
	g := &datagrams{link: l, from: from}
	d.flows[from] = g
	go func() {
		defer d.f.edge.conns.Done()
		why, bad := d.serve(s, g)
		d.mu.Lock()
		delete(d.flows, from) // 要先拿掉，再來的才會開新的一段
		d.mu.Unlock()
		d.f.finish(s, l, why, bad)
	}()
	return g
}

// send 送給目標。還沒接上就先留著。
func (g *datagrams) send(b []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.to != nil {
		g.to.Write(b) // UDP 本來就可能送不到
	} else if len(g.waiting) < mostWaiting {
		g.waiting = append(g.waiting, bytes.Clone(b))
	}
}

func (g *datagrams) start(to *net.UDPConn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, b := range g.waiting {
		to.Write(b)
	}
	g.to, g.waiting = to, nil
}

// patience 是多久沒有動靜就結束。
func (s *setup) patience() time.Duration {
	if s.idle > 0 {
		return s.idle
	}
	return config.UDPIdle
}

// serve 把目標的回答送回原本的來源，到這一段結束為止。
func (d *udpDoor) serve(s *setup, g *datagrams) (why *lang.Text, bad bool) {
	to, t, err := d.f.connectUDP(s, g.link)
	if err != nil {
		return g.link.why(err), true
	}
	defer to.Close()
	defer context.AfterFunc(d.ctx, func() { to.SetReadDeadline(time.Now()) })()
	var out sink = direct{answer{d.conn, g.from}}
	if s.delay > 0 {
		slow := newLate(answer{d.conn, g.from}, s.delay, d.ctx.Done()) // port 放掉之後就送不出去了，不用再等
		defer slow.finish()
		out = slow
	}
	g.start(to)

	buf := bigBuffers.Get().(*[]byte)
	defer release(buf)
	to.SetReadDeadline(time.Now().Add(s.patience()))
	for {
		n, err := to.Read(*buf)
		switch {
		case d.ctx.Err() != nil:
			return lang.Wrap(context.Cause(d.ctx)), false
		case errors.Is(err, os.ErrDeadlineExceeded):
			left := s.patience() - g.link.quiet()
			if left <= 0 {
				return lang.T("閒置逾時"), false
			}
			to.SetReadDeadline(time.Now().Add(left))
		case errors.Is(err, connectionRefused): // 對方的電腦說那個 port 沒有開。Windows 上收不到
			return d.f.mark(t, err), true
		case err != nil:
			return lang.T("連線中斷"), true
		default:
			g.link.received.Add(int64(n))
			g.link.touch()
			out.write((*buf)[:n])
		}
	}
}

// answer 從收進來的那個 port 送回去。來源看到的位址不一樣的話，不會收。
type answer struct {
	conn *net.UDPConn
	to   netip.AddrPort
}

func (a answer) Write(b []byte) (int, error) { return a.conn.WriteToUDPAddrPort(b, a.to) }

// connectUDP 選一個目標。UDP 沒有真的連線，只有名稱找不到時才會失敗。
func (f *forward) connectUDP(s *setup, l *link) (*net.UDPConn, *target, error) {
	var last error = lang.T("沒有目標")
	for _, t := range f.choose(s, l.source.Addr()) {
		host := t.Host
		if t.Local {
			host = f.edge.o.Hosts()[0] // 看不出有沒有人在聽，只能用第一個
		}
		ctx, cancel := context.WithTimeout(l.round, s.dial)
		var dialer net.Dialer
		c, err := dialer.DialContext(ctx, "udp", net.JoinHostPort(host, strconv.Itoa(t.Port)))
		cancel()
		if err != nil {
			last = f.mark(t, err)
			continue
		}
		f.mu.Lock()
		l.target = t
		t.conns++
		f.mu.Unlock()
		to := c.(*net.UDPConn)
		roomy(to)
		return to, t, nil
	}
	return nil, nil, last
}
