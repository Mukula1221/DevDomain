package host

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
)

// 填表單時一直問，問了不會存，也不會每次都執行 compose。
func TestCheckStack(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "compose.yaml")
	put(t, file, `{"name":"shop","services":{"db":{"image":"postgres:18"}}}`)
	k, _, _ := docked(t, nil, root, crate{Name: "shop-old", Project: "shop-stack", File: "/other/compose.yaml", State: "running"})
	s := registry.Stack{Name: "shop-stack", Engine: "docker", File: file}
	k.until("看到 container", 10*time.Second, func() bool { return k.crate("shop-old").Name != "" })
	if err := k.ask("POST", "check/stack", s, nil); err == nil || !strings.Contains(err.Error(), "名稱已使用") {
		t.Errorf("名稱重複得到 %v", err)
	}
	s.Name = "Shop Two"
	if err := k.ask("POST", "check/stack", s, nil); err == nil || !strings.Contains(err.Error(), "小寫英文") {
		t.Errorf("格式錯誤得到 %v", err)
	}
	s.Name = "shop-two"
	if err := k.ask("POST", "check/stack", s, nil); err != nil {
		t.Errorf("沒有問題的得到 %v", err)
	}
	if err := k.ask("POST", "check/group", registry.Group{Name: ""}, nil); err == nil {
		t.Error("沒有名稱的群組要說")
	}
	if err := k.ask("POST", "check/nothing", nil, nil); err == nil {
		t.Error("不認得的要說")
	}
	var got view.Crates
	if err := k.ask("GET", "containers", nil, &got); err != nil || len(got.Stacks) != 0 {
		t.Errorf("不能存進去，得到 %+v %v", got.Stacks, err)
	}
}

// 說明存在 DevDomain，container 重新建立也還在。用量問得到就列。
func TestNoteAndUsage(t *testing.T) {
	k, change, _ := docked(t, nil, t.TempDir(), crate{Name: "shop-db", State: "running"}, crate{Name: "shop-old", State: "exited"})
	n := registry.Note{Need: registry.Need{Engine: "docker", Name: "shop-db"}, Note: "訂單資料"}
	k.until("看到 container", 10*time.Second, func() bool { return k.crate("shop-db").Name != "" })
	if err := k.ask("PUT", "container/note", n, nil); err != nil || len(k.state().Notes) != 1 || k.state().Notes[0].Note != "訂單資料" {
		t.Errorf("得到 %+v %v", k.state().Notes, err)
	}
	n.Note = strings.Repeat("字", 101)
	if err := k.ask("PUT", "container/note", n, nil); err == nil || !strings.Contains(err.Error(), "最多 100 個字") {
		t.Errorf("太長得到 %v", err)
	}
	change(func(all map[string]*crate) { delete(all, "shop-db") })
	k.until("刪掉了", 10*time.Second, func() bool { return k.crate("shop-db").Name == "" })
	if len(k.state().Notes) != 1 {
		t.Error("container 刪掉之後說明要留著")
	}
	change(func(all map[string]*crate) { all["shop-db"] = &crate{Name: "shop-db", State: "running"} })
	var used struct {
		Usages []struct {
			Name   string
			Memory int64
		}
	}
	if err := k.ask("GET", "containers/usage", nil, &used); err != nil || len(used.Usages) != 1 || used.Usages[0].Name != "shop-db" || used.Usages[0].Memory != 40870000 {
		t.Errorf("得到 %+v %v", used, err)
	}
}
