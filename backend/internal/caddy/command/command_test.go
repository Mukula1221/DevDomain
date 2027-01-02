package command

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devdomain/internal/caddy/caddyfile"
	"devdomain/internal/config"
)

func TestValidateAcceptsGoodConfig(t *testing.T) {
	s := config.NewSite()
	s.ID, s.Domains, s.Targets = "a", []string{"shop.localhost"}, []string{"localhost:5173"}
	c := config.Default()
	c.Sites = []config.Site{s}
	text := caddyfile.Render(c, caddyfile.Env{HostAddr: "127.0.0.1", HTTPPort: 18080, HTTPSPort: 18443, UIPort: 18900, LogDir: os.TempDir(), PagesDir: "/p", SitesDir: "/s", AdminSocket: "/tmp/unused.sock"}).Text
	dir := t.TempDir()
	// 家目錄不能寫，跟在 container 裡一樣。憑證要放進指定的資料夾。
	env := []string{"HOME=/dev/null", "XDG_DATA_HOME=" + dir, "XDG_CONFIG_HOME=" + dir}
	if err := Validate(t.Context(), "caddy", env, text); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "caddy", "pki")); err != nil {
		t.Errorf("沒有用指定的資料夾：%v", err)
	}
}

func TestLastErrorReadsEveryFormat(t *testing.T) {
	cases := map[string]string{
		"一般文字":  "2026/12/25 22:57:32.118\tINFO\thttp\tok\t{\"a\": 1}\n2026/12/25 22:57:32.118\tERROR\tloading http app module: boom\n",
		"有顏色":   "2026/12/25 22:57:32.118\t\x1b[31mERROR\x1b[0m\tloading http app module: boom\n",
		"JSON":  "{\"level\":\"info\",\"msg\":\"x\"}\n{\"level\":\"error\",\"msg\":\"loading http app module: boom\"}\n",
		"舊版的寫法": "Error: loading http app module: boom\n",
	}
	for name, text := range cases {
		if got := LastError(text); got != "loading http app module: boom" {
			t.Errorf("%s：得到 %q", name, got)
		}
	}
	if got := LastError("2026/12/25 22:57:32.118\tERROR\ttls.obtain\tfailed\t{\"identifier\": \"a\"}\n"); got != "tls.obtain: failed" {
		t.Errorf("得到 %q", got)
	}
}

func TestHashPasswordAndVersion(t *testing.T) {
	hash, err := HashPassword(context.Background(), "caddy", "密 碼'\"")
	if err != nil || !strings.HasPrefix(hash, "$2") {
		t.Errorf("得到 %q, %v", hash, err)
	}
	v, err := Version(t.Context(), "caddy")
	if err != nil || !strings.HasPrefix(v, "v2.") {
		t.Errorf("得到 %q, %v", v, err)
	}
	if _, err := Version(t.Context(), "/no/such/caddy"); err == nil {
		t.Error("沒有執行檔應該報錯")
	}
}
