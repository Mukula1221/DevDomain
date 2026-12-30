package registry

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"devdomain/internal/config"
)

// four 是四個專案，shop 有前端和後端。
func four(t *testing.T) *Registry {
	t.Helper()
	r := open(t)
	set(t, r, server("/shop", "", "web", 3000, 1), server("/shop", "", "api", 5000, 2), server("/auth", "", "web", 5276, 3), server("/blog", "", "web", 4000, 4), server("/admin", "", "web", 4100, 5))
	return r
}

func saveGroup(t *testing.T, r *Registry, g Group) Group {
	t.Helper()
	got, err := r.SaveGroup(g)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func join(t *testing.T, r *Registry, name, group string) {
	t.Helper()
	if err := edit(t, r, name, func(p *Project) { p.Group = group }); err != nil {
		t.Fatal(err)
	}
}

func TestGroups(t *testing.T) {
	r := four(t)
	shop, auth, blog := id(t, r, "shop"), id(t, r, "auth"), id(t, r, "blog")
	site := saveGroup(t, r, Group{Name: " 網站 ", Members: []Member{{auth, map[string]int{"web": 1}}, {shop, map[string]int{"api": 3, "web": 5}}}})
	if site.ID == "" || site.Name != "網站" {
		t.Errorf("得到 %+v", site)
	}
	steps := func(want ...int) {
		t.Helper()
		got := []int{r.StepOf(site.ID, auth, "web"), r.StepOf(site.ID, shop, "api"), r.StepOf(site.ID, shop, "web"), r.StepOf(site.ID, blog, "web")}
		if !slices.Equal(got, want) {
			t.Errorf("auth、api、web、blog 在第 %v 步，要是 %v", got, want)
		}
	}
	steps(1, 2, 3, 0) // 中間空的步驟拿掉

	set(t, r, server("/shop", "", "worker", 7000, 6))
	if got := r.StepOf(site.ID, shop, "worker"); got != 3 {
		t.Errorf("之後多出來的伺服器排在同一個專案最後的那一步，得到 %d", got)
	}
	if err := edit(t, r, "shop", func(p *Project) { p.Servers[p.server("api")].Skip = true }); err != nil {
		t.Fatal(err)
	}
	steps(1, 0, 3, 0)
	if err := edit(t, r, "auth", func(p *Project) { p.Off = true }); err != nil {
		t.Fatal(err)
	}
	steps(0, 0, 3, 0)

	again, err := Open(r.file)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Group(site.ID); !ok || got.Name != "網站" || len(got.Members) != 2 {
		t.Errorf("重新打開之後要還在，得到 %+v", got)
	}
	site.Name, site.Members = "商店", site.Members[1:]
	saveGroup(t, r, site)
	if list := r.State().Groups; len(list) != 1 || list[0].Name != "商店" || len(list[0].Members) != 1 {
		t.Errorf("修改之後是 %+v", list)
	}
}

func TestGroupRejects(t *testing.T) {
	r := four(t)
	one := []Member{{id(t, r, "shop"), map[string]int{"web": 1}}}
	saveGroup(t, r, Group{Name: "網站", Members: one})
	whole := filepath.Join(t.TempDir(), "compose.yaml")
	for _, x := range []struct {
		field string
		group Group
	}{
		{"name", Group{Name: "  ", Members: one}},
		{"name", Group{Name: "網站", Members: one}},
		{"name", Group{Name: strings.Repeat("長", 41), Members: one}},
		{"members", Group{Name: "空的"}},
		{"members", Group{Name: "沒有這個專案", Members: []Member{{"nope", nil}}}},
		{"members", Group{Name: "重複", Members: append(slices.Clone(one), one...)}},
		{"containers", Group{Name: "不是 docker", Containers: []Supply{{Need: Need{Engine: "rm", Name: "db"}}}}},
		{"containers", Group{Name: "沒有名稱", Containers: []Supply{{Need: Need{Engine: "docker"}}}}},
		{"containers", Group{Name: "像參數", Containers: []Supply{{Need: Need{Engine: "docker", Name: "--privileged"}}}}},
		{"containers", Group{Name: "不是 compose 檔", Containers: []Supply{{Need: Need{Engine: "docker", File: filepath.Join(t.TempDir(), "package.json")}}}}},
		{"containers", Group{Name: "重複", Containers: []Supply{{Need: Need{Engine: "docker", Name: "db"}}, {Need: Need{Engine: "docker", Name: "db", Project: "shop"}}}}},
		{"containers", Group{Name: "整個和其中一個", Containers: []Supply{{Need: Need{Engine: "docker", File: whole, Project: "shop"}}, {Need: Need{Engine: "docker", Name: "db", File: whole, Project: "shop"}}}}},
	} {
		_, err := r.SaveGroup(x.group)
		var ps config.Problems
		if !errors.As(err, &ps) || ps[0].Field != x.field {
			t.Errorf("%q 要說 %s 有問題，得到 %v", x.group.Name, x.field, err)
		}
	}
	if _, err := r.SaveGroup(Group{ID: "nope", Name: "不見了", Members: one}); err == nil {
		t.Error("修改已經刪掉的群組要說不行")
	}
	if n := len(r.State().Groups); n != 1 {
		t.Errorf("不成立的不能存，現在有 %d 個", n)
	}
}

// 群組可以選整個 compose 或單獨一個 container，跟專案一起排順序。
func TestGroupContainers(t *testing.T) {
	r := four(t)
	shop, file := id(t, r, "shop"), filepath.Join(t.TempDir(), "compose.yaml")
	infra, cache := Need{Engine: "docker", File: file, Project: "infra"}, Need{Engine: "docker", Name: "cache"}
	g := saveGroup(t, r, Group{Name: "網站", Members: []Member{{shop, map[string]int{"api": 4, "web": 6}}}, Containers: []Supply{{infra, 2}, {cache, 6}}})
	steps := func() []int {
		return []int{r.StepOf(g.ID, "", infra.Ref()), r.StepOf(g.ID, shop, "api"), r.StepOf(g.ID, shop, "web"), r.StepOf(g.ID, "", cache.Ref()), r.StepOf(g.ID, "", Need{Engine: "docker", Name: "other"}.Ref())}
	}
	if got := steps(); !slices.Equal(got, []int{1, 2, 3, 3, 0}) {
		t.Errorf("中間空的步驟拿掉，得到 %v", got)
	}
	if got := FromRef(infra.Ref()); got != infra {
		t.Errorf("換回來要一樣，得到 %+v", got)
	}
	if got := r.CallFrom(shop, "", infra.Ref()).String() + r.CallFrom("", "", cache.Ref()).String(); got != "container（infra）container（cache）" {
		t.Errorf("在等 container 時寫名稱，得到 %s", got)
	}
	if got := r.Needed(); !slices.Equal(got, []string{"docker"}) {
		t.Errorf("要定時看哪些指令，得到 %v", got)
	}
	if got, ok := r.Stored(Need{Engine: "docker", File: file}); !ok || got != infra {
		t.Errorf("找得到存起來的，得到 %+v", got)
	}

	// 只有 container 的群組，開著是看 container
	only := saveGroup(t, r, Group{Name: "資料庫", Containers: []Supply{{Need: infra}}})
	open := func() bool { return r.State().Groups[1].Open }
	if open() {
		t.Error("裡面都沒有在跑，不算開著")
	}
	r.SetCrates([]Crate{{Engine: "docker", Name: "infra-db", File: file, Project: "infra", State: "running", Ports: []int{5432}}}, []string{"docker"}, nil)
	if !open() {
		t.Error("container 在跑，不管是誰打開的，群組都是開著的")
	}
	if r.Opened(only.ID) || r.State().Groups[0].Open {
		t.Error("沒有從群組啟動過，有專案的群組也不算開著")
	}
	if r.SetOpen(only.ID, true); !r.Opened(only.ID) {
		t.Error("啟動過要記得")
	}
	r.SetJobs([]Job{{ID: "a", Server: infra.Ref(), Waiting: true, Group: g.ID, For: []At{{shop, "", "api"}}}, {ID: "b", Server: cache.Ref(), Failed: true, Why: errors.New("port is already allocated")}})
	list := r.State().Groups[0].Containers
	if x := list[0]; x.Title != "infra" || x.State != "running" || x.Count != 1 || !slices.Equal(x.Ports, []int{5432}) || x.Step != 1 || !x.Waiting || x.For != "shop 的 api" {
		t.Errorf("得到 %+v", x)
	}
	if x := list[1]; x.State != Gone || x.Wrong != "port is already allocated" || x.Waiting {
		t.Errorf("得到 %+v", x)
	}

	r.SetJobs(nil)
	r.leaveGroups(shop)
	if list := r.State().Groups; len(list) != 2 || len(list[0].Members) != 0 {
		t.Errorf("專案移除之後還有 container，群組要留著，得到 %+v", list)
	}
	again, err := Open(r.file)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := again.Group(only.ID); len(got.Containers) != 1 || got.Containers[0] != (Supply{infra, 1}) {
		t.Errorf("重新打開之後要還在，得到 %+v", got)
	}
}

func TestGroupsFollowProjects(t *testing.T) {
	r := four(t)
	shop, auth, blog := id(t, r, "shop"), id(t, r, "auth"), id(t, r, "blog")
	site := saveGroup(t, r, Group{Name: "網站", Members: []Member{{auth, map[string]int{"web": 1}}, {shop, map[string]int{"web": 2}}}})
	join(t, r, "blog", site.ID)
	if got := r.GroupOf(blog); got != "" {
		t.Errorf("不在群組裡的專案不能選，得到 %q", got)
	}
	join(t, r, "shop", site.ID)
	join(t, r, "auth", site.ID)
	if got := r.GroupOf(shop); got != site.ID {
		t.Errorf("得到 %q", got)
	}
	if got := r.Lean(auth); !slices.Equal(got, []string{shop}) {
		t.Errorf("shop 會把 auth 一起開起來，得到 %v", got)
	}
	join(t, r, "shop", "")
	if got := r.Lean(auth); len(got) != 0 {
		t.Errorf("群組沒有啟動，也沒有人選，得到 %v", got)
	}
	r.SetOpen(site.ID, true)
	if got := r.Lean(auth); !slices.Equal(got, []string{shop}) {
		t.Errorf("從群組啟動的也可能會用到，得到 %v", got)
	}
	r.SetOpen(site.ID, false)
	join(t, r, "shop", site.ID)

	site.Members = site.Members[:1]
	saveGroup(t, r, site)
	if got := r.GroupOf(shop); got != "" {
		t.Errorf("移出群組之後不能還選著，得到 %q", got)
	}
	set(t, r)
	if err := r.Forget(auth); err != nil {
		t.Fatal(err)
	}
	if n := len(r.State().Groups); n != 0 {
		t.Errorf("專案都移除了，群組也要拿掉，還有 %d 個", n)
	}

	site = saveGroup(t, r, Group{Name: "網站", Members: []Member{{shop, map[string]int{"web": 1}}, {blog, map[string]int{"web": 1}}}})
	join(t, r, "shop", site.ID)
	if err := r.DropGroup(site.ID); err != nil {
		t.Fatal(err)
	}
	if len(r.State().Groups) != 0 || r.GroupOf(shop) != "" || len(r.State().Projects) != 3 {
		t.Error("刪除群組時只刪分組，選著的專案改成只啟動自己")
	}
	if r.DropGroup(site.ID) == nil {
		t.Error("已經刪掉的要說找不到")
	}
}

// 0.26.1 以前沒有群組，只有「一起啟動的專案」。
func TestWithBecomesGroups(t *testing.T) {
	r := four(t)
	shop, auth, blog, admin := id(t, r, "shop"), id(t, r, "auth"), id(t, r, "blog"), id(t, r, "admin")
	for i := range r.data.Projects {
		p := &r.data.Projects[i]
		p.With = map[string][]string{shop: {auth}, blog: {admin}, admin: {blog, "nope"}}[p.ID]
	}
	r.data.Groups = nil
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(r.file)
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(old, []byte(strings.Replace(string(text), `"groups": null,`, "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, turn := range []string{"第一次", "再打開一次"} {
		r, err := Open(old)
		if err != nil {
			t.Fatal(err)
		}
		list := r.State().Groups
		if len(list) != 2 || list[0].Name != "shop" || list[1].Name != "blog" {
			t.Fatalf("%s：要有 shop 和 blog 兩個群組，互相勾選的只有一個，得到 %+v", turn, list)
		}
		for _, p := range []string{shop, auth} {
			if r.StepOf(list[0].ID, p, "web") != 1 {
				t.Errorf("%s：原本是一起開，都要在第 1 步", turn)
			}
		}
		if r.GroupOf(shop) != list[0].ID || r.GroupOf(auth) != "" || r.GroupOf(blog) != list[1].ID || r.GroupOf(admin) != list[1].ID {
			t.Errorf("%s：勾過的才會帶起整個群組", turn)
		}
		if got := r.Together(shop); !slices.Equal(got, []string{auth}) {
			t.Errorf("%s：一起開的專案要跟以前一樣，得到 %v", turn, got)
		}
		join(t, r, "shop", "") // 存一次
		join(t, r, "shop", list[0].ID)
	}
	if text, err := os.ReadFile(old); err != nil || !strings.Contains(string(text), `"with": [
        "`+auth+`"`) {
		t.Errorf("舊的設定要留著，換回舊版才讀得到：%s %v", text, err)
	}
}

func TestGroupSettings(t *testing.T) {
	r := open(t)
	if s := r.State().Settings; s.Reopen || s.StartWait != "2m" || s.CopySize != "100MB" || s.BuildWait != "30m" || s.LookDepth != 2 || s.SearchFrom != 8 {
		t.Errorf("預設值是 %+v", s)
	}
	for field, change := range map[string]func(*Settings){
		"host.startWait":  func(s *Settings) { s.StartWait = "5s" },
		"host.copySize":   func(s *Settings) { s.CopySize = "20GB" },
		"host.buildWait":  func(s *Settings) { s.BuildWait = "5s" },
		"host.lookDepth":  func(s *Settings) { s.LookDepth = 11 },
		"host.searchFrom": func(s *Settings) { s.SearchFrom = -1 },
	} {
		s := DefaultSettings()
		change(&s)
		var ps config.Problems
		if err := r.SaveSettings(s); !errors.As(err, &ps) || ps[0].Field != field {
			t.Errorf("%s 要檢查範圍，得到 %v", field, err)
		}
	}
	file := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(file, []byte(`{"schema":1,"settings":{"startWait":"久一點","copySize":"很大","buildWait":"1s","lookDepth":99,"searchFrom":-3},"projects":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if s := r.State().Settings; s.StartWait != "2m" || s.CopySize != "100MB" || s.BuildWait != "30m" || s.LookDepth != 2 || s.SearchFrom != 8 {
		t.Errorf("檔案寫錯時換回預設值，得到 %+v", s)
	}
}
