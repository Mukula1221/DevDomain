package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
)

func TestAlerts(t *testing.T) {
	c := open(t, nil)
	var got string
	inbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.URL.Path + " " + string(b)
		if strings.HasPrefix(r.URL.Path, "/gone") {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer inbox.Close()
	address := fmt.Sprintf("http://localhost:%d", testkit.PortOf(t, inbox.URL))

	// 還沒存也能試
	c.want(c.send("POST", "/api/alerts/test", map[string]string{"to": "slack", "url": address + "/draft"}), 200, nil)
	if !strings.HasPrefix(got, "/draft ") || !strings.Contains(got, "這是測試") {
		t.Errorf("收到 %q", got)
	}
	c.want(c.send("POST", "/api/alerts/test", map[string]string{"to": "slack", "url": address + "/draft"}, "Accept-Language", "en"), 200, nil)
	if !strings.Contains(got, "This is a test") {
		t.Errorf("要用使用者的語言：%q", got)
	}
	var failed reply.Error
	c.want(c.send("POST", "/api/alerts/test", map[string]string{"to": "slack", "url": address + "/gone/secret"}), 502, &failed)
	if failed.Message != "通知送不出去：對方回應 404，網址可能已經停用了" {
		t.Errorf("得到 %q", failed.Message)
	}
	c.want(c.send("POST", "/api/alerts/test", map[string]string{"to": "slack", "url": "http://example.com/secret"}), 422, &failed)
	if len(failed.Problems) != 1 || failed.Problems[0].Field != "settings.alertUrl" {
		t.Errorf("得到 %+v", failed)
	}
	c.want(c.send("POST", "/api/alerts/test", map[string]string{"to": "", "url": address}), 400, nil)

	// 存進去之後，網頁拿不到網址，但是可以照舊存回去，也可以拿來試
	settings := config.DefaultSettings()
	settings.AlertTo, settings.AlertURL = config.AlertJSON, address+"/secret"
	c.want(c.send("PUT", "/api/settings", settings), 200, nil)
	var state struct{ Config config.Config }
	c.want(c.send("GET", "/api/state", nil), 200, &state)
	mark := state.Config.Settings.AlertURL
	if mark == "" || strings.Contains(mark, "secret") {
		t.Fatalf("網頁拿到 %q", mark)
	}
	state.Config.Settings.LogKeep = 7
	c.want(c.send("PUT", "/api/settings", state.Config.Settings), 200, nil)
	saved, err := c.s.Engine.Store.Load()
	if err != nil || saved.Settings.AlertURL != address+"/secret" || saved.Settings.LogKeep != 7 {
		t.Errorf("存的是 %+v %v", saved.Settings, err)
	}
	c.want(c.send("POST", "/api/alerts/test", map[string]string{"to": "json", "url": mark}), 200, nil)
	if !strings.HasPrefix(got, "/secret ") {
		t.Errorf("要用存著的網址：%q", got)
	}

	var history []struct{ ID string }
	c.want(c.send("GET", "/api/history", nil), 200, &history)
	paths := []string{"/api/state", "/api/export", "/api/history", "/api/events", "/api/caddyfile"}
	for _, h := range history {
		paths = append(paths, "/api/history/"+h.ID)
	}
	for _, path := range paths {
		if w := c.send("GET", path, nil); w.Code != 200 || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s 看得到網址：%d", path, w.Code)
		}
	}
	c.want(c.send("POST", "/api/history/"+history[0].ID+"/restore", nil), 200, nil)
	if saved, _ = c.s.Engine.Store.Load(); saved.Settings.AlertURL != address+"/secret" {
		t.Errorf("還原之後是 %q", saved.Settings.AlertURL)
	}
}
