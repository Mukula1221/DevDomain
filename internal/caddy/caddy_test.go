package caddy

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devdomain/internal/caddyfile"
	"devdomain/internal/config"
)

func render(custom, global string) (caddyfile.Output, string) {
	s := config.NewSite()
	s.ID, s.Domains, s.Targets, s.Options.Custom = "a", []string{"shop.localhost"}, []string{"localhost:5173"}, custom
	c := config.Default()
	c.Sites, c.Settings.GlobalOptions = []config.Site{s}, global
	out := caddyfile.Render(c, caddyfile.Env{HostAddr: "127.0.0.1", HTTPPort: 18080, HTTPSPort: 18443, UIPort: 18900, LogDir: os.TempDir(), PagesDir: "/p", SitesDir: "/s", AdminSocket: "/tmp/unused.sock"})
	return out, "caddy"
}

func TestValidateAcceptsGoodConfig(t *testing.T) {
	out, bin := render("header X-A 1", "")
	dir := t.TempDir()
	// 家目錄不能寫，跟在 container 裡一樣。憑證要放進指定的資料夾。
	env := []string{"HOME=/dev/null", "XDG_DATA_HOME=" + dir, "XDG_CONFIG_HOME=" + dir}
	if err := Validate(t.Context(), bin, env, out.Text); err != nil {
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

func TestExplainPointsAtTheLineTheUserWrote(t *testing.T) {
	env := append(os.Environ(), "XDG_DATA_HOME="+t.TempDir())
	cases := []struct{ name, custom, global, site, field, want string }{
		{"不認得的指令", "header X-A 1\nfoo bar", "", "a", "options.custom", "第 2 行：Caddy 不認得「foo」"},
		{"參數不對", "header X-A 1\n\nrespond a b c d", "", "a", "options.custom", "第 3 行："},
		{"少了結尾的大括號", "header {\n\tX-A 1", "", "a", "options.custom", "大括號沒有成對"},
		{"多了大括號", "header X-A 1\n}", "", "a", "options.custom", "第 2 行：多了一個 }"},
		{"區塊裡面寫錯", "header X-A 1\ntls {\n\tnope\n}", "", "a", "options.custom", "第 3 行："},
		{"全域選項不對", "", "no_such_option", "", "settings.globalOptions", "第 1 行：Caddy 不認得「no_such_option」"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, bin := render(c.custom, c.global)
			raw := Validate(t.Context(), bin, env, out.Text)
			var ps config.Problems
			if !errors.As(Explain(raw, out), &ps) || len(ps) != 1 || ps[0].Site != c.site || ps[0].Field != c.field || !strings.HasPrefix(ps[0].Message, c.want) {
				t.Errorf("得到 %+v\n原始訊息：%v", ps, raw)
			}
		})
	}
}

func TestExplainKeepsUnknownErrorsReadable(t *testing.T) {
	out, _ := render("", "")
	if err := Explain(&ConfigError{Message: "loading new config: http app module: start: listening on :443: listen tcp :443: bind: address already in use"}, out); !strings.Contains(err.Error(), "port 443 已經被別的程式佔用") {
		t.Errorf("得到 %v", err)
	}
	if err := Explain(&ConfigError{Message: "something odd"}, out); err.Error() != "Caddy 不接受這份設定：something odd" {
		t.Errorf("得到 %v", err)
	}
	if err := Explain(&ConfigError{Message: "loading config: adapting config using caddyfile adapter: Caddyfile:3: odd"}, out); err.Error() != "Caddy 不接受這份設定：odd" {
		t.Errorf("得到 %v", err)
	}
	if err := Explain(ErrDown, out); !errors.Is(err, ErrDown) {
		t.Errorf("得到 %v", err)
	}
}

func TestAdminWhenCaddyIsDown(t *testing.T) {
	a := NewAdmin(filepath.Join(t.TempDir(), "no.sock"))
	start := time.Now()
	if a.Running(t.Context()) {
		t.Error("沒有在跑")
	}
	if err := a.Load(t.Context(), ""); !errors.Is(err, ErrDown) {
		t.Errorf("得到 %v", err)
	}
	if time.Since(start) > time.Second {
		t.Error("不應該卡住")
	}
}

func TestAdminControlsRealCaddy(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "a.sock")
	conf := func(body string) string {
		return "{\n\tadmin unix/" + socket + "\n\tpersist_config off\n}\nhttp://127.0.0.1:18099 {\n\t" + body + "\n}\n"
	}
	file := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(file, []byte(conf("respond one")), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("caddy", "run", "--config", file, "--adapter", "caddyfile")
	cmd.Env = append(os.Environ(), "XDG_DATA_HOME="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	a := NewAdmin(socket)
	for deadline := time.Now().Add(10 * time.Second); !a.Running(t.Context()); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Caddy 沒有啟動")
		}
	}
	if err := a.Load(t.Context(), conf("respond two")); err != nil {
		t.Errorf("正常的設定：%v", err)
	}
	var bad *ConfigError
	if err := a.Load(t.Context(), conf("nope")); !errors.As(err, &bad) || !strings.Contains(bad.Message, "unrecognized directive") {
		t.Errorf("不接受的設定：%v", err)
	}
	if err := a.Stop(t.Context()); err != nil {
		t.Errorf("停止：%v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Caddy 應該正常結束：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Caddy 沒有結束")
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
