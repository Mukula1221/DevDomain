package caddyfile

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
)

// logged 是記錄檔裡，網址是 uri 的那一筆。Caddy 送完回應才寫，要等一下。
func (s *caddyServer) logged(t *testing.T, uri string) map[string]any {
	t.Helper()
	for range 100 {
		b, _ := os.ReadFile(filepath.Join(s.env.LogDir, "access.log")) // 還沒有任何記錄時沒有這個檔案
		for line := range bytes.Lines(b) {
			var got map[string]any
			if json.Unmarshal(line, &got) != nil {
				continue
			}
			if request, _ := got["request"].(map[string]any); request["uri"] == uri {
				return got
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("記錄檔裡沒有 %s", uri)
	return nil
}

func (s *caddyServer) wantLogged(t *testing.T, uri string, want map[string]any) map[string]any {
	t.Helper()
	got := s.logged(t, uri)
	for name, value := range want {
		if text, ok := value.(string); ok && strings.HasPrefix(text, "…") {
			if have, _ := got[name].(string); !strings.Contains(have, strings.TrimPrefix(text, "…")) {
				t.Errorf("%s 的 %s 是 %q，要有 %q", uri, name, have, text)
			}
			continue
		}
		if got[name] != value && !(value == "" && got[name] == nil) {
			t.Errorf("%s 的 %s 是 %v，要的是 %v", uri, name, got[name], value)
		}
	}
	return got
}

func TestLogTellsWhereItWent(t *testing.T) {
	t.Parallel()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-DevDomain-Served", "localhost:53211; branch=fix-cart")
		if strings.HasPrefix(r.Host, "stopped") {
			w.Header().Set("X-DevDomain-Page", "stopped")
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "hi")
	}))
	defer host.Close()
	target := httptest.NewServer(echo("direct"))
	defer target.Close()
	hash, err := exec.Command("caddy", "hash-password", "--algorithm", "bcrypt", "--plaintext", "secret").Output()
	if err != nil {
		t.Fatal(err)
	}
	direct := func(domain string, change func(*config.Site)) config.Site {
		return throughSite(domain, func(s *config.Site) { s.Targets = []string{addrOf(target), "localhost:1"}; change(s) })
	}
	s := startCaddy(t, newConfig(t,
		throughSite("shop"),
		direct("two", func(*config.Site) {}),
		direct("locked", func(s *config.Site) {
			s.Options.Username, s.Options.PasswordHash, s.Options.MaxBody = "dev", strings.TrimSpace(string(hash)), "1KB"
		}),
		direct("closed", func(s *config.Site) { s.Targets = []string{"localhost:1", "localhost:2"} }),
		direct("plain", func(s *config.Site) { s.Options.HTTPS = config.HTTPSOff }),
		direct("paused", func(s *config.Site) { s.Paused = true }),
		direct("own", func(s *config.Site) {
			s.Options.Custom = "@boom path /own/boom\nerror @boom \"一定出錯\" 500\nhandle_errors {\n\trespond \"自己的錯誤頁 {err.status_code}\" 418\n}"
		}),
	), nil, func(e *Env) { e.HostPort = portOf(t, host.URL) })

	who := []string{"User-Agent", "Mozilla/5.0 \"測試\"", "Referer", "https://shop.localhost/from"}
	s.get(t, s.https("shop.localhost", "/shop"), who...)
	got := s.wantLogged(t, "/shop", map[string]any{
		"dd_at": "localhost:53211; branch=fix-cart", "dd_up": "127.0.0.1:" + strconv.Itoa(portOf(t, host.URL)), "dd_type": "text/html", "dd_tls": "tls1.3",
		"dd_ua": "Mozilla/5.0 \"測試\"", "dd_ref": "https://shop.localhost/from", "dd_page": "", "dd_err": "",
	})
	if id, _ := got["dd_id"].(string); len(id) != 36 {
		t.Errorf("每一筆要有編號：%v", got["dd_id"])
	}
	if wait, _ := got["dd_up_ms"].(float64); wait <= 0 {
		t.Errorf("要記多久開始回應：%v", got["dd_up_ms"])
	}
	if got["uuid"] != nil {
		t.Error("編號不用記兩次")
	}

	s.get(t, s.https("other.localhost", "/auto"))
	s.wantLogged(t, "/auto", map[string]any{"dd_at": "localhost:53211; branch=fix-cart", "dd_type": "text/html"}) // 自動偵測的網域
	s.get(t, s.https("two.localhost", "/two"))
	s.wantLogged(t, "/two", map[string]any{"dd_at": "", "dd_up": addrOf(target), "dd_type": "application/json"})
	s.get(t, s.http("plain.localhost", "/plain"))
	s.wantLogged(t, "/plain", map[string]any{"dd_tls": "", "dd_up": addrOf(target)})

	// 提示頁：記下是哪一種，瀏覽器也看得到要接到哪裡
	for _, accept := range []string{"text/html", "application/json"} {
		uri := "/stopped?" + accept
		r := s.get(t, s.https("stopped-x.localhost", uri), "Accept", accept)
		if r.status != 502 || r.header.Get("X-DevDomain-Served") != "localhost:53211; branch=fix-cart" {
			t.Errorf("%s 得到 %d %v", accept, r.status, r.header)
		}
		s.wantLogged(t, uri, map[string]any{"dd_page": "stopped", "dd_at": "localhost:53211; branch=fix-cart"})
	}
	s.get(t, s.https("paused.localhost", "/paused"))
	s.wantLogged(t, "/paused", map[string]any{"dd_page": "paused", "dd_tls": "tls1.3"})
	s.get(t, s.https("closed.localhost", "/closed"), "Accept", "text/html")
	s.wantLogged(t, "/closed", map[string]any{"dd_page": "unreachable", "dd_err": "…connection refused", "dd_type": "text/html; charset=utf-8", "dd_up": "…127.0.0.1:"})

	// 還沒走到目標就結束的
	s.get(t, s.https("locked.localhost", "/no-password"), who...)
	s.wantLogged(t, "/no-password", map[string]any{"status": 401.0, "dd_err": "not authenticated", "dd_ref": "https://shop.localhost/from", "dd_tls": "tls1.3"})
	s.do(t, http.MethodPost, s.https("locked.localhost", "/too-big"), strings.Repeat("a", 5000), "Authorization", "Basic ZGV2OnNlY3JldA==")
	s.wantLogged(t, "/too-big", map[string]any{"status": 413.0, "dd_err": "…too large"})
	s.get(t, s.https("locked.localhost", "/who"), "Authorization", "Basic ZGV2OnNlY3JldA==")
	s.wantLogged(t, "/who", map[string]any{"status": 200.0, "user_id": "dev"})

	// 使用者自己寫的錯誤頁照舊，只多記原因
	if r := s.get(t, s.https("own.localhost", "/own/boom")); r.status != 418 || r.body != "自己的錯誤頁 500" {
		t.Errorf("使用者自己寫的 handle_errors 沒有作用：%d %q", r.status, r.body)
	}
	s.wantLogged(t, "/own/boom", map[string]any{"status": 418.0, "dd_err": "一定出錯"})
}

// 傳到一半斷線時，Caddy 不會寫後面才知道的欄位，花費也記成 0。瀏覽器和來源頁要先寫好。
func TestLogWhenCutOff(t *testing.T) {
	t.Parallel()
	endless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for r.Context().Err() == nil {
			io.WriteString(w, "data: x\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	}))
	defer endless.Close()
	s := startCaddy(t, newConfig(t, throughSite("shop")), nil, func(e *Env) { e.HostPort = portOf(t, endless.URL) })
	req, _ := http.NewRequest(http.MethodGet, s.https("shop.localhost", "/events"), nil)
	req.Header.Set("User-Agent", "cut/1")
	res, err := s.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Read(make([]byte, 8))
	res.Body.Close()
	s.wantLogged(t, "/events", map[string]any{"status": 200.0, "duration": 0.0, "dd_ua": "cut/1", "dd_tls": "tls1.3", "dd_up": "", "dd_at": ""})
}
