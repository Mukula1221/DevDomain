package caddyfile

import (
	"bytes"
	"encoding/json"
	"flag"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"devdomain/internal/config"
)

var update = flag.Bool("update", false, "重寫 testdata 裡的預期結果")

var testEnv = Env{
	HostAddr: "192.168.127.254", ListenHint: "127.0.0.1", HTTPPort: 80, HTTPSPort: 443, UIPort: 8900, UI: true,
	LogDir: "/data/devdomain/logs", PagesDir: "/opt/devdomain/pages", SitesDir: "/srv", AdminSocket: "/run/devdomain/caddy.sock",
}

func proxySite(domain, target string) config.Site {
	s := config.NewSite()
	s.ID, s.Domains, s.Targets = "id-"+domain, []string{domain}, []string{target}
	return s
}

func newConfig(t *testing.T, sites ...config.Site) config.Config {
	t.Helper()
	c := config.Default()
	c.Sites = sites
	config.Normalize(&c)
	if ps := config.Validate(c, config.Ports{HTTP: 80, HTTPS: 443, UI: 8900}); len(ps) > 0 {
		t.Fatalf("測試資料本身不對：%v", ps)
	}
	return c
}

func adapt(t *testing.T, text string) []byte {
	t.Helper()
	cmd := exec.Command("caddy", "adapt", "--adapter", "caddyfile", "--config", "-")
	cmd.Stdin = strings.NewReader(text)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("Caddy 不接受：%v\n%s\n%s", err, stderr.String(), numbered(text))
	}
	return out
}

func numbered(text string) string {
	var b strings.Builder
	for i, l := range strings.Split(text, "\n") {
		b.WriteString(strings.Repeat(" ", max(0, 4-len(itoa(i+1)))) + itoa(i+1) + "  " + l + "\n")
	}
	return b.String()
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestRenderMatchesExpectedFile(t *testing.T) {
	shop := proxySite("shop", "5173")
	shop.Name = "購物網站"
	shop.Rules = []config.Rule{{Path: "/api", StripPrefix: true, Action: proxySite("x", "5000").Action}}
	c := newConfig(t, shop)
	got := Render(c, testEnv).Text
	adapt(t, got)
	fmt := exec.Command("caddy", "fmt", "-")
	fmt.Stdin = strings.NewReader(got)
	if tidy, err := fmt.Output(); err != nil || string(tidy) != got {
		t.Errorf("要照 Caddy 的排版，不然記錄裡會一直有警告：%v", err)
	}

	file := filepath.Join("testdata", "shop.caddyfile")
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("跟 %s 不一樣。確認是故意改的話，用 -update 重寫。\n%s", file, got)
	}
}

func TestRedirectKeepsCustomHTTPSPort(t *testing.T) {
	env := testEnv
	if strings.Contains(Render(newConfig(t, proxySite("shop", "5173")), env).Text, "disable_redirects") {
		t.Error("用 443 時應該交給 Caddy 自己轉")
	}
	env.HTTPSPort = 8443
	text := Render(newConfig(t, proxySite("shop", "5173")), env).Text
	if !strings.Contains(text, "http://shop.localhost {\n\tredir https://{host}:8443{uri} 308\n}") {
		t.Errorf("轉址要帶 port：\n%s", text)
	}
	adapt(t, text)
}

func TestEverySettingIsAccepted(t *testing.T) {
	c := newConfig(t, proxySite("shop", "5173"))
	c.Settings.ReadBodyTimeout, c.Settings.WriteTimeout, c.Settings.MaxHeaderSize = "30s", "5m", "64KB"
	c.Settings.Protocols = []string{"h1"}
	c.Settings.CAName = `我的 "本機" 憑證`
	c.Settings.GlobalOptions = "default_sni shop.localhost"
	c.Settings.ExtraCaddyfile = "extra.localhost {\n\trespond \"hi\"\n}"
	config.Normalize(&c)
	out := string(adapt(t, Render(c, testEnv).Text))
	for _, want := range []string{`我的 \"本機\" 憑證`, `"read_timeout":30000000000`, `"max_header_bytes":64000`, `"protocols":["h1"]`, `"extra.localhost"`, `"default_sni":"shop.localhost"`, `"lifetime":43200000000000`} {
		if !strings.Contains(out, want) {
			t.Errorf("Caddy 沒讀到 %s", want)
		}
	}
	if strings.Contains(out, "acme") {
		t.Error("本機網域不應該去申請正式憑證")
	}
}

// 使用者在欄位裡填什麼，Caddy 讀到的就要是什麼。
func TestTextSurvivesQuoting(t *testing.T) {
	samples := []string{"", " ", "{", "}", `"`, "`", `\`, `a\`, `\"`, "a b", "第一行\n第二行", "{\"a\": 1}", "a`b\"c\\", "<<EOF", "#不是註解", "a # b", "`\"\n}\n{", "DEVDOMAIN`\"\nDEVDOMAIN\n", "\t縮排", "結尾空白 "}
	alphabet := []rune("ab \"`\\{}\n#<$:測")
	rng := rand.New(rand.NewPCG(1, 2))
	for range 300 {
		s := make([]rune, rng.IntN(8))
		for i := range s {
			s[i] = alphabet[rng.IntN(len(alphabet))]
		}
		if strings.Contains(string(s), "{$") {
			continue // Caddy 會在讀檔之前先換成環境變數，這是 Caddy 的功能
		}
		samples = append(samples, string(s))
	}

	var b strings.Builder
	b.WriteString("http://a.localhost {\nroute {\n")
	for _, s := range samples {
		b.WriteString("respond /x " + quote(s) + " 200\n")
	}
	b.WriteString("}\n}\n")

	var parsed any
	if err := json.Unmarshal(adapt(t, b.String()), &parsed); err != nil {
		t.Fatal(err)
	}
	var bodies []string
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			if v["handler"] == "static_response" {
				body, _ := v["body"].(string)
				bodies = append(bodies, body)
				return
			}
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(parsed)
	if len(bodies) != len(samples) {
		t.Fatalf("送出 %d 段，讀到 %d 段", len(samples), len(bodies))
	}
	for i, want := range samples {
		if bodies[i] != want {
			t.Errorf("填 %q，Caddy 讀到 %q", want, bodies[i])
		}
	}
}

func TestCustomLinesPointBackToTheUser(t *testing.T) {
	s := proxySite("shop", "5173")
	s.Options.Custom = "respond /health \"ok\"\ntls {\n\tcurves x25519\n}\nheader X-A 1"
	c := newConfig(t, s)
	c.Settings.GlobalOptions = "default_sni a"
	out := Render(c, testEnv)
	adapt(t, out.Text)

	lines := strings.Split(out.Text, "\n")
	seen := map[Origin]string{}
	for n, o := range out.Origins {
		seen[o] = strings.TrimSpace(lines[n-1])
	}
	want := map[Origin]string{
		{s.ID, "options.custom", 1}:       `respond /health "ok"`,
		{s.ID, "options.custom", 2}:       "tls {",
		{s.ID, "options.custom", 3}:       "curves x25519",
		{s.ID, "options.custom", 4}:       "}",
		{s.ID, "options.custom", 5}:       "header X-A 1",
		{"", "settings.globalOptions", 1}: "default_sni a",
	}
	for o, text := range want {
		if seen[o] != text {
			t.Errorf("%+v 對到 %q，要的是 %q", o, seen[o], text)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("得到 %v", seen)
	}
}
