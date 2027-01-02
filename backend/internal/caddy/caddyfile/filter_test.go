package caddyfile

import (
	"os/exec"
	"strings"
	"testing"

	"devdomain/internal/config"
)

// filterEnv 有中間層。watched 是正在記的網域。
func filterEnv(watched ...string) Env {
	env := testEnv
	env.HostPort = 8901
	env.FilterSocket, env.InnerSocket = "/run/devdomain/filter.sock", "/run/devdomain/inner.sock"
	env.Watched = watched
	return env
}

// siteBlocks 是某個網域的全部內容，從註解的那一行到下一個空行。
func siteBlocks(t *testing.T, text, title string) string {
	t.Helper()
	_, rest, found := strings.Cut(text, "\n# "+title+"\n")
	if !found {
		t.Fatalf("沒有 %s：\n%s", title, text)
	}
	block, _, _ := strings.Cut(rest, "\n\n")
	return strings.TrimSpace(block)
}

func TestFilterLeavesOtherDomainsAlone(t *testing.T) {
	c := newConfig(t, proxySite("shop", "5173"), proxySite("blog", "3000"))
	before := testEnv
	before.HostPort = 8901
	want := Render(c, before).Text
	if got := Render(c, filterEnv()).Text; got != want {
		t.Errorf("沒有網域用到中間層時，要跟以前一模一樣：\n%s", got)
	}
	paused := c.Clone()
	paused.Sites[0].Paused = true
	if text := Render(paused, filterEnv("id-shop")).Text; strings.Contains(text, "filter.sock") {
		t.Errorf("暫停的網域不用經過中間層：\n%s", text)
	}
	all := c.Clone()
	all.Paused = true
	env := filterEnv("id-shop")
	env.WatchedHosts = []string{"auto.localhost"}
	if text := Render(all, env).Text; strings.Contains(text, "filter.sock") || strings.Contains(text, "inner.sock") {
		t.Errorf("全部暫停時沒有人用得到中間層：\n%s", text)
	}

	got := Render(c, filterEnv("id-shop")).Text
	if a, b := siteBlocks(t, got, "blog.localhost"), siteBlocks(t, want, "blog.localhost"); a != b {
		t.Errorf("別的網域不能變：\n%s\n原本是\n%s", a, b)
	}
	if !strings.Contains(siteBlocks(t, got, "shop.localhost"), "filter.sock") {
		t.Errorf("正在記的網域要經過中間層：\n%s", got)
	}
	c.Sites[1].Options.Network = true
	if text := Render(c, filterEnv()).Text; !strings.Contains(siteBlocks(t, text, "blog.localhost"), "filter.sock") || strings.Contains(siteBlocks(t, text, "shop.localhost"), "filter.sock") {
		t.Errorf("只有打開模擬網路的那一個要經過：\n%s", text)
	}
	if text := Render(c, before).Text; text != want {
		t.Errorf("cmd 版沒有中間層，要照原本的產生：\n%s", text)
	}
}

// Caddy 收得下，而且照 Caddy 的排版，不然記錄裡會一直有警告。
// 剛停止的網域，外面直接接到目標，內層先留著，已經送進中間層的請求才出得來。
func TestInnerOutlivesTheFilter(t *testing.T) {
	c, env := newConfig(t, proxySite("shop", "5173")), filterEnv()
	env.Kept, env.KeptHosts = []string{"id-shop", "gone"}, []string{"blog.localhost", "shop.localhost"}
	text := Render(c, env).Text
	adapt(t, text)
	if strings.Contains(text, "filter.sock") {
		t.Errorf("外面不能再送到中間層：\n%s", text)
	}
	for _, want := range []string{"http://shop.localhost {\n\tbind unix//run/devdomain/inner.sock", "http://blog.localhost {\n\tbind unix//run/devdomain/inner.sock"} {
		if strings.Count(text, want) != 1 {
			t.Errorf("要有一個 %q：\n%s", want, text)
		}
	}
	if sites, hosts := env.Through(c); len(sites)+len(hosts) != 0 {
		t.Errorf("沒有在經過的：%v %v", sites, hosts)
	}
	c.Paused = true
	if text := Render(c, env).Text; strings.Contains(text, "inner.sock") {
		t.Error("全部暫停時不用留")
	}
}

func TestFilterIsAcceptedByCaddy(t *testing.T) {
	shop := proxySite("shop", "5173")
	shop.Options.HTTPS = config.HTTPSBoth
	shop.Options.Custom = "respond /health ok\nhandle_errors 404 {\n\trespond lost\n}\nlog_append who me\ntls {\n\tcurves x25519\n}"
	shop.Rules = []config.Rule{{Path: "/api", StripPrefix: true, Action: proxySite("x", "h2c://localhost:5000").Action}}
	wild, plain := proxySite("*.wild", "3000"), proxySite("plain", "3001")
	plain.Options.HTTPS = config.HTTPSOff
	c := newConfig(t, shop, wild, plain)
	c.Settings.MaxHeaderSize = "64KB"
	env := filterEnv("id-shop", "id-*.wild", "id-plain")
	env.WatchedHosts = []string{"auto.localhost", "api.auto.localhost"}
	got := Render(c, env).Text
	adapt(t, got)
	fmt := exec.Command("caddy", "fmt", "-")
	fmt.Stdin = strings.NewReader(got)
	if tidy, err := fmt.Output(); err != nil || string(tidy) != got {
		t.Errorf("排版不對：%v\n%s", err, tidy)
	}
}

// 指令會用到來源位址和 https，只有外層知道。伺服器沒有回應的錯誤發生在內層。
func TestCustomDirectivesStayOutside(t *testing.T) {
	shop := proxySite("shop", "5173")
	shop.Options.Custom = "respond /health ok\nhandle_errors 502 {\n\trespond mine\n}\nlog_append who me"
	c := newConfig(t, shop)
	out := Render(c, filterEnv("id-shop"))
	outer, inner, found := strings.Cut(siteBlocks(t, out.Text, "shop.localhost"), "http://shop.localhost {")
	if !found {
		t.Fatalf("少了內層：\n%s", out.Text)
	}
	for text, want := range map[string][2]bool{"respond /health ok": {true, false}, "log_append who me": {true, false}, "respond mine": {true, true}, "import dd_log": {true, false}, "encode zstd gzip": {true, false}, "import dd_errors": {true, true}} {
		if got := [2]bool{strings.Contains(outer, text), strings.Contains(inner, text)}; got != want {
			t.Errorf("「%s」在外層、內層是 %v，要的是 %v", text, got, want)
		}
	}
	lines := strings.Split(out.Text, "\n")
	for n, from := range out.Origins {
		if want := split(shop.Options.Custom)[from.Line-1].text; strings.TrimSpace(lines[n-1]) != strings.TrimSpace(want) {
			t.Errorf("第 %d 行對不到使用者寫的第 %d 行：%q", n, from.Line, lines[n-1])
		}
	}
}

// 自己新增的網域優先，跟沒有中間層時一樣。
func TestWatchedAutoHosts(t *testing.T) {
	c := newConfig(t, proxySite("shop", "5173"), proxySite("*.wild", "3000"))
	env := filterEnv()
	env.WatchedHosts = []string{"shop.localhost", "a.wild.localhost", "blog.localhost"}
	text := Render(c, env).Text
	adapt(t, text)
	if !strings.Contains(text, "@dd_watched host blog.localhost\n") || strings.Contains(text, "http://shop.localhost") || strings.Contains(text, "http://a.wild") {
		t.Errorf("存過的網域不能走自動的那一塊：\n%s", text)
	}
	env.WatchedHosts = []string{"shop.localhost"}
	if text := Render(c, env).Text; strings.Contains(text, "filter.sock") {
		t.Errorf("都是存過的網域時，不用中間層：\n%s", text)
	}
}

// 怎麼分、換下一個、先等，都在內層做。外層只交給中間層，不能再分一次。
func TestInnerBalance(t *testing.T) {
	c := newConfig(t, among("shop", []string{"5173", "5174"}, func(s *config.Site) {
		s.Options.Balance, s.Options.WaitFor, s.Options.FailStatus = "ip_hash", "8s", "5xx"
	}))
	env := filterEnv("id-shop")
	env.RelayDir = "/run/devdomain/to"
	text := Render(c, env).Text
	adapt(t, text)
	outer, inner, _ := strings.Cut(siteBlocks(t, text, "shop.localhost"), "http://shop.localhost {")
	for _, line := range []string{"lb_policy client_ip_hash\n", "lb_try_duration 8s\n", "unhealthy_status 5xx\n", "reverse_proxy unix//run/devdomain/to/id-shop.5173.sock unix//run/devdomain/to/id-shop.5174.sock {\n", "import dd_errors_inner 502 503 504 5xx\n"} {
		if strings.Contains(outer, line) || !strings.Contains(inner, line) {
			t.Errorf("「%s」只能在內層：\n%s", strings.TrimSpace(line), siteBlocks(t, text, "shop.localhost"))
		}
	}
	if strings.Contains(inner, "lb_policy ip_hash\n") {
		t.Errorf("內層要看外層說的來源位址，不然全部會分到同一個：\n%s", inner)
	}
	env.Watched = nil
	if text := Render(c, env).Text; !strings.Contains(text, "lb_policy ip_hash\n") || strings.Contains(text, "dd_errors_inner") || strings.Contains(text, UpHeader) {
		t.Errorf("沒有經過中間層時照舊：\n%s", text)
	}
}
