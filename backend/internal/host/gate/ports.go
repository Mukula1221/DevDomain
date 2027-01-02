package gate

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
)

// Sync 照 registry 的決定接手或放掉平常的 port，回傳接不了手的。
func (g *Gate) Sync() map[int]bool {
	want := map[int]registry.Port{}
	for _, p := range g.registry.Ports() {
		want[p.Number] = p
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	blocked := map[int]bool{}
	if g.closed {
		return blocked
	}
	for number, d := range g.doors {
		if _, ok := want[number]; !ok {
			d.close()
			delete(g.doors, number)
		}
	}
	for number, plan := range want {
		d := g.doors[number]
		if d == nil {
			if d = g.open(number); d == nil {
				blocked[number] = true
				continue
			}
			g.doors[number] = d
		}
		d.plan.Store(&plan)
	}
	return blocked
}

// Open 看這台電腦的哪些 port 連得到。
func (g *Gate) Open(ctx context.Context, ports []int) []int {
	d := net.Dialer{Timeout: time.Second}
	found := make([]bool, len(ports))
	var wg sync.WaitGroup
	for i, port := range ports {
		wg.Go(func() {
			for _, addr := range g.local(port).Addrs {
				if c, err := d.DialContext(ctx, "tcp", addr); err == nil {
					c.Close()
					found[i] = true
					return
				}
			}
		})
	}
	wg.Wait()
	out := []int{}
	for i, port := range ports {
		if found[i] {
			out = append(out, port)
		}
	}
	return out
}

// door 是一個接手的 port。https 和 http 都從同一個 port 進來。
type door struct {
	gate      *Gate
	plan      atomic.Pointer[registry.Port]
	listeners []net.Listener
	server    *http.Server
	plain     *queue
	conns     connSet // 從瀏覽器連進來的
}

func (g *Gate) open(port int) *door {
	d := &door{gate: g, plain: newQueue()}
	d.plan.Store(&registry.Port{Number: port})
	hosts := []string{"127.0.0.1"}
	if g.hasV6 {
		hosts = append(hosts, "::1") // 瀏覽器會先試 ::1，只開一邊的話會連到別人那裡
	}
	for _, host := range hosts {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			d.stopListening()
			return nil
		}
		d.listeners = append(d.listeners, l)
	}
	for _, l := range d.listeners {
		go d.accept(l)
	}
	d.server = &http.Server{Handler: d, ErrorLog: log.New(io.Discard, "", 0)}
	go d.server.Serve(d.plain)
	return d
}

func (d *door) stopListening() {
	for _, l := range d.listeners {
		l.Close()
	}
}

// close 連瀏覽器那邊的連線也關掉。留著的話，Windows 會以為 port 還有人用。
func (d *door) close() {
	d.stopListening()
	d.plain.Close()
	d.server.Close()
	d.conns.closeAll()
}

func (d *door) accept(l net.Listener) {
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(50 * time.Millisecond) // 例如暫時開不了更多連線
			continue
		}
		go d.sort(d.conns.add(c))
	}
}

// sort 看第一個 byte 分辨。https 的連線一定從 0x16 開始，原封不動交給 Caddy。
func (d *door) sort(c *tracked) {
	r := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(2 * time.Minute)) // 瀏覽器會先開好連線等著用，不會馬上送東西
	first, err := r.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	c.SetReadDeadline(time.Time{})
	if first[0] != 0x16 {
		d.plain.put(buffered{c, r})
		return
	}
	defer c.Close()
	caddy, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(d.gate.httpsPort)), 3*time.Second)
	if err != nil {
		return
	}
	defer caddy.Close()
	done := make(chan struct{})
	go func() {
		io.Copy(caddy, r)
		caddy.(*net.TCPConn).CloseWrite()
		close(done)
	}()
	io.Copy(c, caddy)
	c.CloseWrite()
	<-done
}

// ServeHTTP 處理直接連到平常 port 的 http 請求。
func (d *door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	answeredBy(w, control.Served{})
	plan := d.plan.Load()
	// 只轉用瀏覽器打開的網頁。程式呼叫的 API 轉走的話，瀏覽器會當成跨網域擋下來
	if plan.Redirect != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.Header.Get("Sec-Fetch-Mode") == "navigate" {
		w.Header().Set("Cache-Control", "no-store") // 開關關掉之後要馬上恢復
		http.Redirect(w, r, config.SecureURL(plan.Redirect, d.gate.httpsPort)+r.URL.RequestURI(), http.StatusTemporaryRedirect)
		return
	}
	if len(plan.Target.Addrs) == 0 && plan.Target.Remote == nil {
		d.gate.page(w, r, r.Host, registry.Route{Kind: registry.Stopped})
		return
	}
	d.gate.forward(w, r, plan.Target, "http://"+r.Host, false, time.Time{})
}

// buffered 是已經偷看過第一個 byte 的連線。
type buffered struct {
	*tracked
	r *bufio.Reader
}

func (b buffered) Read(p []byte) (int, error) { return b.r.Read(p) }

// queue 把分好的連線交給 http.Server。
type queue struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newQueue() *queue { return &queue{conns: make(chan net.Conn), done: make(chan struct{})} }

func (q *queue) put(c net.Conn) {
	select {
	case q.conns <- c:
	case <-q.done:
		c.Close()
	}
}

func (q *queue) Accept() (net.Conn, error) {
	select {
	case c := <-q.conns:
		return c, nil
	case <-q.done:
		return nil, net.ErrClosed
	}
}

func (q *queue) Close() error {
	q.once.Do(func() { close(q.done) })
	return nil
}

func (q *queue) Addr() net.Addr { return &net.TCPAddr{} }
