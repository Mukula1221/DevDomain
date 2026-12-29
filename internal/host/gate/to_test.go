package gate

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/testkit/freeport"
)

func toPort(port int) string { return control.To{Port: port}.String() }

// onlyV6 是只開在 ::1 的 server，Vite 這類工具在 Windows 上常常這樣。
func onlyV6(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("這台電腦沒有 IPv6")
	}
	s := httptest.NewUnstartedServer(h)
	s.Listener.Close()
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return s
}

// 自己新增的網域接到這台電腦的 port，只負責轉送，內容一個字都不能動。
func TestToPort(t *testing.T) {
	seen := http.Header{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<head>", r.Host, r.URL.RequestURI())
	})
	v6 := onlyV6(t, h)
	k := open(t, 443)
	const page = "https://web.localhost"
	res, body := send(t, "GET", k.data.URL+"/a?b=1;c", "api.shop.test", control.ToHeader, toPort(portOf(v6.URL)), "Origin", page, "Sec-Fetch-Dest", "document", "X-Forwarded-Host", "api.shop.test")
	if res.StatusCode != 200 || body != "<head>api.shop.test/a?b=1;c" {
		t.Errorf("得到 %d %q", res.StatusCode, body)
	}
	if seen.Get("Origin") != page || seen.Get("X-Forwarded-Host") != "api.shop.test" || seen.Get(control.ToHeader) != "" || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("CORS 是使用者自己設定的，不能動：%v %v", seen, res.Header)
	}
	if res, _ := send(t, "OPTIONS", k.data.URL, "api.shop.test", control.ToHeader, toPort(portOf(v6.URL)), "Origin", page, "Access-Control-Request-Method", "PUT"); res.StatusCode != 200 {
		t.Errorf("事前詢問也要交給後端，得到 %d", res.StatusCode)
	}

	closed := freeport.Pick(t)
	res, body = send(t, "GET", k.data.URL, "shop.localhost", control.ToHeader, toPort(closed))
	if res.StatusCode != 502 || res.Header.Get(PageHeader) != "unreachable" || !strings.Contains(body, "localhost:"+strconv.Itoa(closed)+" 沒有回應") {
		t.Errorf("沒有開的時候得到 %d %v %q", res.StatusCode, res.Header, body)
	}
	if res, _ := send(t, "GET", k.data.URL, "shop.localhost", control.ToHeader, "file/etc"); res.StatusCode != 404 {
		t.Errorf("看不懂要接到哪裡時得到 %d", res.StatusCode)
	}
	if got := k.g.Open(t.Context(), []int{closed, portOf(v6.URL), portOf(k.data.URL)}); len(got) != 2 || got[0] != portOf(v6.URL) {
		t.Errorf("連得到的是 %v", got)
	}
}

// 伺服器重開時先等它，不要直接出錯。
func TestWaitForRestart(t *testing.T) {
	k := open(t, 443)
	port := freeport.Pick(t)
	at := time.Now()
	if res, _ := send(t, "GET", k.data.URL, "shop.test", control.ToHeader, toPort(port), control.WaitHeader, "300ms"); res.StatusCode != 502 || time.Since(at) < 300*time.Millisecond {
		t.Errorf("等到時間還沒開才算失敗，得到 %d，等了 %v", res.StatusCode, time.Since(at))
	}
	seen := make(chan string, 1)
	go func() {
		time.Sleep(400 * time.Millisecond)
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Error(err)
			return
		}
		http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			seen <- r.Header.Get(control.WaitHeader)
			fmt.Fprint(w, "back ", len(b))
		}))
	}()
	res, body := send(t, "POST", k.data.URL, "shop.test", control.ToHeader, toPort(port), control.WaitHeader, "10s")
	if res.StatusCode != 200 || body != "back 0" || <-seen != "" {
		t.Errorf("要等到伺服器開好，得到 %d %q", res.StatusCode, body)
	}

	// 接到專案的，等的是專案的伺服器
	web := app(t, "127.0.0.1", nil)
	server := running("", "web", portOf(web.URL), 1, "127.0.0.1", 3000)
	k = open(t, 443, server)
	k.redirect(false)
	to := control.To{Project: k.id(), Server: "web"}.String()
	if err := k.r.Set(nil, nil); err != nil {
		t.Fatal(err)
	}
	if res, _ := send(t, "GET", k.data.URL, "shop.test", control.ToHeader, to); res.Header.Get(PageHeader) != "stopped" {
		t.Errorf("沒有說要等就不等，得到 %d %v", res.StatusCode, res.Header)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		k.r.Set([]registry.Running{server}, nil)
	}()
	if res, _ := send(t, "GET", k.data.URL, "shop.test", control.ToHeader, to, control.WaitHeader, "10s"); res.StatusCode != 200 {
		t.Errorf("要等到專案的伺服器開好，得到 %d %v", res.StatusCode, res.Header)
	}
}

// 直接在 Linux 上裝 Docker 時，照以前的說明只開在橋接位址的 server 也要連得到。
func TestToPortOnBridge(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.2:0") // 代替橋接網路的位址
	if err != nil {
		t.Skip("這台電腦沒有 127.0.0.2")
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "bridge") }))
	s.Listener.Close()
	s.Listener = l
	s.Start()
	defer s.Close()
	g := New(open(t, 443).r, 443, "127.0.0.1", "127.0.0.2")
	defer g.Close()
	data := httptest.NewServer(g)
	defer data.Close()
	if _, body := send(t, "GET", data.URL, "shop.localhost", control.ToHeader, toPort(portOf(s.URL))); body != "bridge" {
		t.Errorf("得到 %q", body)
	}
	if got := g.Open(t.Context(), []int{portOf(s.URL)}); len(got) != 1 {
		t.Error("畫面也要顯示連得到")
	}
}

// 存成自己新增的專案，用使用者自己取的網域打開，自動接上的功能都要在。
func TestToProject(t *testing.T) {
	const page = "https://my.test:8443"
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "origin=", r.Header.Get("Origin"), " host=", r.Host)
	}))
	defer api.Close()
	web := app(t, "127.0.0.1", nil)
	k := open(t, 8443, running("", "web", portOf(web.URL), 1, "127.0.0.1", 3000), running("", "api", portOf(api.URL), 2, "127.0.0.1", 5000), running("x", "web", portOf(api.URL), 3, "127.0.0.1", 3000))
	k.redirect(false) // 存過一次的才會一直記住
	id := k.id()
	to := func(server string) []string {
		return []string{control.ToHeader, control.To{Project: id, Server: server}.String(), "X-Forwarded-Host", "my.test:8443", "X-Forwarded-Proto", "https"}
	}
	if _, body := send(t, "GET", k.data.URL, "my.test:8443", append(to("web"), "Origin", page)...); !strings.Contains(body, "origin="+page) {
		t.Errorf("自己呼叫自己時不能改來源：%q", body)
	}
	if _, body := send(t, "GET", k.data.URL+ConnectPath, "my.test:8443", to("web")...); !strings.Contains(body, `"localhost:3000":"my.test:8443"`) || !strings.Contains(body, `"localhost:5000":"api.shop.localhost:8443"`) {
		t.Errorf("頁面呼叫平常的 port，要改送到對應的網域：%s", body[:min(len(body), 500)])
	}
	// 路徑規則接到後端，不能把頁面記成後端的
	rule := append([]string{control.ToHeader, control.To{Project: id, Server: "api", Rule: true}.String()}, to("web")[2:]...)
	if _, body := send(t, "GET", k.data.URL+"/api", "my.test:8443", rule...); body != "origin= host=my.test:8443" {
		t.Errorf("路徑規則要接到後端，得到 %q", body)
	}
	res, body := send(t, "GET", k.data.URL, "api.shop.localhost", "Origin", page)
	if body != "origin=http://localhost:3000 host=api.shop.localhost" || res.Header.Get("Access-Control-Allow-Origin") != page {
		t.Errorf("從自己取的網域呼叫後端，CORS 也要處理：%q %v", body, res.Header)
	}
	if res, _ := send(t, "GET", k.data.URL, "api.shop.localhost", "Origin", "https://evil.test"); res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("別的網站不能放行")
	}
	// 使用者選了「改成目標位址」，Caddy 只知道要寫 localhost
	if _, body := send(t, "GET", k.data.URL, "localhost", to("api")...); !strings.HasSuffix(body, "host=localhost:"+strconv.Itoa(portOf(api.URL))) {
		t.Errorf("port 要補上：%q", body)
	}
	if err := k.r.Use(id, "x"); err != nil {
		t.Fatal(err)
	}
	if _, body := send(t, "GET", k.data.URL, "my.test:8443", to("web")...); !strings.HasPrefix(body, "origin=") {
		t.Errorf("切換分支之後要跟著換，得到 %q", body)
	}
	if err := k.r.Set(nil, nil); err != nil {
		t.Fatal(err)
	}
	if res, _ := send(t, "GET", k.data.URL, "my.test:8443", to("web")...); res.StatusCode != 502 || res.Header.Get(PageHeader) != "stopped" {
		t.Errorf("都停掉了，得到 %d %v", res.StatusCode, res.Header)
	}
	if err := k.r.Forget(id); err != nil {
		t.Fatal(err)
	}
	if res, _ := send(t, "GET", k.data.URL, "my.test:8443", to("web")...); res.StatusCode != 502 || res.Header.Get(PageHeader) != "stopped" {
		t.Errorf("從清單移除了，再開一次就會回來，得到 %d %v", res.StatusCode, res.Header)
	}
}
