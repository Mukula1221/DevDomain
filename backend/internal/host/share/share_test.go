package share

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/host/view"
	"devdomain/lang"
)

// kit 是一個假的 Caddy 和一組分享，全部只開在 127.0.0.1。
type kit struct {
	t      *testing.T
	s      *Shares
	now    time.Time
	mu     sync.Mutex
	seen   []*http.Request // 真的轉給 Caddy 的
	answer http.HandlerFunc
	ended  []string
}

func open(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, now: time.Now()}
	caddy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k.mu.Lock()
		k.seen = append(k.seen, r)
		answer := k.answer
		k.mu.Unlock()
		if answer != nil {
			answer(w, r)
			return
		}
		fmt.Fprintf(w, "%s %s", r.Host, r.URL)
	}))
	t.Cleanup(caddy.Close)
	k.s = New(Options{
		MaxDomains: 30,
		MaxDevices: 200,
		HTTPSPort:  portOf(t, caddy.URL),
		Addresses:  func() []view.Address { return []view.Address{{IP: "127.0.0.1", Name: "test"}} },
		Rewrites: func(string) map[string]string {
			return map[string]string{"localhost:3000": "shop.localhost", "localhost:5000": "api.shop.localhost", "localhost:7000": "other.localhost"}
		},
		Speaks: func(*http.Request) lang.Code { return lang.Source },
		Ended:  func(x view.Share) { k.mu.Lock(); k.ended = append(k.ended, x.Host); k.mu.Unlock() },
	})
	k.s.now = func() time.Time { k.mu.Lock(); defer k.mu.Unlock(); return k.now }
	k.s.every = 5 * time.Millisecond
	t.Cleanup(k.s.Close)
	return k
}

func portOf(t *testing.T, address string) int {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (k *kit) pass(d time.Duration) { k.mu.Lock(); defer k.mu.Unlock(); k.now = k.now.Add(d) }

func (k *kit) forwarded() []*http.Request {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := k.seen
	k.seen = nil
	return out
}

func (k *kit) share(hosts ...string) view.Link {
	k.t.Helper()
	r := view.ShareRequest{Of: "project:x", For: time.Hour}
	for _, h := range hosts {
		r.Domains = append(r.Domains, view.ShareDomain{Host: h})
	}
	l, err := k.s.Start(r)
	if err != nil {
		k.t.Fatal(err)
	}
	return l
}

// phone 是一台裝置的瀏覽器，自己記 cookie，不跟著轉址。
type phone struct {
	t       *testing.T
	cookies map[string]string
}

func (p *phone) do(method, address string, headers ...string) *http.Response {
	p.t.Helper()
	req, err := http.NewRequest(method, address, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		if req.Header.Set(headers[i], headers[i+1]); headers[i] == "Host" {
			req.Host = headers[i+1]
		}
	}
	for name, value := range p.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { res.Body.Close() })
	for _, c := range res.Cookies() {
		if p.cookies == nil {
			p.cookies = map[string]string{}
		}
		p.cookies[c.Name] = c.Value
	}
	return res
}

func (p *phone) get(address string, headers ...string) (int, string) {
	p.t.Helper()
	res := p.do("GET", address, headers...)
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func base(link string) string {
	u, _ := url.Parse(link)
	return u.Scheme + "://" + u.Host
}

func TestOnlyThoseWithTheLink(t *testing.T) {
	k := open(t)
	link := k.share("shop.localhost", "api.shop.localhost")
	other := k.share("blog.localhost")
	stranger := &phone{t: t}
	page := base(link.URL)
	for _, path := range []string{"/", "/secret?x=1", OpenPath + "nope", OpenPath, "/.devdomain/connect.js"} {
		status, text := stranger.get(page + path)
		if status != http.StatusForbidden || strings.Contains(text, "shop") {
			t.Errorf("%s 得到 %d %q，不能看到內容，也不能看出是哪個專案", path, status, text)
		}
	}
	stranger.cookies = map[string]string{cookieOf(link.ID): "guess", cookieOf("x"): "guess"}
	if status, _ := stranger.get(page); status != http.StatusForbidden {
		t.Errorf("cookie 亂猜的得到 %d", status)
	}

	friend := &phone{t: t}
	res := friend.do("GET", link.URL)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" || res.Header.Get("Referrer-Policy") != "no-referrer" || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("得到 %d %v", res.StatusCode, res.Header)
	}
	c := res.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || strings.Contains(link.URL, c.Value) || c.MaxAge > 3600 {
		t.Errorf("cookie 是 %v，不能跟網址裡的一樣", c)
	}
	if got := k.forwarded(); len(got) != 0 {
		t.Errorf("沒有登入的不能轉給 Caddy，轉了 %d 個", len(got))
	}
	if status, text := friend.get(page + "/cart?a=1%2F2&b"); status != 200 || text != "shop.localhost:"+strconv.Itoa(k.s.o.HTTPSPort)+" /cart?a=1%2F2&b" {
		t.Errorf("得到 %d %q", status, text)
	}
	for _, r := range k.forwarded() {
		if len(r.Cookies()) != 0 {
			t.Errorf("DevDomain 自己的 cookie 不能交給網站：%v", r.Cookies())
		}
	}
	// 同一個分享的另一個網域用同一個 cookie，別的分享不行
	if status, text := friend.get(k.doorOf(link.ID, "api.shop.localhost")); status != 200 || !strings.HasPrefix(text, "api.shop.localhost") {
		t.Errorf("得到 %d %q", status, text)
	}
	if status, _ := friend.get(base(other.URL)); status != http.StatusForbidden {
		t.Errorf("別的分享得到 %d", status)
	}
	friend.cookies[cookieOf(other.ID)] = friend.cookies[cookieOf(link.ID)]
	if status, _ := friend.get(base(other.URL)); status != http.StatusForbidden {
		t.Errorf("拿別的分享的 cookie 換名稱得到 %d", status)
	}
	if n := k.s.List()[0].Seen; n != 1 {
		t.Errorf("看過的裝置有 %d 台", n)
	}
	friend.get(link.URL)
	(&phone{t: t}).get(link.URL)
	if n := k.s.List()[0].Seen; n != 2 {
		t.Errorf("同一台再打開一次不用多算，得到 %d 台", n)
	}
}

func (k *kit) doorOf(id, host string) string {
	k.t.Helper()
	k.s.mu.Lock()
	defer k.s.mu.Unlock()
	for _, x := range k.s.list {
		for _, p := range x.places {
			if x.ID == id && p.host == host {
				return "http://" + p.at
			}
		}
	}
	k.t.Fatalf("沒有分享 %s", host)
	return ""
}

// 借這個 port 只到得了分享的網域，不管請求裡寫什麼。
func TestCannotReachAnythingElse(t *testing.T) {
	k := open(t)
	link := k.share("shop.localhost")
	p := &phone{t: t}
	p.get(link.URL)
	page := base(link.URL)
	want := "shop.localhost:" + strconv.Itoa(k.s.o.HTTPSPort)
	for _, host := range []string{"devdomain.localhost", "localhost:8900", "blog.localhost"} {
		p.get(page+"/", "Host", host)
	}
	p.get(page+"/", "X-DevDomain-To", "port=8900", "X-DevDomain-Token", "x", "X-DevDomain-Share", "y", "X-Forwarded-Host", "devdomain.localhost", "X-Forwarded-For", "127.0.0.1", "Forwarded", "for=127.0.0.1", "X-Real-Ip", "127.0.0.1")
	secret := p.cookies[cookieOf(link.ID)]
	raw := func(text string) string {
		c, err := net.Dial("tcp", strings.TrimPrefix(page, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprintf(c, "%s\r\nCookie: %s=%s\r\nConnection: close\r\n\r\n", text, cookieOf(link.ID), secret)
		b, _ := io.ReadAll(c)
		return string(b)
	}
	raw("GET http://devdomain.localhost/api/state HTTP/1.1\r\nHost: devdomain.localhost")
	if got := raw("CONNECT 127.0.0.1:8900 HTTP/1.1\r\nHost: 127.0.0.1:8900"); strings.HasPrefix(got, "HTTP/1.1 2") {
		t.Errorf("CONNECT 得到 %q", got)
	}
	got := k.forwarded()
	if len(got) != 5 {
		t.Errorf("應該轉了 5 個，得到 %d", len(got))
	}
	for _, r := range got {
		if r.Host != want || r.TLS.ServerName != "shop.localhost" {
			t.Errorf("轉到 %s（%s）", r.Host, r.TLS.ServerName)
		}
		for name := range r.Header {
			if strings.HasPrefix(name, "X-Devdomain-") || strings.HasPrefix(name, "X-Forwarded-") || name == "Forwarded" || name == "X-Real-Ip" {
				t.Errorf("手機送來的 %s 不能留著", name)
			}
		}
	}
}

func TestWhatCannotBeShared(t *testing.T) {
	k := open(t)
	for _, r := range []view.ShareRequest{
		{Domains: []view.ShareDomain{{Host: "devdomain.localhost"}}, For: time.Hour}, {Domains: []view.ShareDomain{{Host: "*.shop.localhost"}}, For: time.Hour}, {For: time.Hour},
		{Domains: []view.ShareDomain{{Host: "shop.localhost"}, {Host: "devdomain.localhost"}}, For: time.Hour}, {Domains: []view.ShareDomain{{Host: "localhost"}}, For: time.Hour}, {Domains: []view.ShareDomain{{Host: "a b"}}, For: time.Hour},
		{Domains: []view.ShareDomain{{Host: "shop.localhost"}}, For: time.Second}, {Domains: []view.ShareDomain{{Host: "shop.localhost"}}, For: 25 * time.Hour},
		{Domains: []view.ShareDomain{{Host: "shop.localhost"}}, For: time.Hour, Address: "0.0.0.0"}, {Domains: []view.ShareDomain{{Host: "shop.localhost"}}, For: time.Hour, Address: "192.0.2.1"},
	} {
		if l, err := k.s.Start(r); err == nil {
			t.Errorf("%+v 不能分享，得到 %+v", r, l)
		}
	}
	if n := len(k.s.List()); n != 0 {
		t.Errorf("沒有成功的不能留著，有 %d 個", n)
	}
}

// 換成 WebSocket 的連線會一直連著，也要一起斷。
func TestEverythingEnds(t *testing.T) {
	for how, end := range map[string]func(k *kit, id string){
		"時間到": func(k *kit, _ string) { k.pass(time.Hour) },
		"按停止": func(k *kit, id string) { k.s.Stop(id) },
		"關掉":  func(k *kit, _ string) { k.s.Close() },
	} {
		k := open(t)
		k.answer = func(w http.ResponseWriter, r *http.Request) {
			c, rw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\nhello")
			rw.Flush()
			io.Copy(io.Discard, c)
		}
		link := k.share("shop.localhost")
		p := &phone{t: t}
		p.get(link.URL)
		at := strings.TrimPrefix(base(link.URL), "http://")
		c, err := net.Dial("tcp", at)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "GET /hmr HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nCookie: %s=%s\r\n\r\n", cookieOf(link.ID), p.cookies[cookieOf(link.ID)])
		r := bufio.NewReader(c)
		c.SetDeadline(time.Now().Add(5 * time.Second))
		if res, err := http.ReadResponse(r, nil); err != nil || res.StatusCode != 101 {
			t.Fatalf("%s：接不起來 %v %v", how, res, err)
		}
		if b := make([]byte, 5); true {
			if _, err := io.ReadFull(r, b); err != nil || string(b) != "hello" {
				t.Fatalf("%s：得到 %q %v", how, b, err)
			}
		}
		end(k, link.ID)
		if _, err := r.ReadByte(); err == nil || strings.Contains(err.Error(), "timeout") {
			t.Errorf("%s：連著的要斷掉，得到 %v", how, err)
		}
		if c, err := net.DialTimeout("tcp", at, time.Second); err == nil {
			c.Close()
			t.Errorf("%s：port 還開著", how)
		}
		if n := len(k.s.List()); n != 0 {
			t.Errorf("%s：還列著 %d 個", how, n)
		}
	}
}

// 電腦睡著時計時器可能不會走，醒來之後第一個請求就要擋。
func TestExpiredBeforeTheTimerNotices(t *testing.T) {
	k := open(t)
	k.s.every = time.Hour
	link := k.share("shop.localhost")
	p := &phone{t: t}
	p.get(link.URL)
	k.pass(time.Hour)
	if status, _ := p.get(base(link.URL)); status != http.StatusForbidden {
		t.Errorf("得到 %d", status)
	}
	if status, _ := (&phone{t: t}).get(link.URL); status != http.StatusForbidden {
		t.Errorf("過期的連結得到 %d", status)
	}
	if n := len(k.forwarded()); n != 0 {
		t.Errorf("轉了 %d 個", n)
	}
}

func TestEndedIsTold(t *testing.T) {
	k := open(t)
	a := k.share("shop.localhost")
	k.s.Stop(a.ID)
	k.share("blog.localhost")
	k.pass(time.Hour)
	for end := time.Now().Add(3 * time.Second); len(k.s.List()) > 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if fmt.Sprint(k.ended) != "[blog.localhost]" {
		t.Errorf("時間到的才要說，使用者自己按的由按的那邊記：%v", k.ended)
	}
}

// 同一個網域再分享一次是延長，手機不用重新掃。
func TestShareAgain(t *testing.T) {
	k := open(t)
	first := k.share("shop.localhost")
	p := &phone{t: t}
	p.get(first.URL)
	k.pass(50 * time.Minute)
	again := k.share("shop.localhost")
	if again.URL != first.URL || again.Until.Sub(first.Until) < 49*time.Minute || len(k.s.List()) != 1 {
		t.Errorf("得到 %+v，原本是 %+v", again, first)
	}
	k.pass(50 * time.Minute)
	if status, _ := p.get(base(first.URL)); status != 200 {
		t.Errorf("延長之後得到 %d", status)
	}
	more := k.share("shop.localhost", "api.shop.localhost")
	if more.ID == first.ID || len(k.s.List()) != 1 {
		t.Errorf("網域不一樣了要重開：%+v", k.s.List())
	}
}

// 只用 http 的網域，Caddy 沒有開在 https。
func TestPlainDomain(t *testing.T) {
	k := open(t)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `%s <a href="http://%s/cart">`, r.Host, r.Host)
	}))
	defer plain.Close()
	l, err := k.s.Start(view.ShareRequest{Of: "site:x", Domains: []view.ShareDomain{{Host: "old.test", HTTP: portOf(t, plain.URL)}}, For: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	p := &phone{t: t}
	p.get(l.URL)
	if status, text := p.get(base(l.URL)); status != 200 || text != fmt.Sprintf(`old.test:%d <a href="%s/cart">`, portOf(t, plain.URL), base(l.URL)) {
		t.Errorf("得到 %d %q", status, text)
	}
}

// 刪掉的網域不能繼續分享。
func TestKeep(t *testing.T) {
	k := open(t)
	link := k.share("shop.localhost")
	k.share("blog.localhost")
	gone := k.s.Keep(func(x view.Share) bool { return x.Host != "shop.localhost" })
	if len(gone) != 1 || gone[0].ID != link.ID || len(k.s.List()) != 1 {
		t.Errorf("關掉 %v，剩下 %v", gone, k.s.List())
	}
	if _, err := net.DialTimeout("tcp", strings.TrimPrefix(base(link.URL), "http://"), time.Second); err == nil {
		t.Error("port 還開著")
	}
	if _, err := k.s.Link(link.ID); err != ErrGone {
		t.Errorf("得到 %v", err)
	}
}
