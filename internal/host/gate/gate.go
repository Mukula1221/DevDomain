// Package gate 把連線轉給現在該接的 server：從 Caddy 來的，還有接手的平常 port。
package gate

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/internal/host/registry"
)

// PageHeader 告訴 Caddy 要換成哪一種提示頁。
const PageHeader = "X-DevDomain-Page"

type Gate struct {
	registry  *registry.Registry
	httpsPort int
	proxy     *httputil.ReverseProxy
	transport *http.Transport
	distant   *http.Transport // 連到別台主機
	trusting  *http.Transport // 連到別台主機，不檢查憑證
	upstream  connSet         // 連到開發 server 的
	hasV6     bool

	mu     sync.Mutex
	doors  map[int]*door
	closed bool
}

func New(r *registry.Registry, httpsPort int) *Gate {
	g := &Gate{registry: r, httpsPort: httpsPort, doors: map[int]*door{}, distant: distantTransport(false), trusting: distantTransport(true)}
	g.transport = &http.Transport{
		DialContext: g.dial, DisableCompression: true, MaxIdleConnsPerHost: 64, IdleConnTimeout: 90 * time.Second,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // 對方是這台電腦上的開發 server，憑證通常是自己簽的
	}
	g.proxy = &httputil.ReverseProxy{
		Transport: g, Rewrite: rewrite, ModifyResponse: modify, ErrorHandler: g.fail,
		ErrorLog: log.New(io.Discard, "", 0), // 瀏覽器中途關掉頁面也會記一筆，沒有參考價值
	}
	if l, err := net.Listen("tcp", "[::1]:0"); err == nil {
		g.hasV6 = true
		l.Close()
	}
	return g
}

// trip 是一個請求要怎麼轉送。
type trip struct {
	target registry.Target
	origin string // 跨網域時，頁面真正的來源
	usual  string // 頁面平常的網址，後端認得的是這個
	inject bool
}

type tripKey struct{}

func tripOf(ctx context.Context) *trip { return ctx.Value(tripKey{}).(*trip) }

// ServeHTTP 處理從 Caddy 來的請求。
func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == ConnectPath {
		g.serveConnect(w, r)
		return
	}
	route := g.registry.Route(r.Host)
	if route.Kind == registry.Missing {
		var list []string
		for _, domain := range g.registry.Domains() {
			list = append(list, g.address(domain))
		}
		w.Header().Set(DetailHeader, strings.Join(list, " "))
	}
	if route.Kind != registry.Found {
		page(w, r, route.Kind)
		return
	}
	g.forward(w, r, route.Target, "https://"+r.Host, true)
}

// address 是網域的網址。https 不是開在 443 時要帶 port。
func (g *Gate) address(domain string) string {
	if g.httpsPort != 443 {
		domain += ":" + strconv.Itoa(g.httpsPort)
	}
	return "https://" + domain
}

// forward 轉給 target。self 是這個請求自己的來源，用來分辨是不是跨網域。
func (g *Gate) forward(w http.ResponseWriter, r *http.Request, target registry.Target, self string, secure bool) {
	t := &trip{target: target, inject: secure && isPage(r)}
	if origin := r.Header.Get("Origin"); !strings.EqualFold(origin, self) && isLocalOrigin(origin) {
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			preflight(w, r, origin)
			return
		}
		t.origin, t.usual = origin, g.registry.Origin(origin)
	}
	g.proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tripKey{}, t)))
}

func rewrite(p *httputil.ProxyRequest) {
	t := tripOf(p.In.Context())
	if t.target.Remote != nil {
		p.SetURL(t.target.Remote) // Host 也會換成那台主機的，不然它不知道要給哪個網站
	} else {
		p.Out.URL.Scheme, p.Out.URL.Host = "http", t.target.Addrs[0]
		if t.target.TLS {
			p.Out.URL.Scheme = "https"
		}
		p.Out.Host = p.In.Host
		for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
			if v, ok := p.In.Header[h]; ok { // Caddy 加的要留著。沒有的不要多加，跟直接連才會一樣
				p.Out.Header[h] = v
			}
		}
	}
	p.Out.URL.RawQuery = p.In.URL.RawQuery // 預設會拿掉看不懂的參數，這裡要原封不動
	if t.origin != "" {
		p.Out.Header.Set("Origin", t.usual)
		if rest, ok := strings.CutPrefix(p.In.Header.Get("Referer"), t.origin); ok {
			p.Out.Header.Set("Referer", t.usual+rest)
		}
	}
	if t.inject {
		p.Out.Header.Set("Accept-Encoding", "identity") // 壓縮過的內容改不了
	}
}

func modify(res *http.Response) error {
	t := tripOf(res.Request.Context())
	if t.origin != "" {
		allow(res.Header, t.origin)
	}
	if t.target.Remote != nil {
		comeBack(res.Header, t.target.Remote)
	}
	if t.inject {
		inject(res)
	}
	return nil
}

func (g *Gate) dial(ctx context.Context, network, _ string) (net.Conn, error) {
	d := net.Dialer{Timeout: 3 * time.Second}
	var failed error
	for _, addr := range tripOf(ctx).target.Addrs {
		c, err := d.DialContext(ctx, network, addr)
		if err == nil {
			return g.upstream.add(c), nil
		}
		failed = errors.Join(failed, err)
	}
	return nil, failed
}

func (g *Gate) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // 瀏覽器已經斷線了
	}
	if remote := tripOf(r.Context()).target.Remote; remote != nil {
		reason := whyNot(remote.Host, err)
		w.Header().Set(DetailHeader, reason)
		notice(w, "away", http.StatusBadGateway, reason)
		return
	}
	page(w, r, registry.Stopped)
}

// page 說明為什麼沒有內容。經過 Caddy 時會換成好看的提示頁。
func page(w http.ResponseWriter, r *http.Request, kind registry.Kind) {
	name, status, text := "missing", http.StatusNotFound, "沒有 "+r.Host+" 這個網域"
	switch kind {
	case registry.Stopped:
		name, status, text = "stopped", http.StatusBadGateway, r.Host+" 沒有在跑"
	case registry.Off:
		name, status, text = "off", http.StatusServiceUnavailable, r.Host+" 暫停中"
	case registry.Starting:
		name, status, text = "starting", http.StatusServiceUnavailable, r.Host+" 正在啟動"
	}
	notice(w, name, status, text)
}

func notice(w http.ResponseWriter, name string, status int, text string) {
	h := w.Header()
	h.Set(PageHeader, name)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintln(w, "DevDomain: "+text)
}

// Close 放掉所有 port，再把連到開發 server 的連線正常關掉。
// 直接結束的話，開發 server 會收到連線錯誤，沒有處理的 server 會整個停掉。
func (g *Gate) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	for _, d := range g.doors {
		d.stopListening()
	}
	for _, t := range []*http.Transport{g.transport, g.distant, g.trusting} {
		t.CloseIdleConnections()
	}
	g.upstream.finish(time.Second)
	for port, d := range g.doors {
		d.close()
		delete(g.doors, port)
	}
}
