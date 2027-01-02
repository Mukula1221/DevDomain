package gate

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"devdomain/internal/host/registry"
	"devdomain/internal/testkit/freeport"
)

// away 讓 shop 的後端改用別台主機，回傳後端平常的 port。
func away(t *testing.T, remote string, anyCert bool) (k *kit, usual int) {
	t.Helper()
	usual = freeport.Pick(t)
	web := app(t, "127.0.0.1", nil)
	k = open(t, 443, running("", "web", portOf(web.URL), 1, "127.0.0.1", 3000), running("", "api", 1, 2, "127.0.0.1", usual))
	p := k.r.State().Projects[0].Project
	p.Servers[1].Remote, p.Servers[1].Away, p.Servers[1].AnyCert = remote, true, anyCert
	if err := k.r.Save(p); err != nil {
		t.Fatal(err)
	}
	if blocked := k.g.Sync(); len(blocked) > 0 {
		t.Fatalf("平常的 port 接不過來：%v", blocked)
	}
	return k, usual
}

// distant 是別台主機上的服務，放在 /search 底下。
func distant(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		forwarded := ""
		for name := range r.Header {
			if strings.HasPrefix(name, "X-Forwarded") {
				forwarded += name + " "
			}
		}
		fmt.Fprintf(w, "%s host=%s origin=%s forwarded=%s", r.URL.RequestURI(), r.Host, r.Header.Get("Origin"), forwarded)
	})
	mux.HandleFunc("/search/move", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://"+r.Host+"/search/next?a=1", http.StatusFound)
	})
	mux.HandleFunc("/search/out", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://login.example.com/search/x", http.StatusFound)
	})
	mux.HandleFunc("/search/hmr", func(w http.ResponseWriter, _ *http.Request) {
		c, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprint(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		io.CopyN(c, rw, 4)
	})
	s := httptest.NewUnstartedServer(mux)
	s.EnableHTTP2 = true // 正式的服務大多是，WebSocket 要改用 HTTP/1.1 才會通
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

func TestRemote(t *testing.T) {
	const page = "https://shop.localhost"
	s := distant(t)
	host := strings.TrimPrefix(s.URL, "https://")
	k, usual := away(t, s.URL+"/search", true)
	local := "http://localhost:" + strconv.Itoa(usual)
	want := "/search/a?b=1;c host=" + host + " origin= forwarded="
	if _, body := send(t, "GET", strings.Replace(local, "localhost", "127.0.0.1", 1)+"/a?b=1;c", "localhost:"+strconv.Itoa(usual)); body != want {
		t.Errorf("從平常的 port，對方收到 %q，要的是 %q", body, want)
	}
	if _, body := send(t, "GET", k.data.URL+"/a?b=1;c", "api.shop.localhost", "X-Forwarded-Host", "api.shop.localhost", "X-Forwarded-Proto", "https"); body != want {
		t.Errorf("從 https 網域，對方收到 %q，要的是 %q", body, want)
	}
	res, body := send(t, "GET", k.data.URL+"/a", "api.shop.localhost", "Origin", page)
	if res.Header.Get("Access-Control-Allow-Origin") != page || !strings.Contains(body, "origin=http://localhost:3000 ") {
		t.Errorf("CORS 要跟本機的 server 一樣處理：%v %q", res.Header, body)
	}
	for path, to := range map[string]string{"/move": "/next?a=1", "/out": "https://login.example.com/search/x"} {
		if res, _ := send(t, "GET", k.data.URL+path, "api.shop.localhost"); res.Header.Get("Location") != to {
			t.Errorf("%s 轉到 %q，要的是 %q", path, res.Header.Get("Location"), to)
		}
	}
	c := upgrade(t, k.data.Listener.Addr().String(), "api.shop.localhost")
	fmt.Fprint(c, "ping")
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Errorf("長連線沒有傳回來：%q %v", buf, err)
	}
}

func TestRemoteFails(t *testing.T) {
	s := distant(t)
	host := strings.TrimPrefix(s.URL, "https://")
	check := func(k *kit, page string, want ...string) {
		t.Helper()
		res, body := send(t, "GET", k.data.URL, "api.shop.localhost", "Origin", "https://shop.localhost")
		detail := res.Header.Get(DetailHeader)
		if res.StatusCode != 502 || res.Header.Get(PageHeader) != page {
			t.Errorf("得到 %d %v", res.StatusCode, res.Header)
		}
		for _, w := range want {
			if !strings.Contains(body, w) || !strings.Contains(detail, w) {
				t.Errorf("要說明 %q，得到 %q 和 %q", w, body, detail)
			}
		}
	}
	k, _ := away(t, s.URL, false)
	check(k, "untrusted", host, "憑證")
	k, _ = away(t, s.URL, true)
	if res, _ := send(t, "GET", k.data.URL, "api.shop.localhost"); res.StatusCode != 200 {
		t.Errorf("不檢查憑證時要會通，得到 %d", res.StatusCode)
	}
	s.Close()
	check(k, "away", host, "無法連線")
	k, _ = away(t, "http://devdomain-no-such-host.invalid", false)
	check(k, "away", "devdomain-no-such-host.invalid", "找不到")
}

func TestMissingPageListsDomains(t *testing.T) {
	k := open(t, 8443, running("", "web", 3000, 1, "127.0.0.1", 3000), running("", "api", 5000, 2, "127.0.0.1", 5000))
	res, body := send(t, "GET", k.data.URL, "nope.localhost")
	if got := res.Header.Get(DetailHeader); res.StatusCode != 404 || got != "https://shop.localhost:8443 https://api.shop.localhost:8443" {
		t.Errorf("得到 %d %q %q", res.StatusCode, got, body)
	}
}

func TestStartingPage(t *testing.T) {
	k := open(t, 443, running("", "web", 1, 1, "127.0.0.1", 3000))
	p := k.r.State().Projects[0].Project
	if err := k.r.Save(p); err != nil { // 改過設定的專案，停掉之後才會留在清單
		t.Fatal(err)
	}
	if err := k.r.Set(nil, nil); err != nil {
		t.Fatal(err)
	}
	k.r.SetJobs([]registry.Job{{ID: "a", Project: p.ID, Server: "web"}})
	res, body := send(t, "GET", k.data.URL, "shop.localhost")
	if res.StatusCode != 503 || res.Header.Get(PageHeader) != "starting" || !strings.Contains(body, "正在啟動") {
		t.Errorf("得到 %d %v %q", res.StatusCode, res.Header, body)
	}
}
