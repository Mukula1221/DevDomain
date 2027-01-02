package view

import (
	"slices"
	"testing"

	"devdomain/internal/host/registry"
)

func TestHosts(t *testing.T) {
	p := registry.ProjectState{
		Project: registry.Project{Name: "shop", Servers: []registry.Server{{Path: "web"}, {Path: "api", Label: "api"}}}, Now: "main",
		Folders: []registry.Folder{{Key: "main"}, {Key: "fix-cart"}}, Copies: []registry.Copy{{Key: "main"}, {Key: "old"}},
	}
	both := func(names ...string) (out []string) {
		for _, n := range names {
			out = append(out, n+".localhost", "api."+n+".localhost")
		}
		return out
	}
	for key, want := range map[string][]string{"": both("shop", "shop-main", "shop-fix-cart", "shop-old"), "main": both("shop", "shop-main"), "fix-cart": both("shop-fix-cart")} {
		if got := Hosts(p, key); !slices.Equal(got, want) {
			t.Errorf("%q 得到 %v，要的是 %v", key, got, want)
		}
	}
}
