package share

import (
	"crypto/rand"
	"crypto/subtle"
	"html"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strings"

	"devdomain/internal/cors"
	"devdomain/internal/host/gate"
	"devdomain/internal/webtext"
	"devdomain/lang"
)

const (
	// scriptPath 是加進頁面的程式，讓頁面抓別的網域的資料時帶上 cookie。
	scriptPath = "/.devdomain/share.js"
	scriptTag  = `<script src="` + scriptPath + `"></script>`

	cookiePrefix = "dd_share_"
)

// cookieOf 是分享用的 cookie。瀏覽器不分 port，同時分享兩個的話要用不同的名稱。
func cookieOf(id string) string { return cookiePrefix + id }

// door 是一個網域開給手機的 port。
type door struct {
	port   net.Listener
	shares *Shares
	of     *sharing
	place
	server *http.Server
}

func (d *door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if key, ok := strings.CutPrefix(r.URL.Path, OpenPath); ok && r.Method == http.MethodGet && d.enter(w, r, key) {
		return
	}
	// 瀏覽器抓別的網域之前會先問，問的時候不帶 cookie。這裡只說可以問，不會給內容
	if origin := r.Header.Get("Origin"); cors.Asking(r) && d.from(origin) != nil && d.allowed(nil) {
		cors.Agree(w, r, origin)
		return
	}
	if !d.allowed(r) || strings.HasPrefix(r.URL.Path, OpenPath) {
		d.refuse(w, r)
		return
	}
	if r.Method == http.MethodConnect {
		http.Error(w, "DevDomain", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == scriptPath {
		gate.WriteConnect(w, d.away(), true)
		return
	}
	table := d.addresses()
	(&httputil.ReverseProxy{
		Transport: d.shares.transport, ErrorLog: log.New(io.Discard, "", 0),
		Rewrite:        func(p *httputil.ProxyRequest) { d.send(p) },
		ModifyResponse: func(res *http.Response) error { d.receive(res, r, table); return nil },
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			if r.Context().Err() == nil {
				d.say(w, r, http.StatusBadGateway, lang.T("DevDomain 未執行"))
			}
		},
	}).ServeHTTP(w, r)
}

// allowed 看還在不在分享，和是不是打開過連結的裝置。r 是 nil 時只看前面那一項。
func (d *door) allowed(r *http.Request) bool {
	s := d.shares
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.now().Before(d.of.Until) { // 電腦剛睡醒時，計時器可能還沒發現
		return false
	}
	if r == nil {
		return true
	}
	c, err := r.Cookie(cookieOf(d.of.ID))
	return err == nil && d.of.devices[c.Value]
}

// enter 是打開連結的時候。對的話發一個 cookie，再轉到首頁，網址列和瀏覽紀錄就不會留著那段字。
func (d *door) enter(w http.ResponseWriter, r *http.Request, key string) bool {
	if subtle.ConstantTimeCompare([]byte(key), []byte(d.of.key)) != 1 || !d.allowed(nil) {
		return false
	}
	if !d.allowed(r) {
		device := rand.Text()
		s := d.shares
		s.mu.Lock()
		if len(d.of.devices) >= s.o.MaxDevices {
			for old := range maps.Keys(d.of.devices) {
				delete(d.of.devices, old)
				break
			}
		}
		d.of.devices[device] = true
		s.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: cookieOf(d.of.ID), Value: device, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Location", "/")
	w.WriteHeader(http.StatusSeeOther)
	return true
}

func (d *door) refuse(w http.ResponseWriter, r *http.Request) {
	d.say(w, r, http.StatusForbidden, lang.T("這個連結已失效，請在電腦上重新分享"))
}

// say 是手機上看到的說明。不能寫是哪個專案，沒有打開過連結的人也看得到。
func (d *door) say(w http.ResponseWriter, r *http.Request, status int, text *lang.Text) {
	c := lang.Source
	if d.shares.o.Speaks != nil {
		c = d.shares.o.Speaks(r)
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	io.WriteString(w, `<!doctype html><html lang="`+string(c)+`" dir="auto"><meta name="viewport" content="width=device-width"><title>DevDomain</title>`+
		`<style>:root{color-scheme:light dark}body{font:16px/1.6 system-ui,sans-serif;display:grid;place-items:center;min-height:90vh;margin:0;padding:0 24px;text-align:center}</style><p>`+html.EscapeString(text.In(c))+"\n")
}

// from 找出手機上的網址是這次分享的哪個網域。都不是就回傳 nil。
func (d *door) from(origin string) *place {
	i := slices.IndexFunc(d.of.places, func(p place) bool { return origin == "http://"+p.at })
	if i < 0 {
		return nil
	}
	return &d.of.places[i]
}

// addresses 是頁面裡寫的主機，要換成手機上的哪個位址。
func (d *door) addresses() map[string]string {
	out := map[string]string{}
	for _, p := range d.of.places {
		out[p.host], out[p.host+":443"], out[p.real()] = p.at, p.at, p.at
	}
	for from, host := range d.shares.o.Rewrites(d.host) {
		if at, shared := out[host]; shared {
			out[from] = at
		}
	}
	return out
}

// away 是給加進頁面的程式用的：頁面裡寫的主機，加上已經換好的其他網域。
func (d *door) away() map[string]string {
	out := d.addresses()
	for _, p := range d.of.places {
		if p.at != d.at {
			out[p.at] = p.at
		}
	}
	return out
}

// 手機送來的這些不能相信，要拿掉。httputil 已經拿掉 Forwarded 和一部分的 X-Forwarded-。
func untrusted(name string) bool {
	return strings.HasPrefix(name, "X-Devdomain-") || strings.HasPrefix(name, "X-Forwarded-") || name == "X-Real-Ip" || name == "Forwarded"
}

// send 換成跟在電腦上打開時一樣的請求。
func (d *door) send(p *httputil.ProxyRequest) {
	out, h := p.Out, p.Out.Header
	out.URL.Scheme, _, _ = strings.Cut(d.origin, "://")
	out.URL.Host, out.Host, out.URL.RawQuery = d.real(), d.real(), p.In.URL.RawQuery
	for name := range h {
		if untrusted(name) {
			delete(h, name)
		}
	}
	h.Set("Accept-Encoding", "identity") // 壓縮過的內容改不了
	// 瀏覽器只有在 https 和 localhost 才會說自己在打開網頁，DevDomain 靠這個決定要不要加程式、要不要自動啟動
	if h.Get("Sec-Fetch-Dest") == "" && p.In.Method == http.MethodGet && strings.Contains(h.Get("Accept"), "text/html") {
		h.Set("Sec-Fetch-Dest", "document")
		h.Set("Sec-Fetch-Mode", "navigate")
	}
	if page := d.from(h.Get("Origin")); page != nil {
		h.Set("Origin", page.origin)
	}
	for _, page := range d.of.places {
		if rest, ok := strings.CutPrefix(h.Get("Referer"), "http://"+page.at); ok && (rest == "" || rest[0] == '/') {
			h.Set("Referer", page.origin+rest)
			break
		}
	}
	h.Del("Cookie")
	for _, c := range p.In.Header.Values("Cookie") {
		if c = cookiesBack(c); c != "" {
			h.Add("Cookie", c)
		}
	}
}

// 這些標頭裡會有網址。
var withAddress = []string{"Location", "Content-Location", "Refresh", "Link", "Access-Control-Allow-Origin"}

// receive 換成手機用得到的回應。asked 是手機送來的請求。
func (d *door) receive(res *http.Response, asked *http.Request, table map[string]string) {
	h := res.Header
	for _, name := range withAddress {
		for i, v := range h[name] {
			h[name][i] = string(swap([]byte(v), table))
		}
	}
	for _, name := range []string{"Content-Security-Policy", "Content-Security-Policy-Report-Only"} {
		for i, v := range h[name] {
			h[name][i] = policy(v, table)
		}
	}
	for _, name := range []string{"Strict-Transport-Security", "Alt-Svc"} { // 手機上只有 http
		h.Del(name)
	}
	for i, v := range h["Set-Cookie"] {
		h["Set-Cookie"][i] = cookieOut(v)
	}
	// 頁面抓別的網域時會帶 cookie，這時候回 * 瀏覽器不收
	if origin := asked.Header.Get("Origin"); h.Get("Access-Control-Allow-Origin") != "" && d.from(origin) != nil && origin != "http://"+d.at {
		if v := h.Get("Access-Control-Allow-Origin"); v == "*" || v == origin {
			cors.Allow(h, origin)
		}
	}
	if res.Body == nil || res.Body == http.NoBody || res.StatusCode == http.StatusSwitchingProtocols || res.StatusCode == http.StatusPartialContent || h.Get("Content-Encoding") != "" || !webtext.Is(h.Get("Content-Type")) {
		return
	}
	webtext.Changed(h)
	res.ContentLength = -1
	page := strings.HasPrefix(strings.ToLower(h.Get("Content-Type")), "text/html")
	body := &swapper{ReadCloser: res.Body, to: table}
	for _, p := range d.of.places {
		if page && p.at != d.at {
			body.others = append(body.others, "//"+p.at)
		}
	}
	res.Body = body
	if body.others != nil {
		gate.Inject(res, scriptTag)
	}
}
