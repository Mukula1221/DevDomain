package caddyfile

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/fcgi"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
)

// ran 是假的 PHP-FPM 收到的。
type ran struct {
	Script, Root, URI, HTTPS, Remote, Method, Host, Body string
}

// fpm 是假的 PHP-FPM，把收到的照原樣回報。
func fpm(t *testing.T) (port string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go fcgi.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env := fcgi.ProcessEnv(r)
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		https := env["HTTPS"]
		if r.TLS != nil && https == "" { // Go 看到 HTTPS=on 時會收走，改成 r.TLS
			https = "on"
		}
		json.NewEncoder(w).Encode(ran{env["SCRIPT_FILENAME"], env["DOCUMENT_ROOT"], r.URL.RequestURI(), https, r.RemoteAddr, r.Method, r.Host, string(body)})
	}))
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

func phpSite(domain, folder, root, port string, change ...func(*config.Site)) config.Site {
	s := proxySite(domain, port)
	s.Type, s.Folder, s.PHPRoot = config.TypePHP, folder, root
	for _, f := range change {
		f(&s)
	}
	return s
}

func (r reply) ran(t *testing.T) (out ran) {
	t.Helper()
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatalf("沒有交給 PHP：%d %q", r.status, r.body)
	}
	return out
}

// 資料夾在 sites 裡面，Caddy 自己看得到。
func TestPHP(t *testing.T) {
	t.Parallel()
	port := fpm(t)
	shop := phpSite("shop.localhost", "shop", "/var/www/html", port)
	shop.Rules = []config.Rule{{Path: "/blog", StripPrefix: true, Action: phpSite("x", "blog", "", port).Action}}
	s := startCaddy(t, newConfig(t, shop, phpSite("closed.localhost", "shop", "", "1")), map[string]string{
		"shop/index.php": "<?php", "shop/admin/index.php": "<?php", "shop/style.css": "body{}", "shop/pay.php": "<?php", "shop/docs/a.txt": "a", "blog/index.php": "<?php", "blog/logo.svg": "<svg/>",
	})
	for path, want := range map[string]ran{
		"/":                    {Script: "/var/www/html/index.php", URI: "/"},
		"/products/12?page=2":  {Script: "/var/www/html/index.php", URI: "/products/12?page=2"},
		"/pay.php?id=1":        {Script: "/var/www/html/pay.php", URI: "/pay.php?id=1"},
		"/index.php/cart/a":    {Script: "/var/www/html/index.php", URI: "/index.php/cart/a"},
		"/admin/":              {Script: "/var/www/html/admin/index.php", URI: "/admin/"},
		"/blog/posts/1?draft=": {Script: filepath.Join(s.env.SitesDir, "blog", "index.php"), URI: "/blog/posts/1?draft="},
	} {
		got := s.get(t, s.https("shop.localhost", path)).ran(t)
		if got.Script != want.Script || got.URI != want.URI || got.HTTPS != "on" || !strings.HasPrefix(got.Remote, "127.0.0.1") || !strings.HasPrefix(got.Host, "shop.localhost") {
			t.Errorf("%s 得到 %+v", path, got)
		}
	}
	if got := s.do(t, "POST", s.https("shop.localhost", "/login"), "user=amy", "Content-Type", "application/x-www-form-urlencoded").ran(t); got.Method != "POST" || got.Body != "user=amy" {
		t.Errorf("表單要送到 PHP：%+v", got)
	}
	for path, want := range map[string]string{"/style.css": "body{}", "/docs/a.txt": "a", "/blog/logo.svg": "<svg/>"} {
		if r := s.get(t, s.https("shop.localhost", path)); r.status != 200 || r.body != want {
			t.Errorf("%s 要直接給檔案，得到 %d %q", path, r.status, r.body)
		}
	}
	s.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for path, want := range map[string]string{"/admin?a=1": "/admin/?a=1", "/blog": "/blog/"} {
		if r := s.get(t, s.https("shop.localhost", path)); r.status != 307 || r.header.Get("Location") != want {
			t.Errorf("%s 要補上結尾的 /，得到 %d %s", path, r.status, r.header.Get("Location"))
		}
	}
	if r := s.get(t, s.https("closed.localhost", "/"), "Accept", "text/html"); r.status != 502 || !strings.Contains(r.body, "<h1>localhost:1 沒有回應</h1>") {
		t.Errorf("PHP-FPM 沒開時要說，得到 %d %s", r.status, r.body)
	}
}

// 資料夾在電腦上，先問 devdomain-host 是檔案還是要由 PHP 回答。
func TestPHPOnComputer(t *testing.T) {
	t.Parallel()
	port := fpm(t)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if to, ok := control.ParseTo(r.Header.Get(control.ToHeader)); !ok || !to.PHP || to.Folder != `C:\work\shop` || r.Header.Get(control.TokenHeader) != "secret-token" || r.Method != "GET" || len(body) > 0 {
			t.Errorf("問的時候不能動到內容：%s %q %+v", r.Method, body, to)
		}
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/style.css":
			io.WriteString(w, "body{}")
		case "/lost":
			w.Header().Set("X-DevDomain-Page", "nofolder")
			w.WriteHeader(404)
		case "/我的/":
			w.Header().Set(control.RunHeader, "/%E6%88%91%E7%9A%84/index.php")
			w.WriteHeader(204)
		default:
			w.Header().Set(control.RunHeader, "/index.php")
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(srv.Close)
	on := func(e *Env) { e.HostPort = portOf(t, srv.URL) }
	s := startCaddy(t, newConfig(t, phpSite("shop.localhost", `C:\work\shop`, "/app", port), phpSite("native.localhost", `C:\work\shop`, "", port)), nil, on)
	for path, want := range map[string]string{"/products/1?a=b": "/app/index.php", "/pay.php": "/app/pay.php", "/%E6%88%91%E7%9A%84/": "/app/我的/index.php"} {
		if got := s.get(t, s.https("shop.localhost", path)).ran(t); got.Script != want || got.URI != path || got.HTTPS != "on" {
			t.Errorf("%s 得到 %+v", path, got)
		}
	}
	for path, want := range map[string]string{"/products/1": "C:/work/shop/index.php", "/a/pay.php/x": "C:/work/shop/a/pay.php"} {
		if got := s.get(t, s.https("native.localhost", path)).ran(t); got.Script != want || got.Root != "C:/work/shop" {
			t.Errorf("PHP 直接裝在 Windows 上，%s 得到 %+v", path, got)
		}
	}
	if got := s.do(t, "POST", s.https("shop.localhost", "/login"), "user=amy").ran(t); got.Method != "POST" || got.Body != "user=amy" {
		t.Errorf("表單要送到 PHP：%+v", got)
	}
	if r := s.get(t, s.https("shop.localhost", "/style.css")); r.body != "body{}" {
		t.Errorf("檔案直接給，得到 %d %q", r.status, r.body)
	}
	if r := s.get(t, s.https("shop.localhost", "/lost"), "Accept", "text/html"); r.status != 404 || r.header.Get("X-DevDomain-Page") != "nofolder" {
		t.Errorf("找不到資料夾時要說，得到 %d %v", r.status, r.header)
	}
	if len(asked) == 0 || strings.Contains(strings.Join(asked, " "), ".php") {
		t.Errorf(".php 的不用問：%q", asked)
	}
}
