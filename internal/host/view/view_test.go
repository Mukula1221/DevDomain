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
