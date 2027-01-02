package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"devdomain/internal/edge"
	"devdomain/internal/host/control"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/testkit/freeport"
)

// 測試程式留下的，資料夾刪掉之後連續兩次都不見才拿掉。git 收過的切換分支就會回來，要留著。
func TestSweep(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(root, "shop")
	put(t, filepath.Join(main, "web", "package.json"), "{}")
	put(t, filepath.Join(main, "admin", "main.go"), "package main\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "first"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com"}, args...)...)
		cmd.Dir = main
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	put(t, filepath.Join(main, "out", "try-2", "keep.txt"), "x")
	o := control.Options{Dir: t.TempDir(), Version: "0.0.0", Port: freeport.Pick(t), HTTPSPort: httpsPort, UIPort: 8900, Listen: []string{"127.0.0.1"}}
	r, err := registry.Open(o.Path("projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := registry.DefaultSettings()
	s.RememberAfter = "0s"
	if err := r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	g := gate.New(r, httpsPort)
	defer g.Close()
	a := newAgent(t.Context(), o, r, g)
	defer a.runner.Close()
	if err := a.openEdge(); err != nil {
		t.Fatal(err)
	}
	defer a.edge.Close()
	link := func(servers ...string) {
		t.Helper()
		all := []edge.Linked{}
		for _, s := range servers {
			all = append(all, edge.Linked{Project: r.State().Projects[0].ID, Server: s})
		}
		if err := a.edge.Apply(edge.Plan{Linked: all}); err != nil {
			t.Fatal(err)
		}
	}
	var up []registry.Running
	for i, server := range []string{"web", "admin", "out/try-1", "out/try-2", "out/try-3"} {
		up = append(up, registry.Running{Port: 51000 + i, Place: project.Place{Main: main, Root: main, Server: server}})
	}
	if err := r.Set(up, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Set(nil, nil); err != nil {
		t.Fatal(err)
	}
	left := func() (out []string) {
		for _, s := range r.State().Projects[0].Servers {
			out = append(out, s.Path)
		}
		slices.Sort(out)
		return out
	}
	if err := os.RemoveAll(filepath.Join(main, "admin")); err != nil {
		t.Fatal(err)
	}
	a.sweep(a.sweep(nil))
	if got := left(); len(got) != 5 {
		t.Fatalf("還不知道有哪些網域時都不能拿掉，剩下 %v", got)
	}
	link("out/try-3")
	last := a.sweep(nil)
	if got := left(); len(got) != 5 {
		t.Errorf("第一次還不能拿掉，剩下 %v", got)
	}
	last = a.sweep(last)
	if got := left(); !slices.Equal(got, []string{"admin", "out/try-2", "out/try-3", "web"}) {
		t.Errorf("有網域指到的要留著，剩下 %v", got)
	}
	link()
	last = a.sweep(a.sweep(last))
	if got := left(); !slices.Equal(got, []string{"admin", "out/try-2", "web"}) {
		t.Errorf("網域刪掉之後就不用留了，剩下 %v", got)
	}
	if len(last) != 1 || len(a.sweep(last)) != 1 || len(left()) != 3 {
		t.Errorf("git 收過的要一直留著，記得 %v，剩下 %v", last, left())
	}
}
