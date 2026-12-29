package view

import (
	"testing"

	"devdomain/internal/host/registry"
	"devdomain/lang"
)

// 英文的使用者照著清單上的名稱打，要找得到。中文的也一樣。
func TestServerName(t *testing.T) {
	p := registry.ProjectState{
		Project: registry.Project{Name: "shop", Servers: []registry.Server{{Path: "web"}}},
		Copies:  []registry.Copy{{Key: "main", Servers: []registry.CopyServer{{Path: "web"}}}},
	}
	for c, want := range map[lang.Code]string{lang.Source: "伺服器", lang.English: "Server"} {
		name := List(State{State: registry.State{Projects: []registry.ProjectState{p}}}, c)[0].Copies[0].Servers[0].Name
		if name != want {
			t.Errorf("%s 的清單要寫 %q，得到 %q", c, want, name)
		}
		if got, err := Only(p, name); err != nil || len(got) != 1 || got[0] != "web" {
			t.Errorf("照著清單上的 %q 要找得到，得到 %v %v", name, got, err)
		}
	}
	if _, err := Only(p, "api"); err == nil {
		t.Error("沒有的要說找不到")
	}
}

// 每個伺服器前面都有一段時，只寫專案名稱的網域不存在，給了也打不開。
func TestProjectURL(t *testing.T) {
	web, api := registry.Server{Path: "web"}, registry.Server{Path: "api", Label: "api"}
	for _, c := range []struct {
		servers       []registry.Server
		project, copy string
	}{
		{[]registry.Server{api}, "https://api.shop.localhost", "https://api.shop-main.localhost"},
		{[]registry.Server{api, web}, "https://shop.localhost", "https://shop-main.localhost"},
	} {
		p := registry.ProjectState{
			Project: registry.Project{Name: "shop", Servers: c.servers},
			Now:     "main",
			Copies:  []registry.Copy{{Key: "main", Domain: "shop-main.localhost"}},
		}
		got := List(State{HTTPSPort: 443, State: registry.State{Projects: []registry.ProjectState{p}}}, lang.Source)[0]
		if got.URL != c.project || got.Copies[0].URL != c.copy {
			t.Errorf("要給 %s 和 %s，得到 %s 和 %s", c.project, c.copy, got.URL, got.Copies[0].URL)
		}
	}
}
