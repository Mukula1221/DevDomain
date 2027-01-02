package engine_test

import (
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/testkit"
	"devdomain/lang"
)

// 重開 DevDomain 之後，第一次關掉功能時也要留著內層。
func TestInnerStaysAfterRestart(t *testing.T) {
	e := testkit.Open(t, nil)
	c, err := e.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := config.NewSite()
	s.Domains, s.Targets, s.Options.Network = []string{"shop.localhost"}, []string{"localhost:3000"}, true
	c.Sites = append(c.Sites, s)
	config.Normalize(&c)
	if err := e.Store.Save(c, lang.T("測試")); err != nil {
		t.Fatal(err)
	}
	testkit.Start(t, e)
	if text := testkit.Caddyfile(t, e); !strings.Contains(text, "filter.sock") {
		t.Fatalf("模擬網路要經過中間層：\n%s", text)
	}
	if err := e.Change(t.Context(), lang.T("測試"), func(c *config.Config) error { c.Sites[0].Options.Network = false; return nil }); err != nil {
		t.Fatal(err)
	}
	text := testkit.Caddyfile(t, e)
	if strings.Contains(text, "filter.sock") || !strings.Contains(text, "inner.sock") {
		t.Errorf("關掉之後直接接到目標，內層先留著：\n%s", text)
	}
}
