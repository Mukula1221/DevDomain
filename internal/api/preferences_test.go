package api

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestPreferences(t *testing.T) {
	c := open(t, nil)
	now := func() Preferences {
		t.Helper()
		var s struct{ Preferences Preferences }
		c.want(c.send("GET", "/api/state", nil), http.StatusOK, &s)
		return s.Preferences
	}
	if p := now(); p.Mode != "auto" || p.Color != "blue" || p.View == nil {
		t.Errorf("預設是 %+v", p)
	}
	c.want(c.send("PATCH", "/api/preferences", map[string]any{"color": "violet", "view": map[string]any{"logs": "server", "guide": "closed"}}), http.StatusOK, nil)
	c.want(c.send("PATCH", "/api/preferences", map[string]any{"mode": "dark", "view": map[string]any{"guide": nil, "x": `$1"><script>`}}), http.StatusOK, nil)
	if p := now(); p.Mode != "dark" || p.Color != "violet" || p.View["logs"] != "server" || len(p.View) != 2 {
		t.Errorf("只改有寫的，得到 %+v", p)
	}
	for _, path := range []string{"/", "/logs"} { // 送出去就是選好的顏色，畫面才不會先閃一下別的
		page := c.send("GET", path, nil)
		if text := page.Body.String(); !strings.HasPrefix(text, `<html data-mode="dark" data-color="violet" data-view="{&#34;logs&#34;:&#34;server&#34;,`) || !strings.Contains(text, "$1") || strings.Contains(text, "<script>") || page.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s 得到 %s %v", path, text, page.Header())
		}
	}
	picked := strings.Repeat("7fb10353,", 100)
	c.want(c.send("PATCH", "/api/preferences", map[string]any{"view": map[string]any{"start": picked}}), http.StatusOK, nil)
	if p := now(); p.View["start"] != picked {
		t.Errorf("總覽勾很多專案也要記得住，得到 %q", p.View["start"])
	}
	c.want(c.send("PATCH", "/api/preferences", map[string]any{"view": map[string]any{"start": nil}}), http.StatusOK, nil)
	long := strings.Repeat("a", maxViewText+1)
	many := map[string]any{}
	for i := range 61 {
		many[strings.Repeat("k", i+1)] = "1"
	}
	for name, body := range map[string]map[string]any{
		"沒有的顏色": {"color": `red" onload="x`}, "沒有的模式": {"mode": "night"}, "太長": {"view": map[string]any{"a": long}}, "太多": {"view": many},
	} {
		if w := c.send("PATCH", "/api/preferences", body); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s：得到 %d %s", name, w.Code, w.Body)
		}
	}
	if p := now(); p.Color != "violet" || len(p.View) != 2 {
		t.Errorf("不合規則的不能存進去：%+v", p)
	}
	if err := os.WriteFile(c.s.preferencesFile(), []byte("{壞掉"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := now(); p.Mode != "auto" || p.Color != "blue" {
		t.Errorf("檔案壞掉要用預設的，得到 %+v", p)
	}
}
