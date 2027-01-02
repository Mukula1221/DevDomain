package share

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
)

func TestAddressesInText(t *testing.T) {
	to := map[string]string{"shop.localhost": "10.0.0.2:1", "shop.localhost:443": "10.0.0.2:1", "api.shop.localhost": "10.0.0.2:2", "localhost:3000": "10.0.0.2:1", "[::1]:3000": "10.0.0.2:1"}
	for text, want := range map[string]string{
		`<a href="https://shop.localhost/cart">`:                     `<a href="http://10.0.0.2:1/cart">`,
		`fetch('https://API.shop.localhost')`:                        `fetch('http://10.0.0.2:2')`,
		`<img src="//api.shop.localhost/a.png">`:                     `<img src="//10.0.0.2:2/a.png">`,
		`{"api":"https:\/\/api.shop.localhost\/v1"}`:                 `{"api":"http:\/\/10.0.0.2:2\/v1"}`,
		`?next=https%3A%2F%2Fshop.localhost%3A443%2Fcart`:            `?next=http%3A%2F%2F10.0.0.2%3A1%2Fcart`,
		`new WebSocket("wss://shop.localhost:443/hmr")`:              `new WebSocket("ws://10.0.0.2:1/hmr")`,
		`http://localhost:3000/ ws://[::1]:3000/`:                    `http://10.0.0.2:1/ ws://10.0.0.2:1/`,
		`https://shop.localhost.`:                                    `http://10.0.0.2:1.`,
		`http://localhost:30001 http://localhost:300`:                `http://localhost:30001 http://localhost:300`,
		`https://shop.localhost.evil.test https://my-shop.localhost`: `https://shop.localhost.evil.test https://my-shop.localhost`,
		`https://shop.localhost:8443 shop.localhost // note`:         `https://shop.localhost:8443 shop.localhost // note`,
		"data: https://shop.localhost\n\n":                           "data: http://10.0.0.2:1\n\n",
	} {
		if got := string(swap([]byte(text), to)); got != want {
			t.Errorf("%s\n得到 %s\n要的 %s", text, got, want)
		}
		// 一次只讀到一個字，網址被切開也要換得到
		b, err := io.ReadAll(&swapper{ReadCloser: io.NopCloser(iotest.OneByteReader(strings.NewReader(text))), to: to})
		if err != nil || string(b) != want {
			t.Errorf("分段讀 %s\n得到 %s %v", text, b, err)
		}
	}
}

// 熱更新和串流的回應要馬上送出去，不能卡著等後面的。
func TestStreamIsNotHeldUp(t *testing.T) {
	r, w := io.Pipe()
	s := &swapper{ReadCloser: r, to: map[string]string{"shop.localhost": "10.0.0.2:1"}}
	go w.Write([]byte("data: https://shop.localhost\n\n"))
	b := make([]byte, 100)
	n, err := s.Read(b)
	if err != nil || string(b[:n]) != "data: http://10.0.0.2:1\n\n" {
		t.Errorf("得到 %q %v", b[:n], err)
	}
	w.Close()
}

func TestResponseIsRewritten(t *testing.T) {
	k := open(t)
	link := k.share("shop.localhost", "api.shop.localhost")
	real := func(host string) string { return host + ":" + strconv.Itoa(k.s.o.HTTPSPort) }
	shop, api := strings.TrimPrefix(k.doorOf(link.ID, "shop.localhost"), "http://"), strings.TrimPrefix(k.doorOf(link.ID, "api.shop.localhost"), "http://")
	k.answer = func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		switch r.URL.Path {
		case "/login":
			h.Add("Set-Cookie", "sid=1; Path=/; Domain=shop.localhost; Secure; HttpOnly; SameSite=None")
			h.Add("Set-Cookie", "__Host-csrf=2; Path=/; Secure; SameSite=Strict")
			h.Set("Location", "https://"+real("shop.localhost")+"/home")
			w.WriteHeader(302)
		case "/data":
			h.Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			h.Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"origin":%q,"referer":%q,"csrf":%q}`, r.Header.Get("Origin"), r.Header.Get("Referer"), r.Header.Get("Cookie"))
		case "/image":
			h.Set("Content-Type", "image/png")
			h.Set("Content-Length", "22")
			fmt.Fprint(w, "https://shop.localhost")
		default:
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Content-Security-Policy", "default-src 'self'; connect-src https://"+real("api.shop.localhost")+"; upgrade-insecure-requests")
			h.Set("Strict-Transport-Security", "max-age=1")
			h.Set("Alt-Svc", `h3=":443"`)
			body := `<head></head><script>fetch("https://` + real("api.shop.localhost") + `/x"); fetch("http://localhost:5000/y"); fetch("http://localhost:7000/z")</script>` + r.Header.Get("Sec-Fetch-Dest") + r.Header.Get("Accept-Encoding")
			h.Set("Content-Length", strconv.Itoa(len(body)))
			fmt.Fprint(w, body)
		}
	}
	p := &phone{t: t}
	p.get(link.URL)
	page := "http://" + shop

	res := p.do("GET", page+"/", "Accept", "text/html,*/*")
	b, err := io.ReadAll(res.Body)
	want := `<head><script src="/.devdomain/share.js"></script></head><script>fetch("http://` + api + `/x"); fetch("http://` + api + `/y"); fetch("http://localhost:7000/z")</script>documentidentity`
	if err != nil || string(b) != want {
		t.Errorf("得到 %s %v\n要的 %s", b, err, want)
	}
	if got := res.Header.Get("Content-Security-Policy"); got != "default-src 'self'; connect-src http://"+api {
		t.Errorf("CSP 是 %q", got)
	}
	if res.Header.Get("Strict-Transport-Security") != "" || res.Header.Get("Alt-Svc") != "" {
		t.Errorf("手機上只有 http：%v", res.Header)
	}

	res = p.do("GET", page+"/login")
	if got := res.Header.Get("Location"); got != page+"/home" {
		t.Errorf("轉址到 %s", got)
	}
	if got := res.Header.Values("Set-Cookie"); len(got) != 2 || got[0] != "sid=1; Path=/; HttpOnly; SameSite=Lax" || got[1] != "dd-Host-csrf=2; Path=/; SameSite=Strict" {
		t.Errorf("cookie 是 %q", got)
	}

	res = p.do("GET", "http://"+api+"/data", "Origin", page, "Referer", page+"/cart")
	b, _ = io.ReadAll(res.Body)
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != page {
		t.Errorf("瀏覽器要看到手機上的網址，得到 %s", got)
	}
	for _, r := range k.forwarded() {
		if r.URL.Path != "/data" {
			continue
		}
		if o, f, c := r.Header.Get("Origin"), r.Header.Get("Referer"), r.Header.Get("Cookie"); o != "https://"+real("shop.localhost") || f != o+"/cart" || !strings.Contains(c, "__Host-csrf=2") || !strings.Contains(c, "sid=1") || strings.Contains(c, "dd") {
			t.Errorf("網站要看到平常的網址，得到 %s %s %s", o, f, c)
		}
	}
	if status, text := p.get(page + "/image"); status != 200 || text != "https://shop.localhost" {
		t.Errorf("不是文字的不能動，得到 %q", text)
	}
}

// 瀏覽器抓別的 port 時預設不帶 cookie，帶了對方才會給內容。
func TestTagsBringTheCookie(t *testing.T) {
	others := []string{"//10.0.0.2:2"}
	for text, want := range map[string]string{
		`<script type="module" src="http://10.0.0.2:2/@vite/client"></script>`:              `<script crossorigin="use-credentials" type="module" src="http://10.0.0.2:2/@vite/client"></script>`,
		`<link rel="stylesheet" crossorigin href="http://10.0.0.2:2/a.css">`:                `<link crossorigin="use-credentials" rel="stylesheet" href="http://10.0.0.2:2/a.css">`,
		`<link rel=modulepreload crossorigin=anonymous href=//10.0.0.2:2/a.js>`:             `<link crossorigin="use-credentials" rel=modulepreload href=//10.0.0.2:2/a.js>`,
		`<script type="module">import R from 'http://10.0.0.2:2/@react-refresh'</script>`:   `<script crossorigin="use-credentials" type="module">import R from 'http://10.0.0.2:2/@react-refresh'</script>`,
		`<script type="module">import 'https://cdn.test/a.js'</script>`:                     `<script type="module">import 'https://cdn.test/a.js'</script>`,
		`<script type="module" src="/main.js"></script><img src="http://10.0.0.2:2/a.png">`: `<script type="module" src="/main.js"></script><img src="http://10.0.0.2:2/a.png">`,
		`<script crossorigin src="https://cdn.test/a.js"></script>`:                         `<script crossorigin src="https://cdn.test/a.js"></script>`,
	} {
		if got := string(credentials([]byte(text), others)); got != want {
			t.Errorf("%s\n得到 %s\n要的 %s", text, got, want)
		}
		b, err := io.ReadAll(&swapper{ReadCloser: io.NopCloser(iotest.OneByteReader(strings.NewReader(text))), to: map[string]string{"shop.localhost": "10.0.0.2:1"}, others: others})
		if err != nil || string(b) != want {
			t.Errorf("分段讀 %s\n得到 %s %v", text, b, err)
		}
	}
}

func TestAskingBeforehand(t *testing.T) {
	k := open(t)
	link := k.share("shop.localhost", "api.shop.localhost")
	page, api := base(link.URL), k.doorOf(link.ID, "api.shop.localhost")
	stranger := &phone{t: t}
	ask := func(origin string) *http.Response {
		return stranger.do("OPTIONS", api+"/data", "Origin", origin, "Access-Control-Request-Method", "PUT", "Access-Control-Request-Headers", "x-a")
	}
	if res := ask(page); res.StatusCode != http.StatusNoContent || res.Header.Get("Access-Control-Allow-Origin") != page || res.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("得到 %d %v", res.StatusCode, res.Header)
	}
	for _, origin := range []string{"http://evil.test", "https://shop.localhost", "null"} {
		if res := ask(origin); res.StatusCode != http.StatusForbidden || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s 得到 %d %v", origin, res.StatusCode, res.Header)
		}
	}
	if n := len(k.forwarded()); n != 0 {
		t.Errorf("事前詢問不用轉給網站，轉了 %d 個", n)
	}
	k.answer = func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Access-Control-Allow-Origin", "*") }
	p := &phone{t: t}
	p.get(link.URL)
	if res := p.do("GET", api+"/data", "Origin", page); res.Header.Get("Access-Control-Allow-Origin") != page || res.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("帶 cookie 的時候不能回 *，得到 %v", res.Header)
	}
	if res := p.do("GET", api+"/data", "Origin", "http://evil.test"); res.Header.Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("別的網站的頁面不能帶 cookie 來拿，得到 %v", res.Header)
	}
}

func TestScriptForThePage(t *testing.T) {
	k := open(t)
	link := k.share("shop.localhost", "api.shop.localhost")
	p := &phone{t: t}
	p.get(link.URL)
	_, text := p.get(base(link.URL) + scriptPath)
	api := strings.TrimPrefix(k.doorOf(link.ID, "api.shop.localhost"), "http://")
	for _, want := range []string{`"localhost:5000":"` + api + `"`, `"api.shop.localhost":"` + api + `"`, `"` + api + `":"` + api + `"`, "phone = true"} {
		if !strings.Contains(text, want) {
			t.Errorf("少了 %s", want)
		}
	}
	if strings.Contains(text, "other.localhost") || strings.Contains(text, "localhost:7000") {
		t.Error("沒有分享的不能寫在裡面")
	}
}
