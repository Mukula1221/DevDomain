package filter_test

import (
	"cmp"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
)

// 正在記的時候，只請伺服器用解得開的壓縮方式。
func TestOnlyGzip(t *testing.T) {
	saw := ""
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { saw = r.Header.Get("Accept-Encoding") }, nil)
	for asked, want := range map[string]string{
		"gzip, deflate, br, zstd": "gzip", "br;q=1.0, gzip;q=0.8, *;q=0.1": "gzip", "GZIP": "gzip", "br, zstd": "identity", "gzip;q=0, br": "identity", "gzip; q=0.0": "identity", "": "",
	} {
		b.ask("/", "", "Accept-Encoding", asked)
		if saw != want {
			t.Errorf("%q 得到 %q，要的是 %q", asked, saw, want)
		}
	}
}

// 接到哪裡：Caddy 直接連的看位址，經過 devdomain-host 的照它說的，分支才留得住。
func TestServed(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		for name, key := range map[string]string{"X-DevDomain-Up": "up", "X-DevDomain-Served": "at"} {
			if v := r.URL.Query().Get(key); v != "" {
				w.Header().Set(name, v)
			}
		}
	}, nil)
	b.e.HostToken, b.e.HostPort = "secret", 8901
	b.set(func(c *config.Config) { c.Settings.HostAddress = "192.168.127.254" })
	for _, x := range []struct{ up, at, want string }{
		{"", "localhost:53211; branch=fix-cart", "localhost:53211; branch=fix-cart"},
		{"192.168.127.254:8901", "localhost:53211; branch=fix-cart", "localhost:53211; branch=fix-cart"},
		{"192.168.127.254:8901", "devdomain", "devdomain"},
		{"192.168.127.254:5173", "", "localhost:5173"},
		{"192.168.127.254:5173", "nas:1; branch=fake", "localhost:5173"}, // 伺服器自己送的不算
		{"nas:8080", "mock", "nas:8080"},
		{"/run/devdomain/to/ab12cd34.5174.sock", "", "localhost:5174"},
		{"/run/devdomain/to/ab12cd34.5174.sock", "cache", "localhost:5174"},
		{"", "", ""}, // Caddy 自己回答的，例如固定的文字
	} {
		a := b.ask("/?"+url.Values{"up": {x.up}, "at": {x.at}}.Encode(), "")
		if got := a.header.Get("X-DevDomain-Served"); got != x.want || a.header.Get("X-DevDomain-Up") != "" {
			t.Errorf("%+v 得到 %q %v", x, got, a.header)
		}
		d := b.newest()
		if got := (control.Served{Target: d.Target, Branch: d.Branch, By: d.By}).String(); got != cmp.Or(x.want, "devdomain") {
			t.Errorf("%+v 記下的是 %q", x, got)
		}
	}
}

// 加進網頁的程式和它送回來的錯誤，不是網站的內容，照原樣往下送。
func TestOwnPathsAreLeftAlone(t *testing.T) {
	copied := make(chan string, 10)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { copied <- r.URL.Path }))
	defer other.Close()
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Cache-Control", "max-age=60")
		io.WriteString(w, "real localhost")
	}, func(o *config.Options) {
		o.Mocks = []config.Mock{{Path: "/*", Body: "mock"}}
		o.Limit, o.LimitCount, o.LimitPer = true, 1, "1h"
		o.Cache, o.Mirror, o.MirrorTarget = true, true, strings.TrimPrefix(other.URL, "http://")
		o.Network, o.NetworkFail, o.NetworkFailStatus = true, 100, 503
		o.Replace = []config.Replace{{From: "localhost", To: "changed"}}
	})
	for _, what := range []string{"/.devdomain/connect.js", "/.devdomain/connect.js", "POST /.devdomain/console"} {
		if a := b.ask(what, ""); a.status != 200 || a.body != "real localhost" || a.header.Get("Cache-Status") != "" {
			t.Errorf("%s 得到 %+v", what, a)
		}
		if d := b.newest(); d.By != "" || d.Mirror != nil || d.Network != nil || d.Replaced != 0 {
			t.Errorf("%s 記下的是 %+v", what, d)
		}
	}
	if a := b.ask("/page", ""); a.status != 503 {
		t.Errorf("別的路徑照樣有作用，得到 %+v", a)
	}
	select {
	case path := <-copied:
		if path != "/page" {
			t.Errorf("不能複製出去：%s", path)
		}
	default:
	}
}
