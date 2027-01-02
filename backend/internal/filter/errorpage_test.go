package filter_test

import (
	"io"
	"net/http"
	"testing"

	"devdomain/internal/config"
)

func TestErrorPages(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Etag", `"1"`)
		w.Header().Set("X-Kept", "yes")
		switch r.URL.Path {
		case "/sorry.html":
			w.Header().Set("Content-Type", "text/html; charset=big5")
			io.WriteString(w, "sorry "+r.Header.Get("Cookie"))
			return
		case "/notice":
			w.Header().Set("X-DevDomain-Page", "stopped")
			w.WriteHeader(502)
		case "/nofile":
			w.Header().Set("X-DevDomain-Page", "nofile")
			w.WriteHeader(404)
		case "/broken":
			w.WriteHeader(500)
		case "/busy":
			w.WriteHeader(503)
		case "/gone":
			w.WriteHeader(410)
		case "/missing":
			w.WriteHeader(404)
		}
		io.WriteString(w, "real")
	}, func(o *config.Options) {
		o.ErrorPages = []config.ErrorPage{
			{Off: true, Status: "404", Body: "off"},
			{Status: "404 410", Body: "<h1>找不到</h1>"},
			{Status: "503", Path: "/not-there"},
			{Status: "5xx", Path: "sorry.html"},
		}
		o.Mocks = []config.Mock{{Path: "/mock", Status: 404, Body: "mock"}}
	})
	html := []string{"Accept", "text/html,*/*", "Cookie", "a=1"}
	for path, want := range map[string]struct {
		status int
		body   string
		kind   string
	}{
		"/":            {200, "real", "application/json"},
		"/missing":     {404, "<h1>找不到</h1>", "text/html; charset=utf-8"},
		"/gone":        {410, "<h1>找不到</h1>", "text/html; charset=utf-8"},
		"/broken":      {500, "sorry a=1", "text/html; charset=big5"},
		"/nofile":      {404, "<h1>找不到</h1>", "text/html; charset=utf-8"},
		"/notice":      {502, "real", "application/json"},
		"/mock":        {404, "mock", "text/plain; charset=utf-8"},
		"HEAD /broken": {500, "", "text/html; charset=big5"},
	} {
		a := b.ask(path, "", html...)
		if a.status != want.status || a.body != want.body || a.header.Get("Content-Type") != want.kind {
			t.Errorf("%s 得到 %d %q %v", path, a.status, a.body, a.header)
		}
		if swapped := want.kind != "application/json" && path != "/mock"; swapped && (a.header.Get("Etag") != "" || a.header.Get("X-Kept") != "yes" || a.header.Get("X-DevDomain-Page") != "") {
			t.Errorf("%s 只換跟內容有關的標頭：%v", path, a.header)
		}
	}
	if a := b.ask("/busy", "", html...); a.status != 503 || a.body != "real" {
		t.Errorf("拿不到錯誤頁時照原本的，得到 %d %q", a.status, a.body)
	}
	if a := b.ask("/missing", "", "Accept", "application/json"); a.body != "real" {
		t.Errorf("程式要 JSON 時不能給網頁，得到 %q", a.body)
	}
}
