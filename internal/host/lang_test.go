package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/lang"
)

// 錯誤用對方的語言回答。使用者在管理畫面選的要記住，右下角的圖示才會跟著換。
func TestLanguage(t *testing.T) {
	k := serve(t, t.TempDir())
	lost := func(c *control.Client) string {
		t.Helper()
		err := c.Call(t.Context(), "POST", "start", map[string]string{"project": "nope", "copy": "main"}, nil)
		if err == nil {
			t.Fatal("沒有這個專案，要失敗")
		}
		return err.Error()
	}
	c := control.Local(k.o)
	if got := lost(c); !strings.Contains(got, "找不到") {
		t.Errorf("沒有指定語言時是原文，得到 %q", got)
	}
	if got := lost(c.In("de")); !strings.Contains(got, "nicht gefunden") {
		t.Errorf("要用德文回答，得到 %q", got)
	}
	if got := k.o.Chosen(); got != "" {
		t.Errorf("只是問的時候用德文，不能記成使用者選的，得到 %q", got)
	}

	c.Chosen = "ja"
	lost(c)
	if got := k.o.Chosen(); got != "ja" {
		t.Errorf("使用者選了日文，記住的是 %q", got)
	}
	corner, _, _ := onPaper(t, k)
	if got := draw(corner.items()); !strings.Contains(got, "DevDomain を開く") {
		t.Errorf("右下角的選單要是日文，得到\n%s", got)
	}
	c.Chosen = control.NoChoice
	lost(c)
	if got := k.o.Chosen(); got != "" {
		t.Errorf("改回跟著瀏覽器就要忘記，得到 %q", got)
	}
}

// token 不對的請求什麼都不能改，連語言也不行。
func TestLanguageNeedsToken(t *testing.T) {
	k := serve(t, t.TempDir())
	c := control.Local(k.o)
	c.Token, c.Chosen = "wrong", "ja"
	if err := c.Call(t.Context(), "GET", "state", nil, nil); err == nil {
		t.Error("token 不對要拒絕")
	}
	if got := k.o.Chosen(); got != "" {
		t.Errorf("token 不對，不能記住語言，得到 %q", got)
	}
}

// 專案的狀態也照對方的語言，例如主資料夾的稱呼、還沒啟動就知道的失敗原因。
func TestStateLanguage(t *testing.T) {
	k, main, _ := remembered(t)
	if err := os.WriteFile(filepath.Join(main, "api", "package.json"), []byte(`{"dependencies":{"express":"5"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	k.edit(func(p *registry.Project) { p.Servers[1].Command = "npm run dev" })
	k.o.Lang = "en"
	k.want(1, []string{"server", "start", "shop", "nope"}, "Main folder, fix-cart")
	k.want(1, []string{"server", "start", "shop", "--only", "api"}, "api didn't start", "Packages aren't installed. Run npm install in")
	for c, want := range map[lang.Code]struct{ title, why string }{
		"zh-TW": {"主資料夾", "尚未安裝套件"}, "en": {"Main folder", "Packages aren't installed"}, "de": {"Hauptordner", "Pakete sind nicht installiert"},
	} {
		s, err := control.Local(k.o).In(c).State(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		p := s.Projects[0]
		if p.Folders[0].Title != want.title || p.Failures[0].Title != want.title || !strings.Contains(p.Failures[0].Lines[0], want.why) {
			t.Errorf("%s 得到 %+v %+v", c, p.Folders, p.Failures)
		}
	}
}

// 指令的輸出只有中文和英文。
func TestCommandInEnglish(t *testing.T) {
	k := serve(t, t.TempDir())
	k.o.Lang = "en"
	k.want(0, []string{"server"}, "No projects yet. Start a server and its project appears by itself.")
	k.want(2, []string{"server", "fly"}, "There's no “server fly” command.", "Usage:")
	k.want(1, []string{"server", "start", "nope"}, "No projects yet.")
}

// 沒有在畫面上選語言時，DEVDOMAIN_LANG 指定的要比系統的優先。
func TestLanguageFromEnv(t *testing.T) {
	t.Setenv("DEVDOMAIN_LANG", "de-DE")
	o, err := control.OptionsFromEnv("0.0.0")
	if err != nil || o.System != "de" || o.Lang != "en" {
		t.Errorf("圖示要用德文、指令要用英文，得到 %q %q %v", o.System, o.Lang, err)
	}
}
