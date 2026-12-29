package filter_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/filter"
	"devdomain/internal/testkit"
	"devdomain/internal/testkit/freeport"
)

// world 是一套完整的服務：真的 Caddy、中間層，和幾個測試用的網域。
type world struct {
	t      *testing.T
	e      *engine.Engine
	f      *filter.Filter
	h1, h2 *http.Client
	roots  *x509.CertPool
	target string // 測試用的伺服器，例如 localhost:12345
}

func open(t *testing.T, target http.Handler) *world {
	t.Helper()
	t.Parallel()
	srv := httptest.NewUnstartedServer(target)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	w := &world{t: t, e: testkit.Open(t, nil), target: "localhost:" + strconv.Itoa(testkit.PortOf(t, srv.URL))}
	pages, err := filepath.Abs("../../pages")
	if err != nil {
		t.Fatal(err)
	}
	w.e.PagesDir = pages
	w.f = testkit.Filter(t, w.e)
	testkit.Start(t, w.e)
	pem, err := os.ReadFile(w.e.Caddy.RootCert())
	w.roots = x509.NewCertPool()
	if err != nil || !w.roots.AppendCertsFromPEM(pem) {
		t.Fatalf("讀不到根憑證：%v", err)
	}
	w.h1, w.h2 = w.client(false), w.client(true)
	return w
}

func (w *world) client(h2 bool) *http.Client {
	t := &http.Transport{DisableCompression: true, ForceAttemptHTTP2: h2, TLSClientConfig: &tls.Config{RootCAs: w.roots}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(addr)
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
	}}
	w.t.Cleanup(t.CloseIdleConnections)
	return &http.Client{Timeout: 20 * time.Second, Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// add 新增一個網域，回傳存好的。
func (w *world) add(domain string, change func(*config.Site)) config.Site {
	w.t.Helper()
	s := config.NewSite()
	s.Domains, s.Targets = []string{domain}, []string{w.target}
	if change != nil {
		change(&s)
	}
	saved, err := w.e.SaveSite(w.t.Context(), engine.SiteInput{Site: s})
	if err != nil {
		w.t.Fatal(err)
	}
	return saved
}

// watch 打開「記下完整內容」。
func (w *world) watch(sites ...config.Site) {
	w.t.Helper()
	err := w.e.Watch(w.t.Context(), func(all engine.Watching) {
		for _, s := range sites {
			all[engine.SiteKey(s.ID)] = engine.Watched{Until: time.Now().Add(time.Hour)}
		}
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) url(domain, path string) string {
	return fmt.Sprintf("https://%s.localhost:%d%s", domain, w.e.HTTPSPort, path)
}

// send 送一個請求。path 直接寫在請求裡，不會被 Go 整理過。
func (w *world) send(c *http.Client, method, domain, path string, body io.Reader, headers ...string) (*http.Response, []byte) {
	w.t.Helper()
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.url(domain, "/"), body)
	if err != nil {
		w.t.Fatal(err)
	}
	req.URL.Path = ""
	req.URL.Opaque = fmt.Sprintf("//%s%s", req.URL.Host, path)
	for i := 0; i < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}
	res, err := c.Do(req)
	if err != nil {
		w.t.Fatalf("%s %s%s：%v", method, domain, path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		b = fmt.Appendf(b, "\n讀到一半：%v", err)
	}
	return res, b
}

// upgrade 換成 WebSocket，回傳連線、讀的那一頭和伺服器的回應。
func (w *world) upgrade(path string, headers ...string) (*tls.Conn, *bufio.Reader, *http.Response) {
	w.t.Helper()
	for tries := 1; ; tries++ {
		c, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", w.e.HTTPSPort), &tls.Config{RootCAs: w.roots, ServerName: "shop.localhost"})
		if err == nil {
			w.t.Cleanup(func() { c.Close() })
			c.SetDeadline(time.Now().Add(15 * time.Second))
			fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: shop.localhost:%d\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n", path, w.e.HTTPSPort)
			for i := 0; i < len(headers); i += 2 {
				fmt.Fprintf(c, "%s: %s\r\n", headers[i], headers[i+1])
			}
			io.WriteString(c, "\r\n")
			from := bufio.NewReader(c)
			var up *http.Response
			if up, err = http.ReadResponse(from, nil); err == nil {
				if up.StatusCode != http.StatusSwitchingProtocols {
					w.t.Fatalf("沒有升級：%+v", up)
				}
				return c, from, up
			}
		}
		if !testkit.CutByReload(err) || tries == 5 {
			w.t.Fatalf("沒有升級：%v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// describe 把瀏覽器看到的全部寫成一段文字，兩個網域才能直接比。
func describe(domain string, res *http.Response, body []byte) string {
	var b strings.Builder
	fmt.Fprintln(&b, res.Status, res.ContentLength, res.TransferEncoding)
	for _, h := range []http.Header{res.Header, res.Trailer} {
		for _, name := range slices.Sorted(maps.Keys(h)) {
			// X-DevDomain-Served 經過中間層才有。Caddy 自己回答的，外層會多加一個 Via，沒有影響
			if name != "Date" && name != "X-Devdomain-Served" && (name != "Via" || h.Get("Server") != "Caddy") {
				fmt.Fprintf(&b, "%s: %q\n", name, h[name])
			}
		}
	}
	// 列出檔案的頁面有每次都不一樣的編號
	tidy := func(s string) string {
		return strings.ReplaceAll(nonce.ReplaceAllString(s, "NONCE"), domain+".localhost", "NAME.localhost")
	}
	text := tidy(string(body))
	if len(text) > 4000 {
		text = fmt.Sprintf("%d bytes %x", len(text), sha256.Sum256([]byte(text)))
	}
	return tidy(b.String()) + text
}

var nonce = regexp.MustCompile(`[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)

// echo 回報收到的全部內容，和幾種特別的回應。
func echo(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/status":
		code, _ := strconv.Atoi(r.URL.RawQuery)
		w.Header().Set("Location", "/next?a=1")
		w.Header().Add("Set-Cookie", "a=1; Path=/")
		w.Header().Add("Set-Cookie", "b=2; HttpOnly")
		w.Header()["ETag"] = []string{`"v1"`}
		w.WriteHeader(code)
		if code != 204 && code != 304 {
			fmt.Fprint(w, "status ", code)
		}
		return
	case "/gzip":
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		io.WriteString(z, strings.Repeat("compressed ", 200))
		z.Close()
		return
	case "/text":
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, strings.Repeat("again and again ", 2000))
		return
	case "/big":
		n, _ := strconv.Atoi(r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/octet-stream")
		for chunk := []byte(strings.Repeat("0123456789abcdef", 4096)); n > 0; n -= len(chunk) {
			if n < len(chunk) {
				chunk = chunk[:n]
			}
			w.Write(chunk)
		}
		return
	case "/plain":
		http.ServeContent(w, r, "a.txt", time.Unix(1766822400, 0), strings.NewReader("0123456789"))
		return
	case "/trailer":
		w.Header().Set("Trailer", "X-Sum")
		io.WriteString(w, "body")
		w.Header().Set("X-Sum", "42")
		return
	case "/untyped":
		w.Header()["Content-Type"] = nil // 伺服器沒有說是什麼類型
		io.WriteString(w, "<h1>hi</h1>")
		return
	case "/early":
		if r.ProtoMajor == 1 {
			http.NewResponseController(w).EnableFullDuplex() // 不打開的話，Go 會先等內容收完
		}
		w.WriteHeader(http.StatusForbidden) // 不收內容就先拒絕
		io.WriteString(w, "no")
		return
	case "/broken":
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, "half")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	case "/hints":
		w.Header().Set("Link", "</a.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		io.WriteString(w, "after hints")
		return
	}
	body, err := io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "%s %s host=%s length=%d %v err=%v\n", r.Method, r.RequestURI, r.Host, r.ContentLength, r.TransferEncoding, err)
	for _, name := range slices.Sorted(maps.Keys(r.Header)) {
		switch name {
		case "Expect": // 用 HTTP/2 時，問的那一層自己處理掉了
			continue
		case "Via": // 經過中間層時，內層用 HTTP/2 收
			fmt.Fprintln(w, "Via:", len(r.Header[name]))
			continue
		}
		fmt.Fprintf(w, "%s: %q\n", name, r.Header[name])
	}
	fmt.Fprintf(w, "%d bytes %x", len(body), sha256.Sum256(body))
}

// 打開和關掉這些功能，網站的行為要一樣。左邊直接接，右邊經過中間層。
func TestSameWithAndWithoutTheFilter(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	closed := fmt.Sprintf("localhost:%d", freeport.Pick(t))
	docs := filepath.Join(w.e.SitesDir, "docs")
	if err := os.MkdirAll(filepath.Join(docs, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs, "a.txt"), []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]func(*config.Site){
		"proxy": func(s *config.Site) {
			rule := func(path string, strip bool, change func(*config.Action)) config.Rule {
				a := config.NewAction()
				a.Targets = []string{w.target}
				change(&a)
				return config.Rule{Path: path, StripPrefix: strip, Action: a}
			}
			s.Rules = []config.Rule{
				rule("/api", true, func(a *config.Action) {}),
				rule("/api/v2", false, func(a *config.Action) { a.Type, a.Body, a.Status = config.TypeRespond, "fixed", 201 }),
				rule("/docs", true, func(a *config.Action) { a.Type, a.Folder, a.Browse = config.TypeFiles, "docs", true }),
				rule("/moved", false, func(a *config.Action) { a.Type, a.RedirectTo = config.TypeRedirect, "https://blog.localhost" }),
				rule("/down", false, func(a *config.Action) { a.Targets = []string{closed} }),
				rule("/pair", false, func(a *config.Action) { a.Targets = []string{closed, w.target} }),
			}
		},
		"options": func(s *config.Site) {
			s.Options.CORS, s.Options.Username, s.Options.MaxBody = true, "dev", "1KB"
			s.Options.PasswordHash = "$2a$04$OzGOBGQkw0IDwQfd4GBUG.bcb.t2A9L4UqoCLMV3wXCQ5kRUeTEAm" // secret
			s.Options.RequestHeaders = []config.HeaderRule{{Op: "add", Name: "X-Add", Value: "1"}, {Op: "remove", Name: "X-Gone"}}
			s.Options.ResponseHeaders = []config.HeaderRule{{Op: "set", Name: "X-New", Value: "yes"}, {Op: "remove", Name: "Etag"}}
		},
		"custom": func(s *config.Site) {
			s.Options.Custom = "respond /health ok\nhandle /only* {\n\theader X-Handled yes\n}\nrewrite /old /new?x=1\nheader X-Custom 1\n@secure protocol https\nheader @secure X-Secure {http.request.tls.server_name}\nhandle_errors 502 {\n\trespond \"mine {err.status_code}\" 502\n}"
			s.Rules = []config.Rule{{Path: "/down", Action: config.Action{Type: config.TypeProxy, Targets: []string{closed}, Scheme: "http"}}}
		},
	}
	for name, change := range kinds {
		w.add(name+"-one", change)
		w.watch(w.add(name+"-two", change))
	}

	compare := func(name string, try func(domain string) string) {
		t.Helper()
		if one, two := try("one"), try("two"); one != two {
			t.Errorf("%s：直接接得到\n%s\n經過中間層得到\n%s", name, one, two)
		}
	}
	both := func(kind, method, path, body string, headers ...string) {
		t.Helper()
		for version, c := range map[string]*http.Client{"HTTP/1.1": w.h1, "HTTP/2": w.h2} {
			compare(fmt.Sprintf("%s %s %s %s", version, kind, method, path), func(which string) string {
				var r io.Reader
				if body != "" {
					r = strings.NewReader(body)
				}
				res, got := w.send(c, method, kind+"-"+which, path, r, headers...)
				if served := res.Header.Get("X-DevDomain-Served"); which == "two" && kind == "proxy" && strings.HasPrefix(path, "/ok") && served != w.target {
					t.Errorf("要寫出是誰回答的，得到 %q", served)
				}
				return describe(kind+"-"+which, res, got)
			})
		}
	}

	for _, path := range []string{"/ok", "/", "/ok//a", "//ok", "/%2F..%2fx/%E4%B8%AD", "/ok?a=1;b=2&c=%zz", "/ok?", "/a%20b?q=%20+", "/ok/../x", "/api/users?x=1", "/api", "/apis", "/api/v2/x", "/docs/", "/docs/sub", "/docs/a.txt", "/docs/none", "/moved/x?a=1", "/pair"} {
		both("proxy", "GET", path, "")
	}
	for _, method := range []string{"HEAD", "DELETE", "OPTIONS", "PURGE"} {
		both("proxy", method, "/ok", "")
	}
	both("proxy", "POST", "/ok", `{"a":1}`, "Content-Type", "application/json", "Cookie", "a=1; b=2", "X-Many", "1", "X-Many", "2", "X-Empty", "")
	both("proxy", "PUT", "/api/big", strings.Repeat("0123456789", 500_000))
	both("proxy", "DELETE", "/ok", "with body")
	both("proxy", "POST", "/early", strings.Repeat("x", 3_000_000))
	for _, code := range []int{200, 201, 204, 302, 304, 401, 404, 500, 503} {
		both("proxy", "GET", fmt.Sprintf("/status?%d", code), "")
	}
	both("proxy", "HEAD", "/status?200", "")
	both("proxy", "GET", "/ok", "", "Accept-Encoding", "gzip")
	both("proxy", "GET", "/gzip", "", "Accept-Encoding", "gzip")
	both("proxy", "GET", "/gzip", "") // Caddy 自己加的，會自己解開
	both("proxy", "GET", "/big?100", "", "Accept-Encoding", "gzip")
	both("proxy", "GET", "/big?5000000", "")
	both("proxy", "GET", "/plain", "", "Range", "bytes=2-5")
	both("proxy", "GET", "/plain", "", "If-Modified-Since", "Sat, 27 Dec 2025 08:00:00 GMT")
	for _, path := range []string{"/trailer", "/untyped", "/hints", "/broken"} {
		both("proxy", "GET", path, "")
	}
	both("proxy", "GET", "/ok", "", "X-Forwarded-For", "10.0.0.9", "X-Forwarded-Proto", "ftp", "Forwarded", "for=10.0.0.9", "Via", "1.1 mine", "X-DevDomain-To", "port/22")
	both("proxy", "GET", "/ok", "", "TE", "trailers")
	both("proxy", "GET", "/down", "", "Accept", "text/html")
	both("proxy", "GET", "/down", "")
	both("proxy", "GET", "/down", "", "X-DevDomain-Check", "1", "Accept", "text/plain")

	login := []string{"Authorization", "Basic ZGV2OnNlY3JldA=="}
	both("options", "GET", "/ok", "")
	both("options", "GET", "/ok", "", append(login, "X-Gone", "1", "X-Add", "0", "Origin", "https://blog.localhost")...)
	both("options", "OPTIONS", "/ok", "", "Origin", "https://blog.localhost", "Access-Control-Request-Method", "PUT")
	both("options", "GET", "/status?200", "", login...)
	both("options", "POST", "/ok", strings.Repeat("a", 5000), login...)
	for _, path := range []string{"/health", "/only/x", "/old?y=2", "/ok", "/down"} {
		both("custom", "GET", path, "")
	}

	compare("外層照樣壓縮", func(which string) string {
		res, got := w.send(w.h2, "GET", "proxy-"+which, "/text", nil, "Accept-Encoding", "br, zstd, gzip")
		if len(got) == 0 || len(got) > 5000 {
			t.Errorf("要壓縮過，得到 %d bytes", len(got))
		}
		return describe("proxy-"+which, res, nil) // 分幾次壓縮不一定，內容不用一樣
	})
	compare("分段上傳", func(which string) string {
		r, to := io.Pipe()
		go func() {
			for i := range 5 {
				fmt.Fprint(to, "part ", i)
				time.Sleep(5 * time.Millisecond)
			}
			to.Close()
		}()
		res, got := w.send(w.h2, "POST", "proxy-"+which, "/ok", r)
		return describe("proxy-"+which, res, got)
	})
	compare("先問要不要送", func(which string) string {
		res, got := w.send(w.h1, "POST", "proxy-"+which, "/ok", strings.NewReader("hello"), "Expect", "100-continue")
		return describe("proxy-"+which, res, got)
	})
	compare("只給下一站看的標頭", func(which string) string { // HTTP/2 沒有這種標頭
		res, got := w.send(w.h1, "GET", "proxy-"+which, "/ok", nil, "Connection", "X-Hop", "X-Hop", "1")
		return describe("proxy-"+which, res, got)
	})
	compare("提早給的提示", func(which string) string {
		var early []string
		req, err := http.NewRequest("GET", w.url("proxy-"+which, "/hints"), nil)
		if err != nil {
			t.Fatal(err)
		}
		trace := &httptrace.ClientTrace{Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
			early = append(early, fmt.Sprint(code, h["Link"]))
			return nil
		}}
		res, err := w.h2.Do(req.WithContext(httptrace.WithClientTrace(t.Context(), trace)))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return fmt.Sprint(early)
	})
	compare("http 轉到 https", func(which string) string {
		res, err := w.h1.Get(fmt.Sprintf("http://proxy-%s.localhost:%d/a?b=1", which, w.e.HTTPPort))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return strings.ReplaceAll(fmt.Sprint(res.StatusCode, res.Header.Get("Location")), which, "NAME")
	})
}

// 伺服器先回答，不收剩下的內容時，瀏覽器不用等自己送完就看得到。
func TestAnswerBeforeTheBodyEnds(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	w.add("one", nil)
	w.watch(w.add("two", nil))
	for _, domain := range []string{"one", "two"} {
		r, to := io.Pipe()
		go io.WriteString(to, "start") // 之後就不送了
		done := make(chan string, 1)
		go func() {
			res, body := w.send(w.h2, "POST", domain, "/early", r)
			done <- fmt.Sprint(res.StatusCode, string(body))
		}()
		select {
		case got := <-done:
			if got != "403no" {
				t.Errorf("%s 得到 %q", domain, got)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s：伺服器已經回答了，還在等內容送完", domain)
		}
		to.Close()
	}
}

// 熱更新的 WebSocket 和持續推送的內容，收到就要往下送。改別的網域時也不能斷。
func TestStreams(t *testing.T) {
	ticks := make(chan string)
	w := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "" {
			c, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer c.Close()
			rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nX-Path: " + r.RequestURI + "\r\n\r\n")
			rw.Flush()
			io.Copy(c, rw)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": hello\n\n")
		w.(http.Flusher).Flush()
		for text := range ticks {
			io.WriteString(w, text)
			w.(http.Flusher).Flush()
		}
	}))
	defer close(ticks)
	w.watch(w.add("shop", nil))

	res, err := w.h2.Get(w.url("shop", "/events"))
	if err == nil {
		defer res.Body.Close()
		b := make([]byte, 100)
		res.Body.Read(b)
		for _, text := range []string{"data: one\n\n", "data: two\n\n"} {
			ticks <- text
			if n, _ := res.Body.Read(b); string(b[:n]) != text {
				t.Errorf("要馬上收到 %q，得到 %q", text, b[:n])
			}
		}
	} else {
		t.Error(err)
	}

	c, from, up := w.upgrade("/hmr?a=1")
	if up.Header.Get("X-Path") != "/hmr?a=1" {
		t.Fatalf("得到 %+v", up)
	}
	say := func(text string) {
		t.Helper()
		io.WriteString(c, text+"\n")
		if got, err := from.ReadString('\n'); got != text+"\n" {
			t.Errorf("送 %q 收到 %q，%v", text, got, err)
		}
	}
	say("before")
	w.add("other", nil)
	time.Sleep(2500 * time.Millisecond) // Caddy 等舊連線 2 秒
	say("after")
	if err := w.e.Watch(t.Context(), func(all engine.Watching) { clear(all) }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	say("not watched any more")
}

// gRPC：HTTP/2 同時收和送，最後的狀態放在 trailer。伺服器先回錯誤時，不能等客戶端送完。
func TestGRPC(t *testing.T) {
	w := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.Header.Get("Te") != "trailers" {
			http.Error(w, "HTTP/2 only", http.StatusHTTPVersionNotSupported)
			return
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set("Trailer", "Grpc-Status")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		b := make([]byte, 100)
		for r.URL.Path == "/echo" {
			n, err := r.Body.Read(b)
			w.Write(b[:n])
			w.(http.Flusher).Flush()
			if err != nil {
				break
			}
		}
		w.Header().Set("Grpc-Status", "7")
	}))
	w.watch(w.add("shop", func(s *config.Site) { s.Scheme = "h2c" }))
	call := func(path string, talk func(to io.WriteCloser, from io.Reader)) *http.Response {
		t.Helper()
		r, to := io.Pipe()
		defer to.Close()
		go io.WriteString(to, "hi!") // Caddy 有內容要送時，才會一起送出標頭
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "POST", w.url("shop", path), r)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/grpc")
		req.Header.Set("TE", "trailers")
		res, err := w.h2.Do(req)
		if err != nil {
			t.Fatalf("%s：%v", path, err)
		}
		talk(to, res.Body)
		if _, err := io.ReadAll(res.Body); err != nil {
			t.Errorf("%s：%v", path, err)
		}
		return res
	}
	res := call("/echo", func(to io.WriteCloser, from io.Reader) {
		for _, text := range []string{"hi!", "one", "two"} {
			if text != "hi!" {
				io.WriteString(to, text)
			}
			b := make([]byte, 3)
			if _, err := io.ReadFull(from, b); err != nil || string(b) != text {
				t.Errorf("要一邊送一邊收，得到 %q %v", b, err)
			}
		}
		to.Close()
	})
	if res.StatusCode != 200 || res.Trailer.Get("Grpc-Status") != "7" {
		t.Errorf("得到 %d %v", res.StatusCode, res.Trailer)
	}
	if res := call("/refuse", func(io.WriteCloser, io.Reader) {}); res.Trailer.Get("Grpc-Status") != "7" {
		t.Errorf("伺服器先回錯誤時得到 %v", res.Trailer)
	}
}

// 一邊送請求、一邊改設定，一個都不能掉。
func TestNothingIsLostWhileSettingsChange(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	w.watch(w.add("shop", nil))
	other := w.add("other", nil)
	stop, done := make(chan struct{}), make(chan []string)
	for range 3 {
		go func() {
			var bad []string
			for {
				select {
				case <-stop:
					done <- bad
					return
				default:
				}
				res, err := w.h2.Post(w.url("shop", "/ok"), "text/plain", strings.NewReader("hello"))
				if err != nil {
					bad = append(bad, err.Error())
					continue
				}
				b, err := io.ReadAll(res.Body)
				res.Body.Close()
				if res.StatusCode != 200 || !bytes.Contains(b, []byte("5 bytes")) {
					bad = append(bad, fmt.Sprint(res.StatusCode, string(b), err))
				}
			}
		}()
	}
	for i := range 12 {
		if err := w.e.PauseSite(t.Context(), other.ID, i%2 == 0); err != nil {
			t.Error(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	close(stop)
	for range 3 {
		if bad := <-done; len(bad) > 0 {
			t.Errorf("掉了 %d 個，例如 %s", len(bad), bad[0])
		}
	}
}
