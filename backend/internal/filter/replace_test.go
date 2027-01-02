package filter_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"devdomain/internal/config"
)

func TestReplace(t *testing.T) {
	saw := http.Header{}
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		saw = r.Header.Clone()
		kind := r.URL.Query().Get("type")
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Etag", `"v1"`)
		w.Header().Set("Last-Modified", "Sat, 27 Dec 2025 08:00:00 GMT")
		body := "<title>Shop</title> price 12 and 345"
		if r.URL.Path == "/part" {
			w.WriteHeader(http.StatusPartialContent)
		}
		if r.URL.Path == "/zip" {
			w.Header().Set("Content-Encoding", "gzip")
		}
		if r.URL.Path == "/long" {
			body += strings.Repeat("Shop ", 40_000)
		}
		for i := 0; i < len(body); i += 7 { // 分成很多段送
			io.WriteString(w, body[i:min(len(body), i+7)])
			if i < 700 {
				w.(http.Flusher).Flush()
			}
		}
	}, func(o *config.Options) {
		o.Replace = []config.Replace{{From: "Shop", To: "Store"}, {Off: true, From: "price", To: "?"}, {From: "Store", To: "My Store"}}
	})
	const plain = "<title>Shop</title> price 12 and 345"
	a := b.ask("/?type=text/html", "", "Accept-Encoding", "gzip, br", "If-None-Match", `"v1"`)
	if a.body != "<title>My Store</title> price 12 and 345" || a.header.Get("Etag") != "" || a.header.Get("Last-Modified") != "" || a.header.Get("Content-Length") != "" {
		t.Errorf("照順序換，後面的看得到前面換好的：%+v", a)
	}
	if saw.Get("Accept-Encoding") != "identity" || saw.Get("If-None-Match") != "" {
		t.Errorf("要請伺服器給完整的、沒有壓縮的內容：%v", saw)
	}
	if d := b.newest(); d.Replaced != 2 {
		t.Errorf("詳細要寫換了幾個地方，得到 %d", d.Replaced)
	}
	for _, path := range []string{"/?type=image/png", "/part?type=text/html", "/zip?type=text/html"} {
		if a := b.ask(path, ""); a.body != plain || a.header.Get("Etag") != `"v1"` {
			t.Errorf("%s 不能動：%+v", path, a)
		}
	}
	if a := b.ask("HEAD /?type=text/html", ""); a.header.Get("Content-Length") != "" || a.header.Get("Etag") != "" {
		t.Errorf("HEAD 要跟 GET 一樣：%v", a.header)
	}

	b.options(func(o *config.Options) {
		o.Replace = []config.Replace{{From: `(\d)(\d+)`, To: "$2x$1", Regex: true}, {From: "Shop", To: "Store"}, {From: `^<title>`, To: "$$", Regex: true}}
	})
	if a := b.ask("/?type=text/html", ""); a.body != "$Store</title> price 2x1 and 45x3" {
		t.Errorf("得到 %q", a.body)
	}
	if a := b.ask("/?type=text/event-stream", ""); a.body != plain {
		t.Errorf("持續推送的不能等收完才換：%q", a.body)
	}
	b.set(func(c *config.Config) { c.Settings.HoldSize = "64KB" })
	if a := b.ask("/long?type=text/html", ""); !strings.HasPrefix(a.body, plain+"Shop ") || len(a.body) != len(plain)+200_000 {
		t.Errorf("太大的照原樣送，不能少：%d %.60q", len(a.body), a.body)
	}
}
