package filter_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/filter"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/testkit"
)

func eventually(t *testing.T, what string, ready func() bool) {
	t.Helper()
	for range 500 {
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等不到%s", what)
}

// tend 在背景定時檢查，測試結束時停掉。
func (w *world) tend() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		w.f.Tend(ctx, 20*time.Millisecond, func(err error) { w.t.Error(err) })
		close(done)
	}()
	w.t.Cleanup(func() { cancel(); <-done })
}

// 時間到就換回直接接，記下的內容再過同樣的時間才清掉。
func TestTendStopsAndForgets(t *testing.T) {
	w := open(t, http.HandlerFunc(echo))
	shop := w.add("shop", nil)
	w.watch(shop)
	w.send(w.h2, "GET", "shop", "/a", nil)
	w.last("/a")
	if !strings.Contains(testkit.Caddyfile(t, w.e), "filter.sock") {
		t.Error("正在記的要經過中間層")
	}
	past := fmt.Sprintf(`{%q:{"until":%q}}`, engine.SiteKey(shop.ID), time.Now().Add(-time.Second).Format(time.RFC3339Nano)) // 時間到了，Caddyfile 還沒換
	if err := os.WriteFile(w.e.WatchFile(), []byte(past), 0o600); err != nil {
		t.Fatal(err)
	}
	w.tend()
	eventually(t, "換回直接接", func() bool { return !strings.Contains(testkit.Caddyfile(t, w.e), "filter.sock") })
	if len(w.f.List()) != 1 {
		t.Error("剛停的時候還要看得到")
	}
	time.Sleep(200 * time.Millisecond)
	if len(w.f.List()) != 1 {
		t.Error("還沒過一小時")
	}
}

// 專案多了 worktree 就一起記。切換分支之後，快取的是別的分支的內容，要清掉。
func TestTendFollowsProjects(t *testing.T) {
	now := atomic.Pointer[registry.ProjectState]{}
	project := registry.ProjectState{Project: registry.Project{ID: "p1", Name: "cart", Servers: []registry.Server{{Path: "web"}}}, Now: "main", Folders: []registry.Folder{{Key: "main"}}}
	now.Store(&project)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/host/state") {
			json.NewEncoder(w).Encode(view.State{State: registry.State{Projects: []registry.ProjectState{*now.Load()}}})
			return
		}
		fmt.Fprint(w, now.Load().Now)
	}))
	defer host.Close()
	w := open(t, http.HandlerFunc(echo))
	w.e.HostToken, w.e.HostPort = "secret", testkit.PortOf(t, host.URL)
	mine := w.add("mine", func(s *config.Site) {
		s.Type, s.Project, s.Server, s.Options.Cache = config.TypeProject, "p1", "web", true
	})
	err := w.e.Watch(t.Context(), func(all engine.Watching) {
		all[engine.ProjectKey("p1")] = engine.Watched{Until: time.Now().Add(time.Hour), Hosts: []string{"cart.localhost", "cart-main.localhost"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	get := func() string { _, b := w.send(w.h2, "GET", "mine", "/", nil); return string(b) }
	w.tend()
	time.Sleep(100 * time.Millisecond)
	if get(); get() != "main" {
		t.Errorf("得到 %q", get())
	}
	if n, _ := w.f.CacheUsage(mine.ID); n != 1 {
		t.Errorf("要存起來，得到 %d", n)
	}
	next := project
	next.Now, next.Folders = "fix-cart", []registry.Folder{{Key: "main"}, {Key: "fix-cart"}}
	now.Store(&next)
	eventually(t, "換成新的分支的內容", func() bool { return get() == "fix-cart" })
	eventually(t, "記新的分支", func() bool {
		w.send(w.h2, "GET", "cart-fix-cart", "/new", nil)
		return slices.ContainsFunc(w.f.List(), func(x filter.Summary) bool { return x.URI == "/new" && x.Of == "project:p1" })
	})
}

func TestTendKeepsQuietWithoutProjects(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	b.f.Tend(ctx, 10*time.Millisecond, func(err error) { t.Errorf("沒有事情要做：%v", err) })
}
