// Package share 暫時把網域開給同一個網路的裝置看，例如手機。
// 一個網域開一個 port，收到之後轉給這台電腦的 Caddy。只有打開過連結的裝置看得到，時間到就關掉。
package share

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/view"
	"devdomain/internal/qr"
	"devdomain/lang"
)

const (
	// OpenPath 後面接那段猜不到的字，就是給手機打開的連結。
	OpenPath = "/.devdomain/open/"

	// Shortest 和 Longest 是可以分享多久。
	Shortest = time.Minute
	Longest  = 24 * time.Hour
)

type Options struct {
	HTTPSPort  int
	Addresses  func() []view.Address
	Rewrites   func(host string) map[string]string // 這個網域的頁面裡，localhost:5000 是哪個網域
	Speaks     func(r *http.Request) lang.Code
	Ended      func(view.Share) // 時間到的時候呼叫
	MaxDomains int              // 一次最多分享幾個網域，來自 projects.json 的 shareDomains
	MaxDevices int              // 一個連結最多記住幾台裝置，連結一直重複打開時不能無限增加，來自 shareDevices
}

// Shares 是正在分享的。只放在記憶體，程式停掉就全部關掉。
type Shares struct {
	o         Options
	transport *http.Transport
	now       func() time.Time
	every     time.Duration // 多久看一次時間到了沒

	mu     sync.Mutex
	list   []*sharing
	closed bool
}

type sharing struct {
	view.Share
	key     string          // 連結裡的那段字
	devices map[string]bool // 打開過連結的裝置，用 cookie 認
	places  []place         // 開始分享之後就不會再改
	doors   []*door
	end     context.CancelFunc
}

// place 是一個網域平常的來源，和在手機上的位址。
type place struct {
	host   string // shop.localhost
	origin string // https://shop.localhost
	at     string // 192.168.1.5:50123
}

// real 是平常的主機，帶 port。
func (p place) real() string { _, host, _ := strings.Cut(p.origin, "://"); return host }

func New(o Options) *Shares {
	return &Shares{o: o, now: func() time.Time { return time.Now().Round(0) }, every: time.Second, // 拿掉單調時鐘，電腦睡眠的時間也要算
		transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) { // 不管是哪個網域，都是這台電腦上的 Caddy
				_, port, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
			},
			// 憑證是 Caddy 自己簽的。開在 127.0.0.1，別台電腦冒充不了
			TLSClientConfig:    &tls.Config{InsecureSkipVerify: true},
			DisableCompression: true, MaxIdleConnsPerHost: 32, IdleConnTimeout: 90 * time.Second,
		}}
}

// Start 開始分享。已經在分享同樣的網域時是延長，手機不用重新掃。
func (s *Shares) Start(r view.ShareRequest) (view.Link, error) {
	domains, err := s.check(&r)
	if err != nil {
		return view.Link{}, err
	}
	hosts := make([]string, len(domains))
	for i, d := range domains {
		hosts[i] = d.Host
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return view.Link{}, net.ErrClosed
	}
	until := s.now().Add(r.For)
	for _, x := range slices.Clone(s.list) {
		if x.Address == r.Address && slices.Equal(x.Hosts, hosts) {
			x.Of, x.Until = r.Of, until
			return x.link(), nil
		}
		if slices.ContainsFunc(x.Hosts, func(h string) bool { return slices.Contains(hosts, h) }) {
			s.remove(x)
		}
	}
	ctx, end := context.WithCancel(context.Background())
	x := &sharing{Share: view.Share{ID: rand.Text()[:8], Of: r.Of, Host: hosts[0], Hosts: hosts, Address: r.Address, Until: until}, key: rand.Text(), devices: map[string]bool{}, end: end}
	var listeners []net.Listener
	for _, d := range domains {
		l, err := net.Listen("tcp4", net.JoinHostPort(r.Address, "0"))
		if err != nil {
			end()
			for _, l := range listeners {
				l.Close()
			}
			return view.Link{}, lang.T("無法在{address}使用 port：{why}", r.Address, err)
		}
		listeners, x.places = append(listeners, l), append(x.places, place{d.Host, s.origin(d), l.Addr().String()})
	}
	for i, l := range listeners { // 每個網域的位址都知道了才能開始，頁面裡的網址才換得到
		d := &door{shares: s, of: x, place: x.places[i], port: l}
		d.server = &http.Server{Handler: d, BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: log.New(io.Discard, "", 0)}
		x.doors = append(x.doors, d)
		go d.server.Serve(l)
	}
	s.list = append(s.list, x)
	go s.watch(ctx, x, s.every)
	return x.link(), nil
}

// check 看能不能分享，順便填好位址。
func (s *Shares) check(r *view.ShareRequest) (domains []view.ShareDomain, err error) {
	if r.For < Shortest || r.For > Longest {
		return nil, lang.T("必須介於{min}到{max}", config.Amount("1m"), config.Amount("24h"))
	}
	if len(r.Domains) == 0 || len(r.Domains) > s.o.MaxDomains {
		return nil, lang.T("一次最多分享{most}個網域", s.o.MaxDomains)
	}
	for _, d := range r.Domains {
		name, err := config.NormalizeDomain(d.Host)
		if err != nil {
			return nil, err
		}
		if name == config.ReservedDomain || name == "localhost" || strings.HasPrefix(name, "*") {
			return nil, lang.T("無法分享{domain}", name)
		}
		if !slices.ContainsFunc(domains, func(x view.ShareDomain) bool { return x.Host == name }) {
			domains = append(domains, view.ShareDomain{Host: name, HTTP: d.HTTP})
		}
	}
	if r.Address == "" {
		list := s.o.Addresses()
		if len(list) == 0 {
			return nil, ErrNoNetwork
		}
		r.Address = list[0].IP
	}
	if !config.ShareAddress(r.Address) {
		return nil, lang.T("{address}不是這台電腦的位址", r.Address)
	}
	return domains, nil
}

// origin 是這個網域在電腦上的來源。
func (s *Shares) origin(d view.ShareDomain) string {
	if d.HTTP != 0 {
		return config.PlainURL(d.Host, d.HTTP)
	}
	return config.SecureURL(d.Host, s.o.HTTPSPort)
}

// ErrNoNetwork 是沒有連上區域網路。
var ErrNoNetwork = lang.T("這台電腦未連線到區域網路，沒有可供手機連線的位址")

// watch 等時間到。用時鐘算，電腦睡著的時間也算。
func (s *Shares) watch(ctx context.Context, x *sharing, every time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		s.mu.Lock()
		over := !s.now().Before(x.Until) && slices.Contains(s.list, x)
		if over {
			s.remove(x)
		}
		s.mu.Unlock()
		if over {
			if s.o.Ended != nil {
				s.o.Ended(x.Share)
			}
			return
		}
	}
}

// remove 關掉 port，正連著的也斷掉。要先拿 mu。
func (s *Shares) remove(x *sharing) {
	s.list = slices.DeleteFunc(s.list, func(y *sharing) bool { return y == x })
	x.end() // 換成 WebSocket 的連線，http.Server 不管，要靠這個斷
	for _, d := range x.doors {
		d.port.Close() // 剛開始分享就停的話，server 可能還沒接手，不會幫忙關
		d.server.Close()
	}
}

// Stop 停止分享。沒有這一個就回傳 false。
func (s *Shares) Stop(id string) (view.Share, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.list {
		if x.ID == id {
			s.remove(x)
			return x.Share, true
		}
	}
	return view.Share{}, false
}

// Keep 只留下符合的，其他的關掉，回傳關掉的。
func (s *Shares) Keep(ok func(view.Share) bool) (gone []view.Share) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range slices.Clone(s.list) {
		if !ok(x.Share) {
			s.remove(x)
			gone = append(gone, x.Share)
		}
	}
	return gone
}

func (s *Shares) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for _, x := range slices.Clone(s.list) {
		s.remove(x)
	}
	s.transport.CloseIdleConnections()
}

// List 是正在分享的，先開始的在前面。
func (s *Shares) List() []view.Share {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []view.Share{}
	for _, x := range s.list {
		out = append(out, x.now())
	}
	return out
}

// Link 是某一個分享的連結。
func (s *Shares) Link(id string) (view.Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.list {
		if x.ID == id {
			return x.link(), nil
		}
	}
	return view.Link{}, ErrGone
}

// ErrGone 是已經沒有在分享了。
var ErrGone = lang.T("已停止分享")

func (x *sharing) now() view.Share {
	out := x.Share
	out.Seen = len(x.devices)
	return out
}

func (x *sharing) link() view.Link {
	l := view.Link{Share: x.now(), URL: "http://" + x.places[0].at + OpenPath + x.key}
	if code, err := qr.Encode(l.URL); err == nil { // 網址不會超過，走不到放不下的時候
		l.Size, l.Path = code.Size(), code.Path()
	}
	return l
}
