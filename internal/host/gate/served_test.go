package gate

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"devdomain/internal/host/control"
	"devdomain/internal/testkit/freeport"
)

// who 是回應上寫的：接到哪裡。伺服器自己送的同名標頭要被蓋掉，不能有兩個。
func who(t *testing.T, res *http.Response) string {
	t.Helper()
	all := res.Header.Values(control.ServedHeader)
	if len(all) != 1 {
		t.Errorf("%s 要剛好一個，得到 %v", control.ServedHeader, all)
		return ""
	}
	return all[0]
}

// liar 是會自己送 X-DevDomain-Served 的伺服器，例如後面又接了一套 DevDomain。
func liar(t *testing.T) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(control.ServedHeader, "localhost:1; branch=fake")
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestServedHeader(t *testing.T) {
	const page = "https://shop.localhost"
	s := liar(t)
	port := portOf(s)
	at := "localhost:" + strconv.Itoa(port)
	k := open(t, 443, running("", "web", port, 1, "127.0.0.1", 3000), running("fix-cart", "web", port, 2, "127.0.0.1", 3000), running("", "api", port, 3, "127.0.0.1", 5000))
	for name, c := range map[string]struct {
		want string
		res  func() *http.Response
	}{
		"主資料夾":       {at, func() *http.Response { r, _ := send(t, "GET", k.data.URL, "shop.localhost"); return r }},
		"分支":         {at + "; branch=fix-cart", func() *http.Response { r, _ := send(t, "GET", k.data.URL, "shop-fix-cart.localhost"); return r }},
		"分支沒開的用主資料夾": {at, func() *http.Response { r, _ := send(t, "GET", k.data.URL, "api.shop-fix-cart.localhost"); return r }},
		"直接接到 port": {at, func() *http.Response {
			r, _ := send(t, "GET", k.data.URL, "my.test", control.ToHeader, toPort(port))
			return r
		}},
		"沒有設定這個網域": {"devdomain", func() *http.Response { r, _ := send(t, "GET", k.data.URL, "nope.localhost"); return r }},
		"加進頁面的程式":  {"devdomain", func() *http.Response { r, _ := send(t, "GET", k.data.URL+ConnectPath, "shop.localhost"); return r }},
		"直接同意的事前詢問": {"devdomain", func() *http.Response {
			r, _ := send(t, "OPTIONS", k.data.URL, "api.shop.localhost", "Origin", page, "Access-Control-Request-Method", "PUT")
			return r
		}},
		"資料夾": {"devdomain", func() *http.Response {
			r, _ := send(t, "GET", k.data.URL, "docs.localhost", control.ToHeader, control.To{Folder: t.TempDir(), Browse: true}.String())
			return r
		}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := who(t, c.res()); got != c.want {
				t.Errorf("得到 %q，要的是 %q", got, c.want)
			}
		})
	}
}

// 連不到的時候照樣寫原本要接到哪裡，另外的標頭會說明是提示頁。
func TestServedHeaderWhenDown(t *testing.T) {
	closed := freeport.Pick(t)
	k := open(t, 443, running("fix-cart", "web", closed, 1, "127.0.0.1", 3000))
	res, _ := send(t, "GET", k.data.URL, "my.test", control.ToHeader, toPort(closed))
	if got := who(t, res); got != "localhost:"+strconv.Itoa(closed) || res.Header.Get(PageHeader) != "unreachable" {
		t.Errorf("得到 %q %v", got, res.Header)
	}
	res, _ = send(t, "GET", k.data.URL, "shop-fix-cart.localhost")
	if got := who(t, res); got != "localhost:"+strconv.Itoa(closed)+"; branch=fix-cart" || res.Header.Get(PageHeader) != "stopped" {
		t.Errorf("得到 %q %v", got, res.Header)
	}
}

func TestServedHeaderElsewhere(t *testing.T) {
	far := distant(t)
	host := strings.TrimPrefix(far.URL, "https://")
	k, usual := away(t, far.URL+"/search", true)
	res, _ := send(t, "GET", k.data.URL, "api.shop.localhost")
	if got := who(t, res); got != host {
		t.Errorf("別台主機要寫主機和 port，得到 %q", got)
	}
	res, _ = send(t, "GET", "http://127.0.0.1:"+strconv.Itoa(usual), "localhost:"+strconv.Itoa(usual))
	if got := who(t, res); got != host {
		t.Errorf("從平常的 port 打開也要看得到，得到 %q", got)
	}
	k, _ = away(t, "http://devdomain-no-such-host.invalid", false)
	res, _ = send(t, "GET", k.data.URL, "api.shop.localhost")
	if got := who(t, res); got != "devdomain-no-such-host.invalid:80" {
		t.Errorf("網址沒寫 port 時照協定補上，得到 %q", got)
	}
}

func TestServedHeaderOnUpgrade(t *testing.T) {
	s := app(t, "127.0.0.1", nil)
	k := open(t, 443, running("", "web", portOf(s.URL), 1, "127.0.0.1", 0))
	c, err := net.Dial("tcp", k.data.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "GET /hmr HTTP/1.1\r\nHost: shop.localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil || res.StatusCode != 101 {
		t.Fatalf("沒有升級：%v %v", res, err)
	}
	if got := who(t, res); got != "localhost:"+strconv.Itoa(portOf(s.URL)) {
		t.Errorf("得到 %q", got)
	}
}
