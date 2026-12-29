package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
)

func TestShare(t *testing.T) {
	s := open(t, nil)
	s.fails(1, "先把 DevDomain 接上這台電腦", "share", "shop")
	s.fails(1, "先把 DevDomain 接上這台電腦", "share")

	var asked view.ShareRequest
	var off []string
	var now []view.Share
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		link := view.Link{Share: view.Share{ID: "s1", Host: "shop.localhost", Until: time.Now().Add(time.Hour), Seen: 2}, URL: "http://127.0.0.1:50123/.devdomain/open/abc"}
		switch r.Method + " " + strings.TrimPrefix(r.URL.Path, control.Path) {
		case "GET state":
			reply.JSON(w, 200, view.State{State: registry.State{Projects: []registry.ProjectState{{Project: registry.Project{ID: "p1", Name: "shop", Servers: []registry.Server{{Path: "web"}}}}}}})
		case "POST share":
			json.NewDecoder(r.Body).Decode(&asked)
			now = []view.Share{link.Share}
			reply.JSON(w, 200, link)
		case "GET share":
			reply.JSON(w, 200, view.Sharing{Shares: now})
		case "GET share/s1":
			reply.JSON(w, 200, link)
		case "DELETE share":
			off = append(off, r.URL.Query().Get("of"))
			reply.JSON(w, 200, struct{}{})
		}
	}))
	t.Cleanup(program.Close)
	s.app.Engine.HostToken, s.app.Engine.HostPort = "secret", testkit.PortOf(t, program.URL)

	contains(t, s.ok("share"), "沒有正在分享的")
	out := s.ok("share", "shop", "--for", "30m", "--address", "127.0.0.1")
	contains(t, out, "開始分享 shop.localhost", "http://127.0.0.1:50123/.devdomain/open/abc", "▄", "同一個網路")
	if asked.Of != "project:p1" || asked.For != 30*time.Minute || asked.Address != "127.0.0.1" || len(asked.Domains) != 1 {
		t.Errorf("得到 %+v", asked)
	}
	contains(t, s.ok("share"), "shop.localhost", "/.devdomain/open/abc", "2")

	s.ok("add", "shop.test", "type=respond", "body=hi")
	s.ok("share", "shop.test", "shop")
	if len(asked.Domains) != 2 || asked.Domains[0].Host != "shop.test" || !strings.HasPrefix(asked.Of, "site:") {
		t.Errorf("得到 %+v", asked)
	}
	s.fails(1, "找不到「nope」", "share", "nope")
	for _, args := range [][]string{{"share", "shop", "--for"}, {"share", "shop", "--nope"}} {
		s.fails(2, "用法", args...)
	}
	contains(t, s.ok("share", "off", "shop"), "已停止分享")
	contains(t, s.ok("share", "off"), "已停止分享")
	if strings.Join(off, ",") != "project:p1," {
		t.Errorf("得到 %q", off)
	}
}
