package engine

import (
	"fmt"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/lang"
)

func TestWhatIsShared(t *testing.T) {
	e, h, _ := hosted(t)
	e.HTTPPort = 8080
	h.state.Projects = []registry.ProjectState{{Project: registry.Project{ID: "p1", Name: "shop", Servers: []registry.Server{{Path: "web"}, {Path: "api", Label: "api"}}}, Now: "main"}}
	h.state.Containers = []registry.Container{{Name: "x", Domain: "api.web.localhost"}, {Name: "y", Domain: "front.web.localhost"}, {Name: "z", Domain: "blog.localhost"}, {Name: "none"}}
	add := func(change func(s *config.Site)) string {
		t.Helper()
		s := config.NewSite()
		change(&s)
		saved, err := e.SaveSite(t.Context(), SiteInput{Site: s})
		if err != nil {
			t.Fatal(err)
		}
		return SiteKey(saved.ID)
	}
	text := func(domains ...string) func(*config.Site) {
		return func(s *config.Site) { s.Domains, s.Type, s.Body = domains, config.TypeRespond, "x" }
	}
	own := add(func(s *config.Site) {
		s.Domains, s.Type, s.Project, s.Server = []string{"my.test"}, config.TypeProject, "p1", "web"
	})
	plain := add(func(s *config.Site) { text("old.test", "*.old.test")(s); s.Options.HTTPS = config.HTTPSOff })
	wild := add(text("*.any.test"))
	for _, x := range []struct {
		of   []string
		want string
	}{
		{[]string{ProjectKey("p1")}, "[{shop.localhost 0} {api.shop.localhost 0}]"},
		{[]string{own}, "[{my.test 0} {shop.localhost 0} {api.shop.localhost 0}]"},
		{[]string{view.ContainerKey + "front.web.localhost"}, "[{front.web.localhost 0} {api.web.localhost 0}]"}, // 同一個 compose 專案的一起分享
		{[]string{view.ContainerKey + "blog.localhost"}, "[{blog.localhost 0}]"},
		{[]string{plain, ProjectKey("p1")}, "[{old.test 8080} {shop.localhost 0} {api.shop.localhost 0}]"},
	} {
		if _, err := e.Share(t.Context(), x.of, "", "", lang.Source); err != nil {
			t.Fatal(err)
		}
		if got := h.shared[len(h.shared)-1]; fmt.Sprint(got.Domains) != x.want || got.Of != x.of[0] || got.For.String() != "1h0m0s" {
			t.Errorf("%v 得到 %+v", x.of, got)
		}
	}
	for _, of := range [][]string{{wild}, {}, {SiteKey("nope")}, {ProjectKey("nope")}, {view.ContainerKey + "nope.localhost"}, {view.ContainerKey}} {
		if _, err := e.Share(t.Context(), of, "", "", lang.Source); err == nil {
			t.Errorf("%v 不能分享", of)
		}
	}
	if err := e.DeleteSite(t.Context(), "old.test"); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(h.unshared) != "["+plain+"]" {
		t.Errorf("刪掉的網域要停止分享，得到 %v", h.unshared)
	}
	e.HostToken = ""
	if _, err := e.Share(t.Context(), []string{plain}, "", "", lang.Source); err != ErrNoShare {
		t.Errorf("得到 %v", err)
	}
}
