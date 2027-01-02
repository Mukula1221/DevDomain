package engine_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/hostaddr"
	"devdomain/internal/testkit"
)

// 真的 Caddy 說的壞掉，要跟連不連得到用同一個名稱，才看得出有沒有恢復。
func TestTargetFails(t *testing.T) {
	t.Parallel()
	e := testkit.Open(t, nil)
	testkit.Start(t, e)
	up := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }))
	}
	a, b := up(), up()
	defer a.Close()
	target := func(s *httptest.Server) string { return fmt.Sprintf("localhost:%d", testkit.PortOf(t, s.URL)) }
	bad := target(b)
	site := config.NewSite()
	site.Domains, site.Targets = []string{"pair"}, []string{target(a), bad}
	site.Options.HealthPath, site.Options.HealthEvery = "/", "1s"
	saved, err := e.SaveSite(t.Context(), engine.SiteInput{Site: site})
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	c, err := e.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		got, err := e.Targets(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		if got[saved.ID][bad].Skipped {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("一直沒有說壞掉：%+v", got)
		}
	}
	if reach := e.Reach(t.Context(), c); reach[bad] != hostaddr.Refused || reach[target(a)] != hostaddr.Reachable {
		t.Errorf("連不連得到：%v", reach)
	}
}
