package gate

import (
	"bufio"
	"compress/gzip"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
)

const main = "/w/shop"

type kit struct {
	t    *testing.T
	r    *registry.Registry
	g    *Gate
	data *httptest.Server // 代替 Caddy 送請求進來的地方
}

func portOf(raw string) int {
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(raw, "https://"), "http://"))
	n, _ := strconv.Atoi(p)
	return n
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func running(copy, path string, port, pid int, addr string, usual int) registry.Running {
	return registry.Running{
		Process: scan.Process{PID: pid, Started: int64(pid)}, Port: port, Addrs: []netip.Addr{netip.MustParseAddr(addr)},
		Place: project.Place{Main: main, Copy: copy, Server: path}, Look: project.Look{Front: path == "web", Port: usual},
	}
}

func open(t *testing.T, httpsPort int, servers ...registry.Running) *kit {
	t.Helper()
	r, err := registry.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set(servers, nil); err != nil {
		t.Fatal(err)
	}
	g := New(r, httpsPort)
	k := &kit{t: t, r: r, g: g, data: httptest.NewServer(g)}
	t.Cleanup(func() { k.data.Close(); g.Close() })
	return k
}

func (k *kit) id() string { return k.r.State().Projects[0].ID }

func (k *kit) redirect(on bool) {
	k.t.Helper()
	p := k.r.State().Projects[0].Project
	p.Redirect = on
	if err := k.r.Save(p); err != nil {
		k.t.Fatal(err)
	}
	k.g.Sync()
}

// send 送一個請求，不會自己跟著轉址。
func send(t *testing.T, method, url, host string, headers ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(b)
}

// upgrade 開一條 WebSocket 那樣的長連線。
func upgrade(t *testing.T, addr, host string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(c, "GET /hmr HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n", host)
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil || res.StatusCode != 101 {
		t.Fatalf("沒有升級：%v %v", res, err)
	}
	return c
}

// app 是開發 server。closed 收到長連線結束的原因。
func app(t *testing.T, addr string, closed chan error) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s host=%s origin=%s proto=%s", r.Method, r.URL.RequestURI(), r.Host, r.Header.Get("Origin"), r.Header.Get("X-Forwarded-Proto"))
	})
	mux.HandleFunc("/hmr", func(w http.ResponseWriter, _ *http.Request) {
		c, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprint(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		buf := make([]byte, 64)
		for {
			n, err := rw.Read(buf)
			if err != nil {
				if closed != nil {
					closed <- err
				}
				return
			}
			c.Write(buf[:n])
		}
	})
	l, err := net.Listen("tcp", addr+":0")
	if err != nil {
		t.Fatal(err)
	}
	s := &httptest.Server{Listener: l, Config: &http.Server{Handler: mux}}
	s.Start()
	t.Cleanup(s.Close)
	return s
}

func TestProxy(t *testing.T) {
	s := app(t, "127.0.0.1", nil)
	k := open(t, 443, running("", "web", portOf(s.URL), 1, "127.0.0.1", 0))
	_, body := send(t, "GET", k.data.URL+"/a?b=1", "shop.localhost", "X-Forwarded-Proto", "https")
	if want := "GET /a?b=1 host=shop.localhost origin= proto=https"; body != want {
		t.Errorf("server 收到 %q，要的是 %q", body, want)
	}
	c := upgrade(t, k.data.Listener.Addr().String(), "shop.localhost")
	fmt.Fprint(c, "ping")
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Errorf("長連線沒有傳回來：%q %v", buf, err)
	}
	s.Close()
	for host, want := range map[string]string{"shop.localhost": "502 stopped DevDomain: shop.localhost 沒有在跑", "shop-gone.localhost": "502 stopped DevDomain: shop-gone.localhost 沒有在跑", "localhost": "404 missing DevDomain: 沒有 localhost 這個網域"} {
		res, body := send(t, "GET", k.data.URL, host)
		if got := fmt.Sprint(res.StatusCode, " ", res.Header.Get(PageHeader), " ", strings.TrimSpace(body)); got != want {
			t.Errorf("%s 得到 %q，要的是 %q", host, got, want)
		}
	}
}

func TestStreaming(t *testing.T) {
	more := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: 1\n\n")
		http.NewResponseController(w).Flush()
		<-more
	}))
	defer s.Close()
	defer close(more)
	k := open(t, 443, running("", "web", portOf(s.URL), 1, "127.0.0.1", 0))
	req, _ := http.NewRequest("GET", k.data.URL, nil)
	req.Host = "shop.localhost"
	res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if line, err := bufio.NewReader(res.Body).ReadString('\n'); err != nil || line != "data: 1\n" {
		t.Errorf("第一筆要馬上收到：%q %v", line, err)
	}
}

// chosen 讓分支開在別的 port，選了之後平常的 port 要接過去。
func chosen(t *testing.T, httpsPort int, closed chan error) (k *kit, usual int) {
	t.Helper()
	usual = freePort(t)
	s := app(t, "127.0.0.1", closed)
	k = open(t, httpsPort, running("fix-cart", "web", portOf(s.URL), 1, "127.0.0.1", usual))
	if blocked := k.g.Sync(); len(blocked) > 0 {
		t.Fatalf("還沒選就想接手：%v", blocked)
	}
	if _, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(usual), 300*time.Millisecond); err == nil {
		t.Fatal("還沒選就佔住平常的 port 了")
	}
	if err := k.r.Use(k.id(), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	if blocked := k.g.Sync(); len(blocked) > 0 {
		t.Fatalf("接不了手：%v", blocked)
	}
	return k, usual
}

func TestUsualPort(t *testing.T) {
	_, usual := chosen(t, 443, nil)
	for _, host := range []string{"localhost:" + strconv.Itoa(usual), "localhost"} { // 平常開在 80 的，瀏覽器送的 Host 沒有 port
		_, body := send(t, "GET", "http://127.0.0.1:"+strconv.Itoa(usual)+"/x", host)
		if want := "GET /x host=" + host + " origin= proto="; body != want {
			t.Errorf("server 收到 %q，要的是 %q。跟直接連要一樣，不能多加標頭", body, want)
		}
	}
}

func TestTakeOver(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("只有 Windows 可以接手別人開在所有位址的 port")
	}
	s := app(t, "0.0.0.0", nil)
	port := portOf(s.URL)
	k := open(t, 443, running("", "web", port, 1, "0.0.0.0", port))
	if blocked := k.g.Sync(); len(blocked) > 0 {
		t.Fatalf("接不了手：%v", blocked)
	}
	k.redirect(true)
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	if res, _ := send(t, "GET", url+"/a", "", "Sec-Fetch-Mode", "navigate"); res.StatusCode != 307 {
		t.Errorf("連線沒有經過 devdomain-host，得到 %d", res.StatusCode)
	}
	if _, body := send(t, "GET", url+"/a", ""); !strings.HasPrefix(body, "GET /a ") {
		t.Errorf("沒有轉給真正的 server：%q", body)
	}
}

func TestBlocked(t *testing.T) {
	other := app(t, "127.0.0.1", nil)
	s := app(t, "127.0.0.1", nil)
	k := open(t, 443, running("fix-cart", "web", portOf(s.URL), 1, "127.0.0.1", portOf(other.URL)))
	if err := k.r.Use(k.id(), "fix-cart"); err != nil {
		t.Fatal(err)
	}
	if blocked := k.g.Sync(); !blocked[portOf(other.URL)] {
		t.Error("別人佔住的 port 要說出來")
	}
	other.Close()
	if blocked := k.g.Sync(); len(blocked) > 0 {
		t.Errorf("對方停掉之後要接得到：%v", blocked)
	}
}

func TestSplitTLS(t *testing.T) {
	caddy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "caddy ", r.Host) }))
	defer caddy.Close()
	_, usual := chosen(t, portOf(caddy.URL), nil)
	host := "localhost:" + strconv.Itoa(usual)
	if _, body := send(t, "GET", "https://127.0.0.1:"+strconv.Itoa(usual), host); body != "caddy "+host {
		t.Errorf("https 要原封不動交給 Caddy，得到 %q", body)
	}
}

func TestRedirect(t *testing.T) {
	k, usual := chosen(t, 8443, nil)
	url := "http://127.0.0.1:" + strconv.Itoa(usual) + "/a%20b?c=1"
	if res, _ := send(t, "GET", url, "", "Sec-Fetch-Mode", "navigate"); res.StatusCode != 200 {
		t.Errorf("開關沒開就轉了：%d", res.StatusCode)
	}
	k.redirect(true)
	res, _ := send(t, "GET", url, "", "Sec-Fetch-Mode", "navigate")
	if got := res.Header.Get("Location"); res.StatusCode != 307 || got != "https://shop.localhost:8443/a%20b?c=1" || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("得到 %d %s %s", res.StatusCode, got, res.Header.Get("Cache-Control"))
	}
	for _, c := range [][]string{{"GET", "Sec-Fetch-Mode", "cors"}, {"POST", "Sec-Fetch-Mode", "navigate"}, {"GET", "X", "y"}} {
		if res, _ := send(t, c[0], url, "", c[1:]...); res.StatusCode != 200 {
			t.Errorf("%v 不能轉，得到 %d", c, res.StatusCode)
		}
	}
	k.redirect(false)
	if res, _ := send(t, "GET", url, "", "Sec-Fetch-Mode", "navigate"); res.StatusCode != 200 {
		t.Errorf("關掉之後要馬上恢復，得到 %d", res.StatusCode)
	}
}

func TestCORS(t *testing.T) {
	const page = "https://shop.localhost"
	asked := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.Header.Get("Origin") != "http://localhost:3000" { // 後端只認得平常的網址
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:3000")
		w.Header().Set("Access-Control-Expose-Headers", "X-Total")
		fmt.Fprint(w, "referer=", r.Header.Get("Referer"))
	}))
	defer api.Close()
	web := app(t, "127.0.0.1", nil)
	k := open(t, 443, running("", "web", portOf(web.URL), 1, "127.0.0.1", 3000), running("", "api", portOf(api.URL), 2, "127.0.0.1", 5000))

	res, body := send(t, "GET", k.data.URL, "api.shop.localhost", "Origin", page, "Referer", page+"/cart?id=1")
	h := res.Header
	if res.StatusCode != 200 || h.Get("Access-Control-Allow-Origin") != page || h.Get("Access-Control-Allow-Credentials") != "true" || h.Get("Access-Control-Expose-Headers") != "X-Total" || !strings.Contains(h.Get("Vary"), "Origin") {
		t.Errorf("得到 %d %v", res.StatusCode, h)
	}
	if len(h.Values("Access-Control-Allow-Origin")) != 1 {
		t.Errorf("重複的標頭瀏覽器不會接受：%v", h.Values("Access-Control-Allow-Origin"))
	}
	if body != "referer=http://localhost:3000/cart?id=1" {
		t.Errorf("Referer 也要換成平常的網址：%q", body)
	}

	asked = 0
	res, _ = send(t, "OPTIONS", k.data.URL, "api.shop.localhost", "Origin", page, "Access-Control-Request-Method", "PUT", "Access-Control-Request-Headers", "authorization")
	h = res.Header
	if asked != 0 || res.StatusCode != 204 || h.Get("Access-Control-Allow-Origin") != page || h.Get("Access-Control-Allow-Methods") != "PUT" || h.Get("Access-Control-Allow-Headers") != "authorization" {
		t.Errorf("事前詢問要直接同意：%d %v，後端被問了 %d 次", res.StatusCode, h, asked)
	}

	res, _ = send(t, "GET", k.data.URL, "api.shop.localhost", "Origin", "https://evil.test")
	if res.StatusCode != 403 || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("外部網站的請求要原封不動：%d %v", res.StatusCode, res.Header)
	}

	if _, body := send(t, "POST", k.data.URL, "shop.localhost", "Origin", page); !strings.Contains(body, "origin="+page+" ") {
		t.Errorf("自己呼叫自己時不能改來源：%q", body)
	}
}

func TestInject(t *testing.T) {
	const head = `<!doctype html><html><head lang="en">`
	const tag = `<script src="/.devdomain/connect.js"></script>`
	finish := make(chan struct{})
	mux := http.NewServeMux()
	html := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				w.Header().Set("Content-Encoding", "gzip")
				z := gzip.NewWriter(w)
				defer z.Close()
				io.WriteString(z, body)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			io.WriteString(w, body)
		})
	}
	html("/page", head+"<title>x</title></head>")
	html("/bare", "<p>沒有 head</p>")
	html("/header", "<header>不是 head</header>")
	mux.HandleFunc("/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `"<head>"`)
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, head+"first")
		http.NewResponseController(w).Flush()
		<-finish
		io.WriteString(w, "last")
	})
	s := httptest.NewServer(mux)
	defer s.Close()
	usual := freePort(t)
	k := open(t, 443, running("x", "web", portOf(s.URL), 1, "127.0.0.1", usual))
	if err := k.r.Use(k.id(), "x"); err != nil {
		t.Fatal(err)
	}
	k.g.Sync()

	nav := []string{"Sec-Fetch-Dest", "document", "Accept-Encoding", "gzip, br"}
	for path, want := range map[string]string{
		"/page": head + tag + "<title>x</title></head>", "/bare": tag + "<p>沒有 head</p>", "/header": tag + "<header>不是 head</header>", "/json": `"<head>"`,
	} {
		if _, body := send(t, "GET", k.data.URL+path, "shop.localhost", nav...); body != want {
			t.Errorf("%s 得到 %q，要的是 %q", path, body, want)
		}
	}
	if _, body := send(t, "GET", k.data.URL+"/page", "shop.localhost", "Sec-Fetch-Dest", "empty"); strings.Contains(body, tag) {
		t.Error("程式自己抓的內容不能動")
	}
	if _, body := send(t, "GET", "http://127.0.0.1:"+strconv.Itoa(usual)+"/page", "localhost:"+strconv.Itoa(usual), "Sec-Fetch-Dest", "document"); strings.Contains(body, tag) {
		t.Error("從平常的 port 打開不用加")
	}

	req, _ := http.NewRequest("GET", k.data.URL+"/slow", nil)
	req.Host = "shop.localhost"
	req.Header.Set("Sec-Fetch-Dest", "document")
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	first := make([]byte, len(head+tag+"first"))
	if _, err := io.ReadFull(res.Body, first); err != nil || string(first) != head+tag+"first" {
		t.Errorf("分段送出的頁面，第一段要馬上收到：%q %v", first, err)
	}
	close(finish)
	if rest, _ := io.ReadAll(res.Body); string(rest) != "last" {
		t.Errorf("後面的內容不對：%q", rest)
	}
}

func TestConnectScript(t *testing.T) {
	k := open(t, 443, running("", "web", 4100, 1, "127.0.0.1", 3000), running("", "api", 4200, 2, "127.0.0.1", 5000))
	res, body := send(t, "GET", k.data.URL+ConnectPath, "shop.localhost:8443")
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/javascript") || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("標頭不對：%v", res.Header)
	}
	if !strings.Contains(body, `"localhost:5000":"api.shop.localhost:8443"`) {
		t.Errorf("對照表不對：%s", body[:min(len(body), 400)])
	}
}

func TestCloseIsPolite(t *testing.T) {
	closed := make(chan error, 2)
	k, usual := chosen(t, 443, closed)
	upgrade(t, k.data.Listener.Addr().String(), "shop.localhost")
	upgrade(t, "127.0.0.1:"+strconv.Itoa(usual), "localhost")
	k.g.Close()
	for range 2 {
		select {
		case err := <-closed:
			if !errors.Is(err, io.EOF) {
				t.Errorf("開發 server 要看到正常結束，結果是 %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("連線還開著")
		}
	}
}

func TestRelease(t *testing.T) {
	k, usual := chosen(t, 443, nil)
	addr := "127.0.0.1:" + strconv.Itoa(usual)
	c := upgrade(t, addr, "localhost") // 頁面還開著
	if err := k.r.Set(nil, nil); err != nil {
		t.Fatal(err)
	}
	k.g.Sync()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("server 停了之後 port 要馬上放掉：%v", err)
	}
	l.Close()
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Error("頁面的連線也要斷掉，瀏覽器才會重新連")
	}
}
