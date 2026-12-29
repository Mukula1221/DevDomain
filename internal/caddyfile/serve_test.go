package caddyfile

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
)

// caddyServer 是一個真的 Caddy，測試直接對它送請求。
type caddyServer struct {
	env    Env
	client *http.Client
	roots  *x509.CertPool
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func startCaddy(t *testing.T, c config.Config, siteFiles map[string]string, adjust ...func(*Env)) *caddyServer {
	t.Helper()
	dir := t.TempDir()
	pages, err := filepath.Abs("../../pages")
	if err != nil {
		t.Fatal(err)
	}
	env := Env{
		HostAddr: "127.0.0.1", ListenHint: "127.0.0.1", HTTPPort: freePort(t), HTTPSPort: freePort(t), UIPort: freePort(t), UI: true,
		LogDir: filepath.Join(dir, "logs"), PagesDir: pages, SitesDir: filepath.Join(dir, "sites"), AdminSocket: filepath.Join(dir, "a.sock"),
	}
	for _, change := range adjust {
		change(&env)
	}
	for name, body := range siteFiles {
		file := filepath.Join(env.SitesDir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	config.Normalize(&c)
	if ps := config.Validate(c, config.Ports{HTTP: env.HTTPPort, HTTPS: env.HTTPSPort, UI: env.UIPort}); len(ps) > 0 {
		t.Fatalf("測試資料本身不對：%v", ps)
	}
	text := Render(c, env).Text
	file := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	cmd := exec.Command("caddy", "run", "--config", file, "--adapter", "caddyfile")
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dir, "XDG_CONFIG_HOME="+dir, "DEVDOMAIN_HOST_TOKEN=secret-token", "DEVDOMAIN_HOST_OS=windows")
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Signal(os.Interrupt)
		cmd.Wait()
		if t.Failed() {
			t.Logf("Caddy 的訊息：\n%s\n%s", logs.String(), numbered(text))
		}
	})

	s := &caddyServer{env: env, roots: x509.NewCertPool()}
	rootFile := filepath.Join(dir, "caddy", "pki", "authorities", "local", "root.crt")
	domains := []string{config.ReservedDomain}
	for _, site := range c.Sites {
		if site.Options.HTTPS != config.HTTPSOff {
			domains = append(domains, strings.Replace(site.Domains[0], "*", "x", 1))
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	wait := func(what string, ready func() bool) {
		for !ready() {
			if time.Now().After(deadline) {
				t.Fatalf("等不到%s：\n%s", what, logs.String())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	wait("根憑證", func() bool {
		pem, err := os.ReadFile(rootFile)
		return err == nil && s.roots.AppendCertsFromPEM(pem)
	})
	wait("http", func() bool {
		conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(env.HTTPPort))
		if err == nil {
			conn.Close()
		}
		return err == nil
	})
	for _, d := range domains {
		wait(d+" 的憑證", func() bool {
			conn, err := tls.Dial("tcp", "127.0.0.1:"+strconv.Itoa(env.HTTPSPort), &tls.Config{RootCAs: s.roots, ServerName: d})
			if err == nil {
				conn.Close()
			}
			return err == nil
		})
	}
	s.client = s.newClient(&tls.Config{RootCAs: s.roots})
	return s
}

func (s *caddyServer) newClient(tlsConfig *tls.Config) *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DisableCompression: true,
			TLSClientConfig:    tlsConfig,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				_, port, _ := net.SplitHostPort(addr)
				return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (s *caddyServer) https(domain, path string) string {
	return fmt.Sprintf("https://%s:%d%s", domain, s.env.HTTPSPort, path)
}

func (s *caddyServer) http(domain, path string) string {
	return fmt.Sprintf("http://%s:%d%s", domain, s.env.HTTPPort, path)
}

type reply struct {
	status int
	header http.Header
	body   string
	echo   echoed
}

type echoed struct {
	Server, Method, Host, Path string
	Header                     http.Header
	Length                     int
}

func (s *caddyServer) get(t *testing.T, rawURL string, headers ...string) reply {
	t.Helper()
	return s.do(t, http.MethodGet, rawURL, "", headers...)
}

func (s *caddyServer) do(t *testing.T, method, rawURL, body string, headers ...string) reply {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s：%v", method, rawURL, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	r := reply{status: res.StatusCode, header: res.Header, body: string(b)}
	json.Unmarshal(b, &r.echo) // 不是 echo 的回應就留空白
	return r
}

// echo 把收到的請求原樣回報，用來確認目標實際收到什麼。
func echo(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Server", "dev-server")
		w.Header().Set("X-From", "target")
		w.Header().Set("Access-Control-Allow-Origin", "https://target-own-setting")
		json.NewEncoder(w).Encode(echoed{Server: name, Method: r.Method, Host: r.Host, Path: r.URL.RequestURI(), Header: r.Header, Length: len(b)})
	})
}

func addrOf(s *httptest.Server) string { u, _ := url.Parse(s.URL); return u.Host }

func TestAgainstRealCaddy(t *testing.T) {
	front, back := httptest.NewServer(echo("front")), httptest.NewServer(echo("back"))
	secure := httptest.NewTLSServer(echo("secure"))
	t.Cleanup(func() { front.Close(); back.Close(); secure.Close() })
	closed, closedToo := fmt.Sprintf("localhost:%d", freePort(t)), fmt.Sprintf("localhost:%d", freePort(t))

	with := func(domain, target string, edit func(*config.Site)) config.Site {
		s := proxySite(domain, target)
		if edit != nil {
			edit(&s)
		}
		return s
	}
	plain := addrOf(front)
	hash, err := exec.Command("caddy", "hash-password", "--algorithm", "bcrypt", "--plaintext", "secret").Output()
	if err != nil {
		t.Fatal(err)
	}

	c := config.Default()
	c.Sites = []config.Site{
		with("shop", plain, func(s *config.Site) {
			s.Rules = []config.Rule{
				{Path: "/api", Action: with("x", addrOf(back), nil).Action},
				{Path: "/api/v2", StripPrefix: true, Action: with("x", addrOf(back), nil).Action},
				{Path: "/down", Action: with("x", closed, nil).Action},
			}
		}),
		with("both", plain, func(s *config.Site) {
			s.Options.HTTPS, s.Options.MinTLS, s.Options.Custom = config.HTTPSBoth, "tls1.3", "tls {\n\tcurves x25519\n}"
		}),
		with("plain", plain, func(s *config.Site) { s.Options.HTTPS = config.HTTPSOff }),
		with("host-target", plain, func(s *config.Site) { s.Options.HostHeader = config.HostTarget }),
		with("host-custom", plain, func(s *config.Site) {
			s.Options.HostHeader, s.Options.HostHeaderValue = config.HostCustom, "example.com"
		}),
		with("secure", "https://"+addrOf(secure), nil),
		with("secure-verify", "https://"+addrOf(secure), func(s *config.Site) { s.Options.VerifyTarget = config.VerifyOn }),
		with("cors-any", plain, func(s *config.Site) {
			s.Options.CORS, s.Options.Username, s.Options.PasswordHash = true, "dev", strings.TrimSpace(string(hash))
		}),
		with("cors-list", plain, func(s *config.Site) {
			s.Options.CORS, s.Options.CORSOrigins = true, []string{"https://a.localhost"}
		}),
		with("limit", plain, func(s *config.Site) { s.Options.MaxBody = "1KB"; s.Options.Compress = false }),
		with("headers", plain, func(s *config.Site) {
			s.Options.RequestHeaders = []config.HeaderRule{{Op: "set", Name: "X-Debug", Value: `一個 "值"`}, {Op: "remove", Name: "X-Secret"}}
			s.Options.ResponseHeaders = []config.HeaderRule{{Op: "set", Name: "X-From", Value: "devdomain"}, {Op: "add", Name: "X-New", Value: "1"}, {Op: "remove", Name: "Server"}}
		}),
		with("files", plain, func(s *config.Site) { s.Type, s.Folder = config.TypeFiles, "my site" }),
		with("spa", plain, func(s *config.Site) { s.Type, s.Folder, s.SPA = config.TypeFiles, "my site", true }),
		with("browse", plain, func(s *config.Site) { s.Type, s.Folder, s.Browse = config.TypeFiles, "list", true }),
		with("moved", plain, func(s *config.Site) {
			s.Type, s.RedirectTo, s.RedirectCode = config.TypeRedirect, "https://shop.localhost/", 307
		}),
		with("moved-path", plain, func(s *config.Site) {
			s.Type, s.RedirectTo, s.KeepPath = config.TypeRedirect, "/login", false
			s.Rules = []config.Rule{{Path: "/login", Action: with("x", plain, nil).Action}}
		}),
		with("fixed", plain, func(s *config.Site) {
			s.Type, s.Body, s.Status, s.ContentType = config.TypeRespond, "{\n  \"ok\": \"是\"\n}", 201, "application/json"
		}),
		with("down", closed, nil),
		with("both-down", closed, func(s *config.Site) { s.Targets = append(s.Targets, closedToo) }),
		with("paused", plain, func(s *config.Site) { s.Paused = true }),
		with("custom", plain, func(s *config.Site) {
			s.Options.Custom = "@health path /health\nrespond @health \"custom ok\"\ntls {\n\tcurves x25519\n}\nheader X-Custom yes"
		}),
		with("modern", plain, func(s *config.Site) { s.Options.MinTLS = "tls1.3" }),
		with("two", plain, func(s *config.Site) {
			s.Targets, s.Options.Balance = []string{closed, plain}, "first"
		}),
		with("*.wild", plain, nil),
	}
	s := startCaddy(t, c, map[string]string{
		"my site/index.html": "<h1>首頁</h1>", "my site/a.txt": "a 檔", "list/看我.txt": "x",
	})

	wantEcho := func(t *testing.T, r reply, server, host, path string) {
		t.Helper()
		if r.status != 200 || r.echo.Server != server || r.echo.Host != host || r.echo.Path != path {
			t.Errorf("得到 %d %+v；要的是 %s %s %s", r.status, r.echo, server, host, path)
		}
	}
	at := func(domain string) string { return fmt.Sprintf("%s:%d", domain, s.env.HTTPSPort) }

	t.Run("轉到開發 server，網域保留", func(t *testing.T) {
		r := s.get(t, s.https("shop.localhost", "/a?b=1"))
		wantEcho(t, r, "front", at("shop.localhost"), "/a?b=1")
		if r.echo.Header.Get("X-Forwarded-Proto") != "https" {
			t.Errorf("目標不知道外面是 https：%v", r.echo.Header)
		}
	})
	t.Run("http 自動轉到 https，port 不能漏", func(t *testing.T) {
		r := s.get(t, s.http("shop.localhost", "/a?b=1"))
		if r.status != 308 || r.header.Get("Location") != s.https("shop.localhost", "/a?b=1") {
			t.Errorf("得到 %d %s", r.status, r.header.Get("Location"))
		}
	})
	t.Run("http 和 https 都開", func(t *testing.T) {
		wantEcho(t, s.get(t, s.http("both.localhost", "/")), "front", fmt.Sprintf("both.localhost:%d", s.env.HTTPPort), "/")
		wantEcho(t, s.get(t, s.https("both.localhost", "/")), "front", at("both.localhost"), "/")
	})
	t.Run("只開 http", func(t *testing.T) {
		wantEcho(t, s.get(t, s.http("plain.localhost", "/")), "front", fmt.Sprintf("plain.localhost:%d", s.env.HTTPPort), "/")
	})
	t.Run("路徑規則，長的優先", func(t *testing.T) {
		wantEcho(t, s.get(t, s.https("shop.localhost", "/api/users")), "back", at("shop.localhost"), "/api/users")
		wantEcho(t, s.get(t, s.https("shop.localhost", "/api")), "back", at("shop.localhost"), "/api")
		wantEcho(t, s.get(t, s.https("shop.localhost", "/api/v2/users")), "back", at("shop.localhost"), "/users")
		wantEcho(t, s.get(t, s.https("shop.localhost", "/apis")), "front", at("shop.localhost"), "/apis")
	})
	t.Run("Host 標頭", func(t *testing.T) {
		_, port, _ := net.SplitHostPort(plain)
		wantEcho(t, s.get(t, s.https("host-target.localhost", "/")), "front", "localhost:"+port, "/")
		wantEcho(t, s.get(t, s.https("host-custom.localhost", "/")), "front", "example.com", "/")
	})
	t.Run("目標是 https", func(t *testing.T) {
		wantEcho(t, s.get(t, s.https("secure.localhost", "/")), "secure", at("secure.localhost"), "/")
		if r := s.get(t, s.https("secure-verify.localhost", "/")); r.status != 502 {
			t.Errorf("要檢查憑證時，自簽憑證應該連不過去，得到 %d", r.status)
		}
	})
	t.Run("CORS 全部允許，而且不會被帳密擋住", func(t *testing.T) {
		u := s.https("cors-any.localhost", "/")
		pre := s.do(t, http.MethodOptions, u, "", "Origin", "https://x.test", "Access-Control-Request-Method", "PUT", "Access-Control-Request-Headers", "x-token")
		if pre.status != 204 || pre.header.Get("Access-Control-Allow-Origin") != "https://x.test" || pre.header.Get("Access-Control-Allow-Headers") != "x-token" || !strings.Contains(pre.header.Get("Access-Control-Allow-Methods"), "PUT") {
			t.Errorf("事前詢問得到 %d %v", pre.status, pre.header)
		}
		if r := s.get(t, u, "Origin", "https://x.test"); r.status != 401 {
			t.Errorf("沒帶帳密應該是 401，得到 %d", r.status)
		}
		r := s.get(t, u, "Origin", "https://x.test", "Authorization", "Basic ZGV2OnNlY3JldA==")
		if got := r.header.Values("Access-Control-Allow-Origin"); r.status != 200 || len(got) != 1 || got[0] != "https://x.test" {
			t.Errorf("得到 %d %v", r.status, got)
		}
	})
	t.Run("CORS 只允許指定來源", func(t *testing.T) {
		u := s.https("cors-list.localhost", "/")
		if r := s.get(t, u, "Origin", "https://a.localhost"); r.header.Get("Access-Control-Allow-Origin") != "https://a.localhost" {
			t.Errorf("得到 %v", r.header)
		}
		for _, bad := range []string{"https://b.localhost", "https://axlocalhost", "https://a.localhost.evil.test"} {
			if r := s.get(t, u, "Origin", bad); r.header.Get("Access-Control-Allow-Origin") == bad {
				t.Errorf("%s 不該被允許", bad)
			}
		}
	})
	t.Run("上傳大小上限", func(t *testing.T) {
		if r := s.do(t, http.MethodPost, s.https("limit.localhost", "/"), strings.Repeat("a", 2000)); r.status != 413 && r.status != 400 && r.status != 502 {
			t.Errorf("超過上限得到 %d %s", r.status, r.body)
		}
		if r := s.do(t, http.MethodPost, s.https("limit.localhost", "/"), strings.Repeat("a", 900)); r.status != 200 || r.echo.Length != 900 {
			t.Errorf("沒超過上限得到 %d %+v", r.status, r.echo)
		}
	})
	t.Run("壓縮", func(t *testing.T) {
		if r := s.get(t, s.https("shop.localhost", "/"+strings.Repeat("a", 1000)), "Accept-Encoding", "gzip"); r.header.Get("Content-Encoding") != "gzip" {
			t.Errorf("沒有壓縮：%v", r.header)
		}
		if r := s.get(t, s.https("limit.localhost", "/"+strings.Repeat("a", 1000)), "Accept-Encoding", "gzip"); r.header.Get("Content-Encoding") != "" {
			t.Errorf("關掉還是壓縮了：%v", r.header)
		}
	})
	t.Run("標頭", func(t *testing.T) {
		r := s.get(t, s.https("headers.localhost", "/"), "X-Secret", "1")
		if r.echo.Header.Get("X-Debug") != `一個 "值"` || r.echo.Header.Get("X-Secret") != "" {
			t.Errorf("目標收到 %v", r.echo.Header)
		}
		if from := r.header.Values("X-From"); len(from) != 1 || from[0] != "devdomain" || r.header.Get("X-New") != "1" || r.header.Get("Server") != "" {
			t.Errorf("瀏覽器收到 %v", r.header)
		}
	})
	t.Run("資料夾網站", func(t *testing.T) {
		if r := s.get(t, s.https("files.localhost", "/")); r.body != "<h1>首頁</h1>" {
			t.Errorf("得到 %d %s", r.status, r.body)
		}
		if r := s.get(t, s.https("files.localhost", "/no")); r.status != 404 {
			t.Errorf("沒有的檔案得到 %d", r.status)
		}
		if r := s.get(t, s.https("spa.localhost", "/some/page")); r.body != "<h1>首頁</h1>" {
			t.Errorf("單頁應用得到 %d %s", r.status, r.body)
		}
		if r := s.get(t, s.https("spa.localhost", "/a.txt")); r.body != "a 檔" {
			t.Errorf("單頁應用的檔案得到 %d %s", r.status, r.body)
		}
		if r := s.get(t, s.https("browse.localhost", "/")); r.status != 200 || !strings.Contains(r.body, "看我.txt") {
			t.Errorf("列出檔案得到 %d", r.status)
		}
	})
	t.Run("轉址", func(t *testing.T) {
		if r := s.get(t, s.https("moved.localhost", "/a?b=1")); r.status != 307 || r.header.Get("Location") != "https://shop.localhost/a?b=1" {
			t.Errorf("得到 %d %s", r.status, r.header.Get("Location"))
		}
		if r := s.get(t, s.https("moved-path.localhost", "/a")); r.status != 302 || r.header.Get("Location") != "/login" {
			t.Errorf("得到 %d %s", r.status, r.header.Get("Location"))
		}
		wantEcho(t, s.get(t, s.https("moved-path.localhost", "/login")), "front", at("moved-path.localhost"), "/login")
	})
	t.Run("固定回應", func(t *testing.T) {
		if r := s.get(t, s.https("fixed.localhost", "/x")); r.status != 201 || r.body != "{\n  \"ok\": \"是\"\n}" || r.header.Get("Content-Type") != "application/json" {
			t.Errorf("得到 %d %q %v", r.status, r.body, r.header)
		}
	})
	t.Run("開發 server 沒開時顯示提示頁", func(t *testing.T) {
		r := s.get(t, s.https("down.localhost", "/"), "Accept", "text/html,*/*")
		if r.status != 502 || !strings.Contains(r.body, "<h1>"+closed+" 沒有回應</h1>") || !strings.Contains(r.body, "--host 127.0.0.1") || !strings.Contains(r.header.Get("Content-Type"), "text/html") {
			t.Errorf("瀏覽器得到 %d %s", r.status, r.body)
		}
		r = s.get(t, s.https("down.localhost", "/"), "Accept", "application/json")
		if r.status != 502 || r.body != "DevDomain: "+closed+" 沒有回應" {
			t.Errorf("程式得到 %d %q", r.status, r.body)
		}
		both := closed + "、" + closedToo + " 都沒有回應" // 只寫「A、B 沒有回應」，看起來像只有 B
		if r := s.get(t, s.https("both-down.localhost", "/"), "Accept", "text/html"); !strings.Contains(r.body, "<h1>"+both+"</h1>") {
			t.Errorf("兩個目標都沒開，瀏覽器得到 %d %s", r.status, r.body)
		}
		if r := s.get(t, s.https("both-down.localhost", "/"), "Accept", "text/html", "Accept-Language", "de"); !strings.Contains(r.body, "<h1>Keine Antwort von "+closed+", "+closedToo+"</h1>") {
			t.Errorf("兩個目標都沒開，德文的瀏覽器得到 %d %s", r.status, r.body)
		}
		if r := s.get(t, s.https("both-down.localhost", "/")); r.body != "DevDomain: "+both {
			t.Errorf("兩個目標都沒開，程式得到 %d %q", r.status, r.body)
		}
		if r := s.get(t, s.https("shop.localhost", "/down"), "Accept", "text/html"); !strings.Contains(r.body, closed) {
			t.Errorf("要顯示路徑規則的目標：%s", r.body)
		}
	})
	t.Run("暫停的網域顯示暫停頁", func(t *testing.T) {
		r := s.get(t, s.https("paused.localhost", "/a"), "Accept", "text/html")
		if r.status != 503 || !strings.Contains(r.body, "paused.localhost") || !strings.Contains(r.body, "這個網域暫停了") {
			t.Errorf("得到 %d %s", r.status, r.body)
		}
	})
	t.Run("自訂指令比目標優先", func(t *testing.T) {
		if r := s.get(t, s.https("custom.localhost", "/health")); r.body != "custom ok" {
			t.Errorf("得到 %d %s", r.status, r.body)
		}
		r := s.get(t, s.https("custom.localhost", "/other"))
		wantEcho(t, r, "front", at("custom.localhost"), "/other")
		if r.header.Get("X-Custom") != "yes" {
			t.Errorf("得到 %v", r.header)
		}
	})
	t.Run("TLS 最低版本", func(t *testing.T) {
		old := s.newClient(&tls.Config{RootCAs: s.roots, MaxVersion: tls.VersionTLS12})
		if res, err := old.Get(s.https("modern.localhost", "/")); err == nil {
			res.Body.Close()
			t.Error("TLS 1.2 應該連不上")
		}
		res, err := old.Get(s.https("shop.localhost", "/"))
		if err != nil {
			t.Fatalf("其他網域不受影響：%v", err)
		}
		res.Body.Close()
	})
	t.Run("第一個目標沒開時用第二個", func(t *testing.T) {
		wantEcho(t, s.get(t, s.https("two.localhost", "/")), "front", at("two.localhost"), "/")
	})
	t.Run("萬用網域", func(t *testing.T) {
		wantEcho(t, s.get(t, s.https("anything.wild.localhost", "/")), "front", at("anything.wild.localhost"), "/")
	})
	t.Run("憑證檢查", func(t *testing.T) {
		if r := s.get(t, s.https(config.ReservedDomain, TrustPath)); r.status != 204 || r.header.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("得到 %d %v", r.status, r.header)
		}
	})
	t.Run("連線記錄不含標頭", func(t *testing.T) {
		s.get(t, s.https("down.localhost", "/not-me"), "X-DevDomain-Check", "1")
		s.get(t, s.https("shop.localhost", "/log-me"), "Authorization", "Bearer secret-token")
		var b []byte
		for range 40 {
			if b, _ = os.ReadFile(filepath.Join(s.env.LogDir, "access.log")); bytes.Contains(b, []byte("/log-me")) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !bytes.Contains(b, []byte(`"uri":"/log-me"`)) || bytes.Contains(b, []byte("secret-token")) || bytes.Contains(b, []byte("/not-me")) || bytes.Contains(b, []byte(`"headers"`)) {
			t.Errorf("記錄檔內容不對：%s", b[max(0, len(b)-600):])
		}
	})
}

func TestPausingEverything(t *testing.T) {
	c := config.Default()
	c.Paused = true
	c.Sites = []config.Site{proxySite("shop", "5173")}
	s := startCaddy(t, c, nil)
	r := s.get(t, s.https("shop.localhost", "/"), "Accept", "text/html")
	if r.status != 503 || !strings.Contains(r.body, "所有網域都暫停了") || !strings.Contains(r.body, "「恢復全部網域」") {
		t.Errorf("得到 %d %s", r.status, r.body)
	}
	if r := s.get(t, s.https(config.ReservedDomain, TrustPath)); r.status != 204 {
		t.Errorf("暫停時憑證檢查還是要能用，得到 %d", r.status)
	}
	if r := s.get(t, s.http("shop.localhost", "/")); r.status != 308 {
		t.Errorf("得到 %d", r.status)
	}
}
