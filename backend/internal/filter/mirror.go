package filter

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
)

// mirroredHeader 是複製出去的請求才有的。目標又繞回自己時，不會一直複製下去。程式也可以用它分辨。
const mirroredHeader = "X-Devdomain-Mirrored"

// 複製的那一份為什麼沒有結果。
const (
	MirrorNoAnswer = "no-answer" // 連不到
	MirrorTimeout  = "timeout"   // 等太久
	MirrorTooBig   = "too-big"   // 請求的內容太大，沒有送
	MirrorBusy     = "busy"      // 還在送的太多，沒有送
	MirrorUnsent   = "unsent"    // 伺服器沒有收完就回答了，內容不完整，沒有送
)

// mirrorCost 是每一份至少算用了多少記憶體，同時送的數量才有上限。
const mirrorCost = 64 << 10

type mirror struct {
	name    string // 使用者填的
	target  config.Target
	scheme  string
	timeout time.Duration
	paths   paths
}

func newMirror(o config.Options) *mirror {
	t, err := config.ParseTarget(o.MirrorTarget)
	if !o.Mirror || err != nil {
		return nil
	}
	m := &mirror{name: o.MirrorTarget, target: t, scheme: t.Scheme, timeout: length(o.MirrorTimeout), paths: newPaths(o.MirrorPaths)}
	if m.scheme == "" {
		m.scheme = "http"
	}
	return m
}

// outward 是送複製的請求用的連線。
type outward struct {
	plain  *http.Transport // 不檢查憑證，這台電腦上的伺服器通常是自己簽的
	strict *http.Transport
	h2c    *http.Transport
	held   atomic.Int64 // 正在送的內容加起來多大
}

func newOutward() *outward {
	make := func(anyCert bool) *http.Transport {
		return &http.Transport{
			DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, DisableCompression: true, ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 16, IdleConnTimeout: 30 * time.Second,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: anyCert},
		}
	}
	o := &outward{plain: make(true), strict: make(false), h2c: make(true)}
	o.h2c.Protocols = new(http.Protocols)
	o.h2c.Protocols.SetUnencryptedHTTP2(true)
	return o
}

// duplicate 一邊讓原本的請求讀內容，一邊留一份。讀完了才送出複製的那一份，不會拖慢原本的。
type duplicate struct {
	io.ReadCloser
	f    *Filter
	t    *trip
	like *http.Request // 標頭先複製好，原本的之後會改
	most int64

	mu   sync.Mutex // 伺服器先回答、不收剩下的內容時，finish 的時候還有人在讀
	body []byte
	cost int64
	done bool // 已經送出去，或決定不送了。之後 body 和 cost 不會再改
}

// duplicating 看這個請求要不要複製一份。
func (f *Filter) duplicating(r *http.Request, t *trip) *duplicate {
	if t.quiet || t.site == nil || t.site.mirror == nil || !t.site.mirror.paths.match(r.URL) || r.Header.Get("Upgrade") != "" || r.Header.Get(mirroredHeader) != "" {
		return nil
	}
	f.note(t, func(x *record) { x.mirror = &MirrorUse{Target: t.site.mirror.name} })
	like := r.Clone(context.WithoutCancel(r.Context()))
	d := &duplicate{ReadCloser: r.Body, f: f, t: t, like: like, most: size(t.settings.config.HoldSize)}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.hold(0) && r.Body == http.NoBody {
		d.send()
	}
	return d
}

// hold 先佔好位子，再多收 n 個 byte。放不下就不送了，回傳 false。hold、skip、send 都要先拿到鎖。
func (d *duplicate) hold(n int) bool {
	more := max(mirrorCost, int64(len(d.body)+n)) - d.cost
	if d.f.outward.held.Add(more) <= d.most {
		d.cost += more
		return true
	}
	why := MirrorBusy
	if others := d.f.outward.held.Add(-more) - d.cost; others == 0 {
		why = MirrorTooBig // 只有這一份也放不下
	}
	d.skip(why)
	return false
}

func (d *duplicate) release() { d.f.outward.held.Add(-d.cost) }

func (d *duplicate) skip(why string) {
	d.done, d.body = true, nil
	d.release()
	d.f.note(d.t, func(x *record) { x.mirror.Error, x.mirror.Done = why, true })
}

func (d *duplicate) Read(p []byte) (int, error) {
	n, err := d.ReadCloser.Read(p) // 可能要等很久，不能拿著鎖等
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.done && d.hold(n) {
		d.body = append(d.body, p[:n]...)
		if errors.Is(err, io.EOF) {
			d.send()
		}
	}
	return n, err
}

// finish 在原本的請求做完之後呼叫。
func (d *duplicate) finish() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.done {
		d.skip(MirrorUnsent)
	}
}

func (d *duplicate) send() {
	d.done = true
	if d.t.rec != nil {
		d.f.records.hold(d.t.rec) // 結果通常比原本的晚，等到了才算寫完
	}
	go func() {
		m := d.t.site.mirror
		ctx, cancel := context.WithTimeout(d.like.Context(), m.timeout)
		defer cancel()
		use, began := MirrorUse{Target: m.name, Done: true}, time.Now()
		res, err := d.f.sendTo(ctx, m, d.like, d.body, d.t.settings.config)
		if err == nil {
			use.Status = res.StatusCode
			use.Size, err = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if res.Header.Get("X-DevDomain-Page") != "" { // devdomain-host 說那個 port 沒有開
				use.Status, use.Size, err = 0, 0, errNoAnswer
			}
		}
		use.Millis = millis(time.Since(began))
		switch {
		case err == nil:
		case ctx.Err() != nil:
			use.Error = MirrorTimeout
		default:
			use.Error = MirrorNoAnswer
		}
		d.release()
		if d.t.rec != nil {
			d.f.records.release(d.t.rec, func(x *record) { x.mirror = &use })
		}
	}()
}

var errNoAnswer = errors.New("the mirror target is not running")

// sendTo 把請求送到複製的目標。在這台電腦上的先請 devdomain-host 連，跟 Caddy 一樣，伺服器只開在 ::1 時才連得到。
func (f *Filter) sendTo(ctx context.Context, m *mirror, like *http.Request, body []byte, s config.Settings) (*http.Response, error) {
	send := func(address string, by http.RoundTripper, extra map[string]string) (*http.Response, error) {
		scheme := m.scheme
		if scheme == "h2c" {
			scheme = "http"
		}
		req := &http.Request{
			Method: like.Method, URL: &url.URL{Scheme: scheme, Host: address, Path: like.URL.Path, RawPath: like.URL.RawPath, RawQuery: like.URL.RawQuery, ForceQuery: like.URL.ForceQuery},
			Header: endToEnd(like.Header), Host: like.Host, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body)),
		}
		if len(body) == 0 {
			req.Body = http.NoBody
		}
		if m.target.Public() { // 外部的網站照 Host 分要給哪一個網站
			req.Host = m.target.Host
		}
		for _, name := range []string{control.ToHeader, control.TokenHeader, control.WaitHeader} { // 瀏覽器送的不能當真
			req.Header.Del(name)
		}
		req.Header.Set(mirroredHeader, "1")
		for name, value := range extra {
			req.Header.Set(name, value)
		}
		return by.RoundTrip(req.WithContext(ctx))
	}
	by := f.outward.plain
	switch {
	case m.scheme == "h2c":
		by = f.outward.h2c
	case m.target.Public():
		by = f.outward.strict
	}
	host := m.target.Host
	if m.target.Local {
		host, _ = f.engine.HostAddress(s)
		if m.scheme == "http" && f.engine.HostToken != "" {
			res, err := send(net.JoinHostPort(host, strconv.Itoa(f.engine.HostPort)), by, map[string]string{control.ToHeader: control.To{Port: m.target.Port}.String(), control.TokenHeader: f.engine.HostToken})
			var op *net.OpError
			if !errors.As(err, &op) || op.Op != "dial" { // 只有連不到 devdomain-host 才直接連
				return res, err
			}
		}
	}
	return send(net.JoinHostPort(host, strconv.Itoa(m.target.Port)), by, nil)
}

// 只給下一站看的標頭，不能照抄給另一台。
var hopByHop = []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Content-Length"}

func endToEnd(h http.Header) http.Header {
	out := h.Clone()
	for _, name := range strings.Split(joined(h, "Connection"), ",") {
		out.Del(strings.TrimSpace(name))
	}
	for _, name := range hopByHop {
		delete(out, name)
	}
	return out
}
