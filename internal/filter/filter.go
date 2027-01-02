// Package filter 是中間層，夾在 Caddy 的外層和內層中間，做官方版 Caddy 沒有的事：
// 記錄完整內容、重送、假回應、模擬網路、限制次數、快取、複製請求、取代文字、自訂錯誤頁。
// 只有用到這些功能的網域才會經過，怎麼接在 internal/caddy/caddyfile/filter.go。
package filter

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/events"
	"devdomain/internal/filter/journal"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// checkHeader 是提示頁在問伺服器開了沒，不是使用者送的。
const checkHeader = "X-Devdomain-Check"

// ownPath 底下是 DevDomain 加進網頁的程式在用，不是網站的內容，例如送回瀏覽器的錯誤。
const ownPath = "/.devdomain/"

type Filter struct {
	engine  *engine.Engine
	proxy   *httputil.ReverseProxy
	server  *http.Server
	records records
	queries queries
	why     atomic.Pointer[lang.Text] // 為什麼停止記錄，沒有停是 nil
	cache   cache
	outward *outward

	mu  sync.Mutex
	now *settings
}

func New(e *engine.Engine) *Filter {
	f := &Filter{engine: e, outward: newOutward()}
	f.proxy = &httputil.ReverseProxy{
		Transport: newForwarder(e.InnerSocket()), Rewrite: rewrite, ModifyResponse: f.modify, ErrorHandler: f.fail,
		FlushInterval: -1,                         // 分段送的內容收到就往下送
		ErrorLog:      log.New(io.Discard, "", 0), // 瀏覽器中途關掉頁面也會記一筆，沒有參考價值
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true) // gRPC 用的
	// 標頭的大小外層已經擋過了
	f.server = &http.Server{Handler: f, Protocols: protocols, MaxHeaderBytes: 64 << 20}
	// 還沒讀到設定之前什麼都不刪，使用者可能選了不刪除
	limits := limitsOf(config.DefaultSettings())
	limits.Hold, limits.Total = 0, 0
	f.records.journal = journal.Open(journal.Options{
		Dir: e.CaptureDir(), Limits: limits, Interrupted: interrupted, Failed: f.stopped,
		Report: func(err error) {
			e.Note(context.Background(), events.Event{Kind: events.App, Bad: true, Say: reasonOf(err)})
		},
	})
	f.look()
	return f
}

// stopped 是寫不進檔案了。網站照常，只是不再記錄。
func (f *Filter) stopped(err error) {
	why := reasonOf(err)
	f.why.Store(why)
	f.records.abandon()
	ctx := context.Background()
	f.engine.Note(ctx, events.Event{Kind: events.App, Bad: true, Say: lang.T("已停止記錄完整內容：{why}", why)})
	if err := f.engine.Watch(ctx, func(all engine.Watching) { clear(all) }); err != nil {
		log.Printf("stop recording: %v", err) // 已經不記了，只是請求還會經過中間層
	}
}

// reasonOf 把作業系統的英文換成看得懂的。
func reasonOf(err error) *lang.Text {
	var said *lang.Text
	switch {
	case errors.As(err, &said):
		return said
	case errors.Is(err, syscall.ENOSPC):
		return lang.T("磁碟空間不足")
	}
	return lang.T("無法寫入磁碟（{why}）", err)
}

// Stopped 是為什麼停止記錄，沒有停是 nil。
func (f *Filter) Stopped() *lang.Text { return f.why.Load() }

// Resume 在使用者再按一次「記錄完整內容」時呼叫，從新的檔案開始記。
func (f *Filter) Resume() {
	f.why.Store(nil)
	f.records.journal.Resume()
}

// Listen 要在 Caddy 啟動之前呼叫，不然用到中間層的網域一開始會打不開。
func (f *Filter) Listen() (net.Listener, error) {
	socket := f.engine.FilterSocket()
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) { // 上次沒有正常結束時會留著
		return nil, err
	}
	return net.Listen("unix", socket)
}

// Serve 一直執行到 Close。
func (f *Filter) Serve(l net.Listener) error {
	if err := f.server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (f *Filter) Close() error {
	err := f.server.Close()
	f.records.stop()
	return errors.Join(err, f.records.journal.Close())
}

// trip 是一個請求經過中間層的過程。
type trip struct {
	settings *settings
	site     *site    // 專案自動的網域是 nil
	network  *network // 這個請求要不要模擬網路，不用是 nil
	rec      *record  // 沒有在記是 nil
	asked    bool     // 請求的內容已經記好了
	plain    bool     // 請伺服器不要壓縮
	quiet    bool     // 壓力測試的，不要留下痕跡
}

type tripKey struct{}

func tripOf(ctx context.Context) *trip { return ctx.Value(tripKey{}).(*trip) }

func (f *Filter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 外層寫的是「網域的編號 請求的編號 瀏覽器用的協定 TLS 版本」，沒有用 https 時沒有最後一個
	told := strings.Fields(r.Header.Get(caddy.SiteHeader) + " - - - -")
	r.Header.Del(caddy.SiteHeader)
	dropVia(r.Header)
	if r.ProtoMajor == 1 {
		// 不打開的話，Go 會先把請求的內容收完才開始送回應。伺服器還沒收完就先回答時，瀏覽器會等不到
		if err := http.NewResponseController(w).EnableFullDuplex(); err != nil {
			f.fail(w, r, err)
			return
		}
	}
	if r.Body != http.NoBody {
		// ReverseProxy 會在回應結束之前先關掉內容，Go 這時候會把剩下的讀完丟掉。瀏覽器還沒送完的話，回應就送不出去。
		// 回應送完之後 http.Server 會自己關
		body := r.Body
		r.Body = io.NopCloser(body)
		defer func() {
			// 要斷線時 http.Server 也會先等剩下的內容送完。設成已經逾時再關，才會馬上斷
			if p := recover(); p != nil {
				http.NewResponseController(w).SetReadDeadline(time.Now())
				body.Close()
				panic(p)
			}
		}()
	}
	now := f.look()
	t := &trip{settings: now, quiet: r.Header.Get(caddy.QuietHeader) != ""}
	r.Header.Del(caddy.QuietHeader)
	if r.Header.Get(checkHeader) == "" { // 提示頁的檢查直接往下送，不然會問不到伺服器開了沒
		t.site = now.siteFor(told[0], r)
		host, _ := accesslog.SplitHost(r.Host)
		if of, watched, ok := now.watching.Find(told[0], host); ok && !t.quiet && !watched.Over(time.Now()) {
			rec := &record{
				id: told[1], of: of, proto: told[2], started: time.Now(), method: r.Method, host: r.Host, uri: r.RequestURI, ip: now.here.From(r.Header.Get("X-Forwarded-For")), asked: withHost(r),
			}
			if strings.HasPrefix(told[3], "tls") {
				rec.tls = told[3]
			}
			t.rec = f.records.begin(rec)
		}
	}
	f.run(w, r, t)
}

// withHost 是請求全部的標頭。Go 把 Host 另外放。
func withHost(r *http.Request) http.Header {
	h := r.Header.Clone()
	h.Set("Host", r.Host)
	return h
}

func (f *Filter) run(w http.ResponseWriter, r *http.Request, t *trip) {
	r = r.WithContext(context.WithValue(r.Context(), tripKey{}, t))
	raw := w
	if t.site != nil && t.site.network != nil && t.site.network.paths.match(r.URL) {
		t.network = t.site.network
		if t.network.up != nil && r.Body != http.NoBody {
			r.Body = &slowReader{r.Body, r.Context(), t.network.up}
		}
		if t.network.down != nil {
			w = &slowWriter{w, r.Context(), t.network.down}
		}
	}
	var ahead *early
	if t.rec != nil {
		if r.Body != http.NoBody && !t.asked {
			r.Body = &listener{r.Body, &f.records, t.rec}
		}
		out := &recorder{ResponseWriter: w, records: &f.records, rec: t.rec}
		w = out
		ctx := r.Context()
		defer func() {
			p := recover()
			if limit := settleLimit; ahead != nil {
				if p != nil {
					limit = brokenLimit
				}
				if !ahead.settle(ctx, limit) { // 全部有多大照瀏覽器說的，才看得出只收到一部分
					f.note(t, func(x *record) { x.request.size = max(x.request.size, r.ContentLength) })
				}
			}
			out.finish(r, p != nil)
			if p != nil {
				panic(p) // 送到一半斷掉時，要讓前面那一段也斷掉，瀏覽器才知道內容不完整
			}
		}()
	}
	if t.site != nil && len(t.site.errors) > 0 && strings.Contains(r.Header.Get("Accept"), "text/html") { // 程式要的是 JSON，不能給網頁
		w = &pager{ResponseWriter: w, f: f, r: r, t: t}
	}
	if !f.travel(w, raw, r, t) {
		return
	}
	if t.rec != nil && !t.asked && r.ContentLength > 0 && r.ContentLength <= replayable { // 模擬的延遲過了才開始收，時間才會對
		ahead = readEarly(r.Body)
		r.Body = ahead
	}
	if !f.admit(w, r, t) {
		return
	}
	if d := f.duplicating(r, t); d != nil {
		r.Body = d
		defer d.finish()
	}
	if t.site == nil || len(t.site.replace) == 0 {
		f.reach(w, r, t)
		return
	}
	// 瀏覽器手上的可能是還沒換過的，一律跟伺服器要完整的
	for _, name := range conditions {
		r.Header.Del(name)
	}
	t.plain = true
	s := &swapper{ResponseWriter: w, rules: t.site.replace, most: size(t.settings.config.HoldSize), head: r.Method == http.MethodHead}
	f.reach(s, r, t)
	s.done()
	f.note(t, func(x *record) { x.replaced = s.count })
}

// conditions 是瀏覽器說「我有某一版了」的標頭。伺服器看到之後可能只回 304，沒有內容。
var conditions = []string{"If-None-Match", "If-Modified-Since"}

// reach 找到答案：假回應、存過的，或真的去問伺服器。
func (f *Filter) reach(w http.ResponseWriter, r *http.Request, t *trip) {
	if f.answerMock(w, r, t) {
		return
	}
	k, answered := f.caching(w, r, t)
	switch {
	case answered:
	case k == nil:
		f.proxy.ServeHTTP(w, r)
	default:
		f.proxy.ServeHTTP(k, r)
		k.done()
	}
}

// note 補充記下的這一筆。沒有在記就不用。
func (f *Filter) note(t *trip, change func(*record)) {
	if t.rec != nil {
		f.records.update(t.rec, change)
	}
}

// answer 是中間層自己回答的一行字，不是伺服器的內容。
func (f *Filter) answer(w http.ResponseWriter, r *http.Request, t *trip, by string, status int, text *lang.Text) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set(control.ServedHeader, by)
	t.allow(h, r)
	w.WriteHeader(status)
	io.WriteString(w, "DevDomain: "+text.In(f.engine.Speaks())+"\n")
}

// 外層加的這幾個要照樣往下送，伺服器才知道使用者打開的是哪個網址、從哪裡連來。
var forwarded = []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"}

func rewrite(p *httputil.ProxyRequest) {
	p.Out.URL.Scheme, p.Out.URL.Host = "http", "inner"
	p.Out.URL.RawQuery = p.In.URL.RawQuery // 預設會拿掉看不懂的參數，這裡要原封不動
	p.Out.Host = p.In.Host
	for _, h := range forwarded {
		if v, ok := p.In.Header[h]; ok {
			p.Out.Header[h] = v
		}
	}
	t := tripOf(p.In.Context())
	if t.rec != nil {
		onlyGzip(p.Out.Header)
		p.Out.Header.Del("Sec-WebSocket-Extensions") // 不請伺服器壓縮，訊息才看得懂
	}
	if t.plain && p.Out.Header.Get("Accept-Encoding") != "" {
		p.Out.Header.Set("Accept-Encoding", "identity")
	}
}

// onlyGzip 只留解得開的壓縮方式。
func onlyGzip(h http.Header) {
	const name = "Accept-Encoding"
	asked := strings.Join(h.Values(name), ",")
	if asked == "" {
		return
	}
	h.Set(name, "identity")
	for part := range strings.SplitSeq(strings.ReplaceAll(asked, " ", ""), ",") {
		way, weight, _ := strings.Cut(part, ";q=")
		if n, err := strconv.ParseFloat(weight, 64); strings.EqualFold(way, "gzip") && (err != nil || n > 0) { // 沒有寫就是可以，寫 0 是不要
			h.Set(name, "gzip")
		}
	}
}

func (f *Filter) modify(res *http.Response) error {
	dropVia(res.Header)
	t := tripOf(res.Request.Context())
	t.settings.tell(res.Header)
	if body, ok := res.Body.(io.ReadWriteCloser); ok && res.StatusCode == http.StatusSwitchingProtocols {
		res.Body = f.upgraded(body, res, t)
	}
	if t.site != nil && t.site.Options.Cache && slices.Contains([]string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}, res.Request.Method) && res.StatusCode < 400 {
		f.changed(t, res.Request.URL.Path)
	}
	return nil
}

// upgraded 是換成 WebSocket 之後的連線。
func (f *Filter) upgraded(body io.ReadWriteCloser, res *http.Response, t *trip) io.ReadWriteCloser {
	w := wire{ReadWriteCloser: body}
	if t.rec != nil {
		f.records.answered(t.rec, res.StatusCode, res.Header)
		if strings.EqualFold(res.Header.Get("Upgrade"), "websocket") {
			hear := func(sent bool) *frames {
				return &frames{sent: sent, most: size(t.settings.config.InspectBody), done: func(m message) { f.records.say(t.rec, m) }}
			}
			w.from, w.to = hear(false), hear(true)
		}
	}
	if n := t.network; n != nil && (n.down != nil || n.up != nil) {
		return &slowWire{w, res.Request.Context(), n.down, n.up}
	}
	return &w
}

// tell 說這個回應是從哪裡來的，跟連線記錄用同一種看法。Caddy 自己回答的兩個標頭都沒有。
func (s *settings) tell(h http.Header) {
	up, at := h.Get(caddy.UpHeader), h.Get(control.ServedHeader)
	h.Del(caddy.UpHeader)
	if up != "" || at != "" {
		h.Set(control.ServedHeader, s.here.Served(up, at).String())
	}
}

// dropVia 拿掉前一層 Caddy 加的 Via。後一層還會再加一次，不拿掉的話看起來像多經過一台主機。
func dropVia(h http.Header) {
	all := h["Via"]
	if len(all) == 0 || !strings.HasSuffix(all[len(all)-1], " Caddy") {
		return
	}
	if h["Via"] = all[:len(all)-1]; len(all) == 1 {
		delete(h, "Via")
	}
}

// fail 是連不到內層。Caddy 正在換設定或重新啟動時才會發生。
func (f *Filter) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // 瀏覽器已經斷線了
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadGateway)
	io.WriteString(w, "DevDomain: "+lang.T("Caddy 正在套用設定，請重試").In(f.engine.Speaks())+"\n")
}
