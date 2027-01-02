package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 使用者在「外觀和語言」選的優先，沒有選就看瀏覽器，沒有支援的用英文。
func TestLanguage(t *testing.T) {
	c := open(t, nil)
	c.want(c.send("POST", "/api/sites", map[string]any{"site": site("shop.localhost")}), http.StatusOK, nil)
	const accept = "Accept-Language"
	says := func(name, want, label, page string, headers ...string) {
		t.Helper()
		var lost struct{ Message string }
		c.want(c.send("GET", "/api/nothing", nil, headers...), http.StatusNotFound, &lost)
		var history []struct{ Label string }
		c.want(c.send("GET", "/api/history", nil, headers...), http.StatusOK, &history)
		if lost.Message != want || history[0].Label != label {
			t.Errorf("%s：得到 %q 和 %q，要是 %q 和 %q", name, lost.Message, history[0].Label, want, label)
		}
		if w := c.send("GET", "/", nil, headers...); !strings.Contains(w.Body.String(), page) || w.Header().Get("Vary") != accept {
			t.Errorf("%s：網頁要有 %s，得到 %s %v", name, page, w.Body, w.Header())
		}
	}
	choose := func(lang string, status int) {
		t.Helper()
		c.want(c.send("PATCH", "/api/preferences", map[string]any{"lang": lang}), status, nil)
	}

	says("不知道是什麼語言", "不支援這個功能", "新增 shop.localhost", `data-lang="auto" lang="zh-Hant-TW" dir="ltr"`)
	says("瀏覽器是德文", "Diese Funktion gibt es nicht", "shop.localhost hinzugefügt", `data-lang="auto" lang="de" dir="ltr"`, accept, "de-DE,de;q=0.9")
	says("瀏覽器是沒有支援的語言", "There's no such feature", "Added shop.localhost", `data-lang="auto" lang="en" dir="ltr"`, accept, "sv-SE")
	choose("ja", http.StatusOK)
	says("選了日文", "この機能はありません", "shop.localhost を追加", `data-lang="ja" lang="ja" dir="ltr"`, accept, "de-DE")
	choose("ar", http.StatusOK)
	says("選了阿拉伯文", "هذه الميزة غير موجودة", "إضافة \u2068shop.localhost\u2069", `data-lang="ar" lang="ar" dir="rtl"`, accept, "de-DE")
	choose("xx", http.StatusUnprocessableEntity)
	choose("auto", http.StatusOK)
	says("改回依瀏覽器設定", "Diese Funktion gibt es nicht", "shop.localhost hinzugefügt", `data-lang="auto" lang="de"`, accept, "de-DE")
}

// 設定檔壞掉時要請使用者去還原，看不懂那句話的人要能先換語言。
func TestLanguageWithBrokenConfig(t *testing.T) {
	c := open(t, nil)
	if err := os.WriteFile(filepath.Join(c.s.Engine.DataDir, "devdomain", "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.want(c.send("PATCH", "/api/preferences", map[string]any{"lang": "de"}), http.StatusOK, nil)
	var st struct {
		Preferences Preferences
		Error       struct{ Message string }
	}
	c.want(c.send("GET", "/api/state", nil), http.StatusOK, &st)
	if st.Preferences.Lang != "de" || !strings.Contains(st.Error.Message, "Einstellungsdatei") {
		t.Errorf("要換成德文，得到 %q %+v", st.Preferences.Lang, st.Error)
	}
}

// Caddy 不接受目前的設定時換不了語言。不能只記住一半，不然再選一次會說成功，提示頁卻沒有換。
func TestLanguageWhenCaddyRefuses(t *testing.T) {
	c := open(t, nil)
	cfg, err := c.s.Engine.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Settings.ExtraCaddyfile = "nope.localhost {\n\tnosuchthing\n}"
	if err := c.s.Engine.Store.Save(cfg, nil); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		c.want(c.send("PATCH", "/api/preferences", map[string]any{"lang": "de"}), http.StatusUnprocessableEntity, nil)
		if got := c.s.Engine.Chosen(); got != "" {
			t.Errorf("沒有換成功，不能記成 %q", got)
		}
	}
}

// 給 AI 看的說明只有中文和英文，中文以外的語言都用英文。
func TestAssistantInEnglish(t *testing.T) {
	c, _ := openAssistant(t)
	c.want(c.send("PATCH", "/api/preferences", map[string]any{"lang": "fr"}), http.StatusOK, nil)
	han := regexp.MustCompile(`\p{Han}`)
	for _, method := range []string{"initialize", "tools/list"} {
		w := c.send("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": map[string]any{"protocolVersion": "2025-11-25"}})
		text := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(text, "start_server") || han.MatchString(text) {
			t.Errorf("%s 還有中文：%d %s", method, w.Code, text)
		}
	}
	c.good("list_projects", nil, "shop")
	if text := c.bad("start_server", map[string]any{"project": "nope"}, "Can't find “nope”"); han.MatchString(text) {
		t.Errorf("還有中文：%s", text)
	}
}
