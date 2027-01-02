package registry

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"devdomain/internal/host/project"
)

func TestStrays(t *testing.T) {
	root := t.TempDir()
	shop, tool := filepath.Join(root, "shop"), filepath.Join(root, "tool")
	r := open(t)
	at := func(main, server string, port int) Running {
		if err := os.MkdirAll(filepath.Join(main, filepath.FromSlash(server)), 0o755); err != nil {
			t.Fatal(err)
		}
		return Running{Port: port, Place: project.Place{Main: main, Root: main, Server: server}}
	}
	remove := func(folder string) {
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
	}
	linked := map[string]bool{} // 有網域指到的
	names := func() []string {
		out := []string{}
		for _, s := range r.Strays(func(project, server string) bool { return linked[project+"/"+server] }) {
			out = append(out, filepath.Base(s.Folder)+"/"+s.Server)
		}
		return out
	}
	want := func(what string, all ...string) {
		t.Helper()
		if got := names(); !slices.Equal(got, all) && len(got)+len(all) > 0 {
			t.Errorf("%s：得到 %v，要的是 %v", what, got, all)
		}
	}
	all := []Running{at(shop, "web", 3000), at(shop, "out/try-1", 51000), at(shop, "out/try-2", 52000), at(shop, "out/try-3", 53000), at(shop, "out/try-4", 54000), at(tool, "out/probe", 55000)}
	set(t, r, all...)
	if err := edit(t, r, "shop", func(p *Project) {
		p.Servers[slices.IndexFunc(p.Servers, func(s Server) bool { return s.Path == "out/try-2" })].Command = "run.exe"
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveGroup(Group{Name: "all", Members: []Member{{Project: id(t, r, "shop"), Steps: map[string]int{"web": 1, "out/try-1": 1, "out/try-2": 1, "out/try-3": 2, "out/try-4": 1}}}}); err != nil {
		t.Fatal(err)
	}
	set(t, r, all[4])
	want("資料夾都還在")
	remove(filepath.Join(shop, "out"))
	remove(filepath.Join(tool, "out"))
	want("設定過的、排過順序的、還在執行的都不算", "shop/out/try-1", "tool/out/probe")

	// 有網域指到的要留著，不然網域會變成「專案不在清單中」。專案裡只有這一個時，專案也要留著
	linked[id(t, r, "tool")+"/out/probe"] = true
	want("有網域指到", "shop/out/try-1")
	clear(linked)
	want("網域刪掉之後", "shop/out/try-1", "tool/out/probe")

	// 只剩這一個時，改過設定的專案要留著
	if err := edit(t, r, "tool", func(p *Project) { p.Redirect = !p.Redirect }); err != nil {
		t.Fatal(err)
	}
	want("專案改過設定", "shop/out/try-1")
	remove(shop)
	want("整個專案都不見")
}
