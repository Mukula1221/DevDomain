package engine_test

import (
	"errors"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/testkit"
	"devdomain/lang"
)

func fieldsOf(t *testing.T, err error) string {
	t.Helper()
	var ps config.Problems
	if err != nil && !errors.As(err, &ps) {
		t.Fatal(err)
	}
	out := ""
	for _, p := range ps {
		out += p.Site + ":" + p.Field + " "
	}
	return out
}

// 只檢查的跟真的儲存用同一份規則，但是什麼都不會存。
func TestCheckDoesNotSave(t *testing.T) {
	e := testkit.Open(t, nil)
	was := config.Default()
	for _, domain := range []string{"shop.localhost", "blog.localhost"} {
		s := config.NewSite()
		s.ID, s.Domains, s.Targets = config.NewID(), []string{domain}, []string{"localhost:3000"}
		was.Sites = append(was.Sites, s)
	}
	config.Normalize(&was)
	if err := e.Store.Save(was, lang.T("測試")); err != nil {
		t.Fatal(err)
	}
	shop, blog := was.Clone().Sites[0], was.Clone().Sites[1]
	next := config.NewSite()
	next.Domains = []string{"shop.localhost"}
	if got := fieldsOf(t, e.CheckSite(engine.SiteInput{Site: next})); got != ":domains :targets " {
		t.Errorf("新增的得到 %q", got)
	}
	// 改成跟後面那一筆重複，也要標在正在改的這一筆
	shop.Domains = []string{"blog.localhost"}
	if got := fieldsOf(t, e.CheckSite(engine.SiteInput{Site: shop})); got != shop.ID+":domains " {
		t.Errorf("修改的得到 %q", got)
	}
	blog.Options.Username = "me"
	if got := fieldsOf(t, e.CheckSite(engine.SiteInput{Site: blog})); got != blog.ID+":options.password " {
		t.Errorf("沒有密碼得到 %q", got)
	}
	if err := e.CheckSite(engine.SiteInput{Site: blog, Password: "secret"}); err != nil {
		t.Errorf("填了密碼得到 %v", err)
	}
	s := was.Settings
	s.LogKeep = -1
	if got := fieldsOf(t, e.CheckSettings(s)); got != ":settings.logKeep " {
		t.Errorf("設定得到 %q", got)
	}
	if got := fieldsOf(t, e.CheckForward(config.Forward{Protocol: config.TCP, Port: 0, Targets: []string{"localhost:5432"}})); got != ":port " {
		t.Errorf("轉送得到 %q", got)
	}
	if got := fieldsOf(t, e.CheckBench(engine.BenchInput{Host: "shop.localhost", Path: "a b", Clients: 1})); got != ":bench.path " {
		t.Errorf("壓力測試得到 %q", got)
	}
	if got := fieldsOf(t, e.CheckIssue(t.Context(), []string{"example.com"}, "")); got != ":names " {
		t.Errorf("憑證得到 %q", got)
	}
	now, err := e.Store.Load()
	if err != nil || len(now.Sites) != 2 || now.Settings.LogKeep != was.Settings.LogKeep || len(now.Forwards) != 0 {
		t.Errorf("不能存進去，得到 %+v %v", now, err)
	}
}
