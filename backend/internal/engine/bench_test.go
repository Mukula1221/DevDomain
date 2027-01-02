package engine_test

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/stats"
	"devdomain/internal/testkit"
	"devdomain/lang"
)

func TestBench(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	testkit.Start(t, e)
	var last atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		last.Store(fmt.Sprintf("%s %s %s %q", r.Method, r.URL, b, r.Header.Get("X-DevDomain-Bench")))
		time.Sleep(5 * time.Millisecond)
	}))
	defer server.Close()
	target := fmt.Sprintf("localhost:%d", testkit.PortOf(t, server.URL))
	add := func(domain, target string, change func(*config.Site)) {
		t.Helper()
		s := config.NewSite()
		s.Domains, s.Targets = []string{domain}, []string{target}
		if change != nil {
			change(&s)
		}
		if _, err := e.SaveSite(t.Context(), engine.SiteInput{Site: s}); err != nil {
			t.Fatal(err)
		}
	}
	add("shop", target, nil)
	add("*.api.shop.localhost", target, func(s *config.Site) { s.Options.HTTPS = config.HTTPSOff })
	add("gone", "localhost:1", nil)
	add("login", target, func(s *config.Site) {
		s.Options.Username, s.Options.PasswordHash = "me", "$2a$04$abcdefghijklmnopqrstuuJ8Qm0dQm0dQm0dQm0dQm0dQm0dQm0dQ"
	})
	add("asks", target, func(s *config.Site) { s.Options.AuthURL = "http://localhost:9091/api/authz/forward-auth" })

	b, err := e.PrepareBench(t.Context(), engine.BenchInput{Host: "shop", Path: "/orders?token=hunter2hunter2", Method: "post", Body: "{}", Clients: 2, Time: "300ms"})
	if err != nil {
		t.Fatal(err)
	}
	if b.Target != target || b.Plan.Host != "shop.localhost" || strings.Contains(b.Plan.URL, "hunter2") || !strings.HasPrefix(b.Plan.URL, "https://shop.localhost:") {
		t.Errorf("得到 %+v %s", b.Plan, b.Target)
	}
	if _, err := e.PrepareBench(t.Context(), engine.BenchInput{Host: "shop"}); !errors.Is(err, engine.ErrBenching) {
		t.Errorf("一次只能量一個，得到 %v", err)
	}
	r, err := b.Do(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if r.Sent < 4 || r.Codes[200] != r.Sent || r.Fastest < 5 || r.ID == "" || r.Target != target || r.Body != 2 || r.Ended != "" {
		t.Errorf("得到 %+v", r)
	}
	if got := last.Load(); got != `POST /orders?token=hunter2hunter2 {} ""` {
		t.Errorf("伺服器收到 %v", got)
	}

	if b, err = e.PrepareBench(t.Context(), engine.BenchInput{Host: "v1.api.shop.localhost", Count: 3}); err != nil {
		t.Fatal(err)
	}
	if r, err = b.Do(t.Context()); err != nil || r.Sent != 3 || !strings.HasPrefix(r.URL, "http://v1.api.shop.localhost:") || r.Clients != 10 || r.Seconds != 60 {
		t.Errorf("得到 %+v %v", r, err)
	}
	list, err := e.Benches()
	if err != nil || len(list) != 2 || list[0].ID != r.ID {
		t.Errorf("留下來的是 %+v %v", list, err)
	}
	if err := errors.Join(e.RemoveBench(r.ID)); err != nil {
		t.Error(err)
	}
	if err := e.RemoveBench(r.ID); err == nil {
		t.Error("已經刪掉的要說")
	}

	for _, x := range []struct {
		in   engine.BenchInput
		want string
	}{
		{engine.BenchInput{Host: "gone"}, "目前無法測試"},
		{engine.BenchInput{Host: "shop", Time: "0"}, "必須介於 100 毫秒到 1 分鐘"},
		{engine.BenchInput{Host: "login"}, "要登入"},
		{engine.BenchInput{Host: "asks"}, "要登入"},
		{engine.BenchInput{Host: "https://example.com/"}, "example.com 不是 DevDomain 的網域"},
		{engine.BenchInput{Host: "*.api.shop.localhost"}, "完整網域"},
		{engine.BenchInput{Host: "devdomain"}, "保留的網域"},
		{engine.BenchInput{Host: ""}, "尚未填寫網域"},
		{engine.BenchInput{Host: "shop", Path: "//example.com/a"}, "格式錯誤"},
		{engine.BenchInput{Host: "shop", Path: "https://example.com/a"}, "格式錯誤"},
		{engine.BenchInput{Host: "shop", Path: "orders"}, "格式錯誤"},
		{engine.BenchInput{Host: "shop", Method: "BREW"}, "BREW"},
		{engine.BenchInput{Host: "shop", Body: "x"}, "GET 不能包含內容"},
		{engine.BenchInput{Host: "shop", Clients: 51}, "連線數必須介於 1 到 50"},
		{engine.BenchInput{Host: "shop", Clients: -1}, "連線數"},
		{engine.BenchInput{Host: "shop", Time: "2m"}, "必須介於 100 毫秒到 1 分鐘"},
		{engine.BenchInput{Host: "shop", Time: "很久"}, "時間格式例如"},
		{engine.BenchInput{Host: "shop", Count: -1}, "請求數"},
		{engine.BenchInput{Host: "shop", Rate: 20_000}, "請求數"},
	} {
		b, err := e.PrepareBench(t.Context(), x.in)
		if err == nil {
			b.Close()
		}
		if err == nil || !strings.Contains(lang.Say(lang.Source, err), x.want) {
			t.Errorf("%+v 得到 %v，要有「%s」", x.in, err, x.want)
		}
	}

	c, _ := e.Store.Load()
	c.Settings.BenchTime = ""
	if err := e.SaveSettings(t.Context(), c.Settings); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		in   engine.BenchInput
		want float64
	}{{engine.BenchInput{Host: "shop", Time: "0"}, 0}, {engine.BenchInput{Host: "shop", Count: 2_000_000}, 0}, {engine.BenchInput{Host: "shop"}, 10}, {engine.BenchInput{Host: "shop", Time: "2h"}, 7200}} {
		b, err := e.PrepareBench(t.Context(), x.in)
		if err != nil {
			t.Fatalf("不限時間時 %+v 得到 %v", x.in, err)
		}
		if b.Close(); b.Plan.Seconds != x.want {
			t.Errorf("%+v 得到 %v 秒", x.in, b.Plan.Seconds)
		}
	}

	// 量的不留記錄，平常的才有
	report, err := e.Stats.Report(stats.Since(time.Hour, time.Now()), nil)
	if err != nil || report.Total.Count != 0 {
		t.Errorf("統計算進去了：%+v %v", report.Total, err)
	}
	if text, _ := os.ReadFile(e.AccessLog()); strings.Contains(string(text), "orders") {
		t.Errorf("寫進連線記錄了：%s", text)
	}
}

func TestBenchWithOwnCert(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	testkit.Start(t, e)
	own := httptest.NewTLSServer(nil) // Go 附的測試憑證，寫的是 example.com
	own.Close()
	pair := own.TLS.Certificates[0]
	secret, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := e.AddCert(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret}))
	if err != nil {
		t.Fatal(err)
	}
	s := config.NewSite()
	s.Domains, s.Type, s.Status, s.Options.Cert = []string{"example.com"}, config.TypeRespond, 200, cert.ID
	if _, err := e.SaveSite(t.Context(), engine.SiteInput{Site: s}); err != nil {
		t.Fatal(err)
	}
	mine, err := e.PrepareBench(t.Context(), engine.BenchInput{Host: "example.com"})
	if err != nil {
		t.Fatalf("用自己的憑證時也要能量：%v", err)
	}
	mine.Close()
}
