package api

import (
	"encoding/json"
	"slices"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/reply"
)

func (c *client) domains() (out []string) {
	c.t.Helper()
	cfg, err := c.s.Engine.Store.Load()
	if err != nil {
		c.t.Fatal(err)
	}
	for _, s := range cfg.Sites {
		out = append(out, s.Domains[0])
	}
	return out
}

func (c *client) add(sites ...config.Site) (ids []string) {
	c.t.Helper()
	for _, s := range sites {
		var saved config.Site
		c.want(c.send("POST", "/api/sites", map[string]any{"site": s}), 200, &saved)
		ids = append(ids, saved.ID)
	}
	return ids
}

func TestReorder(t *testing.T) {
	c := open(t, nil)
	ids := c.add(site("a"), site("b"), site("c"))
	c.want(c.send("PUT", "/api/sites/order", map[string]any{"ids": []string{ids[2], "gone", ids[0]}}), 200, nil)
	if got := c.domains(); !slices.Equal(got, []string{"c.localhost", "a.localhost", "b.localhost"}) {
		t.Errorf("沒有列到的排在最後，得到 %v", got)
	}
}

// 還原之前，畫面要說得出會變什麼。
func TestHistoryEntry(t *testing.T) {
	c := open(t, nil)
	c.add(site("a"), site("b"))
	var list []config.Entry
	c.want(c.send("GET", "/api/history", nil), 200, &list)
	var old config.Config
	c.want(c.send("GET", "/api/history/"+list[1].ID, nil), 200, &old)
	if len(old.Sites) != 1 || old.Sites[0].Domains[0] != "a.localhost" {
		t.Errorf("得到 %+v", old.Sites)
	}
	c.want(c.send("GET", "/api/history/..%2Fconfig", nil), 404, nil)
}

// 同事給的檔案不能蓋掉自己的網域。
func TestMerge(t *testing.T) {
	c := open(t, nil)
	locked := site("locked")
	locked.Options.Username = "demo"
	c.want(c.send("POST", "/api/sites", map[string]any{"site": locked, "password": "hunter2"}), 200, nil)
	c.add(site("shop"), site("mine"))
	exported := json.RawMessage(c.send("GET", "/api/export", nil).Body.Bytes())
	c.want(c.send("POST", "/api/reset", map[string]bool{"all": true}), 200, nil)

	own := site("shop")
	own.Body = "自己的"
	c.add(site("own"), own)
	settings := config.DefaultSettings()
	settings.LogKeep = 9
	c.want(c.send("PUT", "/api/settings", settings), 200, nil)
	var got engine.Imported
	c.want(c.send("POST", "/api/import?add", exported), 200, &got)
	if got.Added != 2 || !slices.Equal(got.Skipped, []string{"shop.localhost"}) || !slices.Equal(got.Waiting, []string{"locked.localhost"}) {
		t.Errorf("得到 %+v", got)
	}
	if list := c.domains(); !slices.Equal(list, []string{"own.localhost", "shop.localhost", "locked.localhost", "mine.localhost"}) {
		t.Errorf("得到 %v", list)
	}
	cfg, _ := c.s.Engine.Store.Load()
	if cfg.Sites[1].Body != "自己的" || !cfg.Sites[2].Paused || cfg.Settings.LogKeep != 9 {
		t.Errorf("已經有的和整體設定不能動：%+v", cfg)
	}
	var e reply.Error
	if w := c.send("POST", "/api/import?add", exported); w.Code == 200 || json.Unmarshal(w.Body.Bytes(), &e) != nil || e.Message == "" {
		t.Errorf("都已經有的時候要說明，得到 %d %s", w.Code, w.Body)
	}
}
