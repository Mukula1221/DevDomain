package filter_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/fcgi"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devdomain/internal/config"
)

// 經過中間層時，PHP 還是要知道瀏覽器用的是 https、從哪裡連來。
func TestPHPThroughTheFilter(t *testing.T) {
	w := open(t, http.NotFoundHandler())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	type ran struct {
		Script, URI, Remote, Body string
		HTTPS                     bool
	}
	go fcgi.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			w.WriteHeader(404)
		}
		r.ParseForm()
		json.NewEncoder(w).Encode(ran{fcgi.ProcessEnv(r)["SCRIPT_FILENAME"], r.URL.RequestURI(), r.RemoteAddr, r.PostForm.Get("user"), r.TLS != nil})
	}))
	folder := filepath.Join(w.e.SitesDir, "shop")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.php": "<?php", "404.html": "找不到"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	site := func(filtered bool) func(*config.Site) {
		return func(s *config.Site) {
			s.Type, s.Folder, s.PHPRoot, s.Targets = config.TypePHP, "shop", "/app", []string{l.Addr().String()}
			s.Options.Limit = filtered
			if filtered {
				s.Options.ErrorPages = []config.ErrorPage{{Status: "404", Path: "/404.html"}}
			}
		}
	}
	w.add("plain", site(false))
	w.add("through", site(true))
	for _, domain := range []string{"plain", "through"} {
		res, body := w.send(w.h2, "POST", domain, "/login?x=1", strings.NewReader("user=amy"), "Content-Type", "application/x-www-form-urlencoded")
		var got ran
		if err := json.Unmarshal(body, &got); err != nil || got.Script != "/app/index.php" || got.URI != "/login?x=1" || !got.HTTPS || !strings.HasPrefix(got.Remote, "127.0.0.1") || got.Body != "amy" {
			t.Errorf("%s 得到 %d %s", domain, res.StatusCode, body)
		}
	}
	if res, body := w.send(w.h2, "GET", "through", "/gone", nil, "Accept", "text/html"); res.StatusCode != 404 || string(body) != "找不到" {
		t.Errorf("要換成網站自己的錯誤頁，得到 %d %q", res.StatusCode, body)
	}
}
