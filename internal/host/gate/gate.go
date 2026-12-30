// Package gate 把連線轉給現在該接的 server：從 Caddy 來的，還有接手的平常 port。
package gate

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/cors"
	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/lang"
)

// PageHeader 告訴 Caddy 要換成哪一種提示頁。
const PageHeader = "X-DevDomain-Page"

type Gate struct {
	// Speaks 是打開網址的人用的語言。沒有給就是原文
	Speaks func(r *http.Request) lang.Code
	// Wake 在有人要看沒在跑的專案時呼叫，回傳是不是正在啟動。page 是用瀏覽器打開網頁，不是網頁裡的程式在抓資料
	Wake func(at registry.At, page bool) bool
	// Lost 在有人打開不認得的網域，或停掉的 container 時呼叫，可能是剛剛才開的
	Lost func()
	// Behind 說明這個 port 是哪個停著的 container 開的，不是的話是 nil
	Behind func(port int) *lang.Text
	// Console 在收到網頁裡的錯誤時呼叫
	Console func(at registry.At, said []Said)

	registry  *registry.Registry
	httpsPort int
	hosts     []string // 自己新增的網域接到這台電腦時，依序試這幾個位址
	proxy     *httputil.ReverseProxy
	transport *http.Transport
	distant   *http.Transport // 連到別台主機
	trusting  *http.Transport // 連到別台主機，不檢查憑證
	upstream  connSet         // 連到開發 server 的
	uses      uses
	hasV6     bool

	mu     sync.Mutex
	doors  map[int]*door
	closed bool
}

// New 的 listen 是 devdomain-host 開在哪些位址。直接在 Linux 上裝 Docker 時會有橋接網路的位址，有些 server 只開在那裡。
func New(r *registry.Registry, httpsPort int, listen ...string) *Gate {
	hosts := []string{"127.0.0.1", "::1"} // 有些工具只開在 ::1
	for _, h := range listen {
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	g := &Gate{registry: r, httpsPort: httpsPort, hosts: hosts, doors: map[int]*door{}, distant: distantTransport(false), trusting: distantTransport(true)}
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

func (g *Gate) say(r *http.Request, text *lang.Text) string {
	if g.Speaks == nil {
		return text.String()
	}
	return text.In(g.Speaks(r))
}

// Dial 連到這台電腦上的某個 port。
func (g *Gate) Dial(ctx context.Context, port int) (net.Conn, error) {
	return g.dial(context.WithValue(ctx, tripKey{}, &trip{target: g.local(port)}), "tcp", "")
}

// local 是這台電腦上的某個 port。
func (g *Gate) local(port int) (t registry.Target) {
	for _, h := range g.hosts {
		t.Addrs = append(t.Addrs, net.JoinHostPort(h, strconv.Itoa(port)))
	}
	return t
}

// trip 是一個請求要怎麼轉送。
type trip struct {
	target registry.Target
	origin string // 跨網域時，頁面真正的來源
	usual  string // 頁面平常的網址，後端認得的是這個
	inject bool
	port   int       // 自己新增的網域直接接到這台電腦的 port，只負責轉送
	until  time.Time // 伺服器沒有回應時，最多等到什麼時候
}

type tripKey struct{}

func tripOf(ctx context.Context) *trip { return ctx.Value(tripKey{}).(*trip) }

// answeredBy 在回應寫下是誰回的。轉出去的先當成自己回的，對方有回應時 modify 會換成真正的目標。
func answeredBy(w http.ResponseWriter, at control.Served) {
	w.Header().Set(control.ServedHeader, at.String())
}

// ServeHTTP 處理從 Caddy 來的請求。
func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	answeredBy(w, control.Served{})
	if to := r.Header.Get(control.ToHeader); to != "" { // 沒有帶 token 的，進來之前就拿掉了
		r.Header.Del(control.ToHeader)
		g.serveTo(w, r, to)
		return
	}
	switch r.URL.Path {
	case ConnectPath:
		g.serveConnect(w, r, r.Host)
		return
	case ConsolePath:
		g.serveConsole(w, r, g.registry.PageOf(r.Host))
		return
	}
	route := g.hold(r, time.Time{}, func() registry.Route { return g.registry.Route(r.Host) })
	if g.Lost != nil && (route.Kind == registry.Missing || route.Kind == registry.Stopped && route.Target.Container) {
		g.Lost()
	}
	if route.Kind == registry.Missing {
		var list []string
		for _, domain := range g.registry.Domains() {
			list = append(list, config.SecureURL(domain, g.httpsPort))
		}
		w.Header().Set(DetailHeader, strings.Join(list, " "))
	}
	if route.Kind != registry.Found {
		g.page(w, r, r.Host, route)
		return
	}
	if route.Target.Container { // 跟自己新增的網域一樣，內容不能動
		g.send(w, r, &trip{target: route.Target})
		return
	}
	g.forward(w, r, route.Target, "https://"+r.Host, true, time.Time{})
}

// CheckHeader 是提示頁在看好了沒有，要馬上回答。
const CheckHeader = "X-DevDomain-Check"

// hold 找出要接到哪裡。伺服器還沒好的話等一下，最多等到 until。
// 打開網址會自動啟動的專案，網頁裡的程式在抓資料時也等，不然前端好了、後端還沒好的那段時間會出錯。
func (g *Gate) hold(r *http.Request, until time.Time, find func() registry.Route) registry.Route {
	look := func(page bool) registry.Route {
		route := find()
		if route.Kind == registry.Stopped && !route.Target.Container && g.Wake != nil && g.Wake(route.Target.At, page) {
			route.Kind = registry.Starting
		}
		return route
	}
	route := look(isPage(r))
	waits := !until.IsZero() // 使用者設定了「伺服器重開時先等」，沒在跑也要等
	if !waits && !isPage(r) && r.Header.Get(CheckHeader) == "" && route.Kind == registry.Starting {
		until = time.Now().Add(g.registry.WakeWait(route.Target.At))
	}
	for (route.Kind == registry.Starting || (waits && route.Kind == registry.Stopped)) && pause(r.Context(), until) {
		route = look(false)
	}
	return route
}

// serveTo 處理自己新增的網域。要接到哪裡是 Caddy 說的，不是照網域找。
func (g *Gate) serveTo(w http.ResponseWriter, r *http.Request, text string) {
	until := patience(r)
	to, ok := control.ParseTo(text)
	if !ok {
		g.page(w, r, r.Host, registry.Route{Kind: registry.Missing})
		return
	}
	if to.Folder != "" {
		g.serveFolder(w, r, to)
		return
	}
	if to.Project == "" { // 這種網域的 CORS 是使用者自己設定的，內容不能動
		defer g.Using(to.Port)()
		g.send(w, r, &trip{target: g.local(to.Port), port: to.Port, until: until})
		return
	}
	// Host 可能改成目標位址了，使用者打開的是哪個網域要看這裡
	host, scheme := cmp.Or(r.Header.Get("X-Forwarded-Host"), r.Host), cmp.Or(r.Header.Get("X-Forwarded-Proto"), "https")
	if !to.Rule { // 路徑規則接到後端時，頁面還是前端的
		g.registry.Link(host, to.Project, to.Server)
	}
	route := g.hold(r, until, func() registry.Route { return g.registry.RouteTo(to.Project, to.Server) })
	switch {
	case r.URL.Path == ConnectPath:
		g.serveConnect(w, r, host)
	case r.URL.Path == ConsolePath:
		g.serveConsole(w, r, route.Target.At)
	case route.Kind != registry.Found:
		g.page(w, r, host, route)
	default:
		if r.Host == "localhost" && len(route.Target.Addrs) > 0 { // 使用者選了「改成目標位址」，Caddy 不知道現在開在哪個 port
			_, port, _ := net.SplitHostPort(route.Target.Addrs[0])
			r.Host = "localhost:" + port
		}
		g.forward(w, r, route.Target, scheme+"://"+host, scheme == "https", until)
	}
}

// patience 讀出最多等到什麼時候。沒有說就是不等。
func patience(r *http.Request) (until time.Time) {
	text := r.Header.Get(control.WaitHeader)
	r.Header.Del(control.WaitHeader)
	if d, err := config.ParseDuration(text); err == nil && d > 0 {
		until = time.Now().Add(d)
	}
	return until
}

// pause 等一下再試。時間到了，或瀏覽器已經離開，就回傳 false。
func pause(ctx context.Context, until time.Time) bool {
	if !time.Now().Before(until) {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(100 * time.Millisecond):
		return true
	}
}

// forward 轉給 target。self 是這個請求自己的來源，用來分辨是不是跨網域。
func (g *Gate) forward(w http.ResponseWriter, r *http.Request, target registry.Target, self string, secure bool, until time.Time) {
	t := &trip{target: target, inject: secure && isPage(r), until: until}
	if origin := r.Header.Get("Origin"); !strings.EqualFold(origin, self) && g.isLocalOrigin(origin) {
		if cors.Asking(r) {
			cors.Agree(w, r, origin)
			return
		}
		t.origin, t.usual = origin, g.registry.Origin(origin)
	}
	defer g.uses.begin(target.At)()
	g.send(w, r, t)
}

func (g *Gate) send(w http.ResponseWriter, r *http.Request, t *trip) {
	w.Header().Del(control.ServedHeader) // 不拿掉的話，回應會有兩個
	g.proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tripKey{}, t)))
}

// served 是這個請求接到哪裡。
func (t *trip) served() control.Served {
	if remote := t.target.Remote; remote != nil {
		port := cmp.Or(remote.Port(), map[string]string{"http": "80", "https": "443"}[remote.Scheme])
		return control.Served{Target: net.JoinHostPort(remote.Hostname(), port)}
	}
	_, port, _ := net.SplitHostPort(t.target.Addrs[0])
	return control.Served{Target: "localhost:" + port, Branch: t.target.Copy}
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
	res.Header.Set(control.ServedHeader, t.served().String())
	if t.origin != "" {
		cors.Allow(res.Header, t.origin)
	}
	if t.target.Remote != nil {
		comeBack(res.Header, t.target.Remote)
	}
	if t.inject {
		Inject(res, connectTag)
	}
	return nil
}

func (g *Gate) dial(ctx context.Context, network, _ string) (net.Conn, error) {
	d := net.Dialer{Timeout: 3 * time.Second}
	t := tripOf(ctx)
	for {
		var failed error
		for _, addr := range t.target.Addrs {
			c, err := d.DialContext(ctx, network, addr)
			if err == nil {
				return g.upstream.add(c), nil
			}
			failed = errors.Join(failed, err)
		}
		if !pause(ctx, t.until) {
			return nil, failed
		}
	}
}

func (g *Gate) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // 瀏覽器已經斷線了
	}
	t := tripOf(r.Context())
	answeredBy(w, t.served()) // 說明是哪一個連不到
	if t.port != 0 {
		if g.Behind != nil && isPage(r) {
			if why := g.Behind(t.port); why != nil {
				w.Header().Set(DetailHeader, g.say(r, why))
			}
		}
		notice(w, "unreachable", http.StatusBadGateway, g.say(r, lang.T("{targets}沒有回應", fmt.Sprintf("localhost:%d", t.port))))
		return
	}
	if remote := t.target.Remote; remote != nil {
		page, why := whyNot(remote.Host, err)
		reason := g.say(r, why)
		w.Header().Set(DetailHeader, reason)
		notice(w, page, http.StatusBadGateway, reason)
		return
	}
	g.page(w, r, cmp.Or(r.Header.Get("X-Forwarded-Host"), r.Host), registry.Route{Kind: registry.Stopped, Target: registry.Target{At: t.target.At, Container: t.target.Container}})
}

// page 說明為什麼沒有內容。host 是使用者打開的網域。用瀏覽器看的時候，Caddy 會換成好看的提示頁。
func (g *Gate) page(w http.ResponseWriter, r *http.Request, host string, route registry.Route) {
	name, status, text := "missing", http.StatusNotFound, lang.T("沒有設定網域{host}", host)
	switch route.Kind {
	case registry.Stopped:
		name, status, text = "stopped", http.StatusBadGateway, lang.T("{name}未執行", host)
		if lines, failed := g.registry.Failed(route.Target.At); failed {
			name, text = "failed", lang.T("{name}啟動失敗", host)
			w.Header().Set(DetailHeader, registry.OneLine(lines))
		}
		if route.Target.Container {
			name = "container"
		}
	case registry.Off:
		name, status, text = "off", http.StatusServiceUnavailable, lang.T("{name}已暫停", host)
	case registry.Starting:
		name, status, text = "starting", http.StatusServiceUnavailable, lang.T("{name}正在啟動", host)
		if why := g.registry.WaitingFor(route.Target.At); why != nil {
			w.Header().Set(DetailHeader, g.say(r, why))
		}
	}
	notice(w, name, status, g.say(r, text))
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
