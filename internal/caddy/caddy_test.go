package caddy

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devdomain/internal/caddy/caddyfile"
	"devdomain/internal/caddy/command"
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
			raw := command.Validate(t.Context(), bin, env, out.Text)
			var ps config.Problems
			if !errors.As(explain(raw, out), &ps) || len(ps) != 1 || ps[0].Site != c.site || ps[0].Field != c.field || !strings.HasPrefix(ps[0].Message, c.want) {
				t.Errorf("得到 %+v\n原始訊息：%v", ps, raw)
			}
		})
	}
}

func TestExplainKeepsUnknownErrorsReadable(t *testing.T) {
	out, _ := render("", "")
	if err := explain(&command.ConfigError{Message: "loading new config: http app module: start: listening on :443: listen tcp :443: bind: address already in use"}, out); !strings.Contains(err.Error(), "port 443 已經被別的程式佔用") {
		t.Errorf("得到 %v", err)
	}
	if err := explain(&command.ConfigError{Message: "something odd"}, out); err.Error() != "Caddy 不接受這份設定：something odd" {
		t.Errorf("得到 %v", err)
	}
	if err := explain(&command.ConfigError{Message: "loading config: adapting config using caddyfile adapter: Caddyfile:3: odd"}, out); err.Error() != "Caddy 不接受這份設定：odd" {
		t.Errorf("得到 %v", err)
	}
	if err := explain(ErrDown, out); !errors.Is(err, ErrDown) {
		t.Errorf("得到 %v", err)
	}
}

func TestAdminWhenCaddyIsDown(t *testing.T) {
	a := newAdmin(filepath.Join(t.TempDir(), "no.sock"))
	start := time.Now()
	if a.running(t.Context()) {
		t.Error("沒有在跑")
	}
	if err := a.load(t.Context(), ""); !errors.Is(err, ErrDown) {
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
	a := newAdmin(socket)
	for deadline := time.Now().Add(10 * time.Second); !a.running(t.Context()); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Caddy 沒有啟動")
		}
	}
	if err := a.load(t.Context(), conf("respond two")); err != nil {
		t.Errorf("正常的設定：%v", err)
	}
	var bad *command.ConfigError
	if err := a.load(t.Context(), conf("nope")); !errors.As(err, &bad) || !strings.Contains(bad.Message, "unrecognized directive") {
		t.Errorf("不接受的設定：%v", err)
	}
	if err := a.stop(t.Context()); err != nil {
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
