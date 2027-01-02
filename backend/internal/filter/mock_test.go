package filter_test

import (
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/filter"
	"devdomain/internal/host/control"
)

func TestMock(t *testing.T) {
	asked := 0
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		asked++
		io.WriteString(w, "real "+r.Method)
	}, func(o *config.Options) {
		o.Mocks = []config.Mock{
			{Off: true, Path: "/api/cart", Body: "off"},
			{Method: "POST", Path: "/api/cart", Status: 201, Body: `{"id":1}`, Headers: []config.Header{{Name: "Content-Type", Value: "application/json"}, {Name: "X-Many", Value: "1"}, {Name: "X-Many", Value: "2"}}, Delay: "150ms"},
			{Path: "/api/users/*", Body: "any method"},
			{Path: "/api/users/1", Body: "too late"},
			{Path: "/logo", Body: "AAEC", Base64: true, Headers: []config.Header{{Name: "Cache-Control", Value: "max-age=60"}}},
			{Path: "/none", Status: 204},
		}
	})
	a := b.ask("POST /api/cart?x=1", "apple")
	if a.status != 201 || a.body != `{"id":1}` || a.header.Get("Content-Type") != "application/json" || len(a.header.Values("X-Many")) != 2 || a.header.Get("Cache-Control") != "no-store" || a.header.Get("X-DevDomain-Served") != "mock" || a.took < 150*time.Millisecond {
		t.Errorf("得到 %+v", a)
	}
	d := b.newest()
	if d.Mock == nil || d.Mock.Path != "/api/cart" || d.Mock.Method != "POST" || d.Status != 201 || d.By != control.ByMock || d.Target != "" {
		t.Errorf("詳細要看得出來是假回應：%+v", d)
	}
	if c, _ := b.f.Content(d.UUID, filter.Ask); string(c.Data) != "apple" {
		t.Errorf("請求的內容也要記：%q", c.Data)
	}
	for what, want := range map[string]string{
		"/api/cart": "real GET", "DELETE /api/users/1": "any method", "/logo": "\x00\x01\x02", "/none": "", "HEAD /api/users/2": "", "/other": "real GET",
	} {
		if a := b.ask(what, ""); a.body != want {
			t.Errorf("%s 得到 %q，要的是 %q", what, a.body, want)
		}
	}
	if a := b.ask("/logo", ""); a.header.Get("Cache-Control") != "max-age=60" {
		t.Errorf("自己寫的 Cache-Control 要留著：%v", a.header)
	}
	if a := b.ask("HEAD /api/users/2", ""); a.header.Get("Content-Length") != "10" {
		t.Errorf("HEAD 要說有多長：%v", a.header)
	}
	if asked != 2 {
		t.Errorf("有假回應的不用問伺服器，問了 %d 次", asked)
	}
	b.options(func(o *config.Options) { o.Mocks[1].Off = true })
	if a := b.ask("POST /api/cart", ""); a.body != "real POST" {
		t.Errorf("關掉之後馬上問伺服器，得到 %q", a.body)
	}
}

// 前端和後端的網域不一樣，後端沒開時沒有人回答瀏覽器的事前詢問。
func TestMockAnswersCrossOrigin(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "real") }, func(o *config.Options) {
		o.Mocks = []config.Mock{{Method: "PUT", Path: "/api/cart", Body: "ok", Headers: []config.Header{{Name: "Access-Control-Allow-Origin", Value: "https://old.localhost"}}}}
	})
	preflight := func(what, origin, method string) answer {
		return b.ask(what, "", "Origin", origin, "Access-Control-Request-Method", method, "Access-Control-Request-Headers", "content-type,x-a")
	}
	const page = "https://shop-fix-cart.localhost:8443"
	if a := preflight("OPTIONS /api/cart", page, "PUT"); a.status != 204 || a.header.Get("Access-Control-Allow-Origin") != page || a.header.Get("Access-Control-Allow-Methods") != "PUT" || a.header.Get("Access-Control-Allow-Headers") != "content-type,x-a" || a.header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("得到 %+v", a)
	}
	if a := b.ask("PUT /api/cart", "", "Origin", page); a.header.Get("Access-Control-Allow-Origin") != page || a.header.Get("Vary") != "Origin" {
		t.Errorf("存的時候是別的來源，要換成現在的：%v", a.header)
	}
	for _, origin := range []string{"http://localhost:3000", "http://127.0.0.1:3000", "https://shop.localhost"} {
		if a := b.ask("PUT /api/cart", "", "Origin", origin); a.header.Get("Access-Control-Allow-Origin") != origin {
			t.Errorf("%s 是這台電腦上的：%v", origin, a.header)
		}
	}
	if a := preflight("OPTIONS /api/cart", "https://evil.test", "PUT"); a.body != "real" {
		t.Errorf("外面的網站照舊問伺服器：%+v", a)
	}
	if a := b.ask("PUT /api/cart", "", "Origin", "https://evil.test"); a.header.Get("Access-Control-Allow-Origin") != "https://old.localhost" {
		t.Errorf("外面的網站不能放行：%v", a.header)
	}
	if a := preflight("OPTIONS /api/cart", page, "GET"); a.body != "real" {
		t.Errorf("沒有假回應的方法照舊問伺服器：%+v", a)
	}
}
