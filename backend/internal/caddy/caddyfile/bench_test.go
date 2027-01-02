package caddyfile

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devdomain/internal/config"
)

// 壓力測試的請求不留記錄，伺服器也看不出來。別人自己加標頭躲不掉。
func TestBenchLeavesNoTrace(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusInternalServerError)
		}
		fmt.Fprintf(w, "%q", r.Header.Values(BenchHeader))
	}))
	defer server.Close()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-DevDomain-Served", "localhost:53211")
		fmt.Fprintf(w, "%q", r.Header.Values(BenchHeader))
	}))
	defer host.Close()
	c := config.Default()
	c.Sites = []config.Site{
		among("shop", []string{addrOf(server)}, nil), among("quiet", []string{addrOf(server)}, func(s *config.Site) { s.Options.AccessLog = false }),
		among("gone", []string{"127.0.0.1:1"}, nil), {ID: "id-hello", Domains: []string{"hello"}, Action: config.Action{Type: config.TypeRespond, Status: 200, Body: "[]"}, Options: config.DefaultOptions()},
	}
	s := startCaddy(t, c, nil)
	auto := startCaddy(t, config.Default(), nil, func(e *Env) { e.HostPort = portOf(t, host.URL) })
	if r := auto.get(t, auto.https("auto.localhost", "/a"), BenchHeader, "bench-token"); r.header.Get(BenchHeader) != strings.TrimPrefix(host.URL, "http://") || r.header.Get("X-DevDomain-Served") != "localhost:53211" || r.body != "[]" {
		t.Errorf("自動偵測的專案得到 %d %v %s", r.status, r.header, r.body)
	}
	for _, x := range []struct {
		url, token, up string
		status         int
	}{
		{s.https("shop.localhost", "/a?bench"), "bench-token", addrOf(server), 200},
		{s.https("shop.localhost", "/broken?bench"), "bench-token", addrOf(server), 500},
		{s.https("quiet.localhost", "/a?bench"), "bench-token", addrOf(server), 200},
		{s.https("hello.localhost", "/a?bench"), "bench-token", "", 200},

		{s.https("gone.localhost", "/a?bench"), "bench-token", "", 502},
		{s.https("shop.localhost", "/guess"), "guess", "", 200},
		{s.https("shop.localhost", "/empty"), "", "", 200},
	} {
		r := s.get(t, x.url, BenchHeader, x.token)
		if up := r.header.Get(BenchHeader); r.status != x.status || (up != x.up && !(x.up == "" && strings.HasPrefix(up, "{"))) {
			t.Errorf("%s 得到 %d，接到 %q，要的是 %q", x.url, r.status, up, x.up)
		}
		if x.status != 502 && r.body != "[]" {
			t.Errorf("%s 的伺服器收到了記號：%s", x.url, r.body)
		}
	}
	s.logged(t, "/guess") // 最後送的都寫好了，前面的才確定沒有寫
	s.logged(t, "/empty")
	b, err := os.ReadFile(filepath.Join(s.env.LogDir, "access.log"))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(b); strings.Contains(text, "?bench") || strings.Contains(text, "bench-token") {
		t.Errorf("壓力測試的寫進記錄了：\n%s", text)
	}
	if text := Render(c, s.env).Text; strings.Contains(text, "bench-token") {
		t.Error("記號不能寫進 Caddyfile")
	}
}
