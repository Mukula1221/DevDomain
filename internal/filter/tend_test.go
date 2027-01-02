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
	"sync"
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

// 開始和停止記錄時，正在打開的網頁不能因為這樣失敗。
func TestTurningRecordingOffLosesNothing(t *testing.T) {
	w := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	shop := w.add("shop", nil)
	w.tend()
	stop := make(chan struct{})
	var wait sync.WaitGroup
	var asked, wrong atomic.Int64
	var said atomic.Value
	for range 8 {
		c := w.client(true)
		wait.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				res, err := c.Get(w.url("shop", "/"))
				if err != nil { // 換設定時 Caddy 會關掉舊的連線，瀏覽器會自己再連
					continue
				}
				b, _ := io.ReadAll(res.Body)
				res.Body.Close()
				if asked.Add(1); res.StatusCode != http.StatusOK {
					wrong.Add(1)
					said.Store(fmt.Sprint(res.StatusCode, " ", string(b)))
				}
			}
		})
	}
	for range 15 {
		w.watch(shop)
		w.watching(func(all engine.Watching) { clear(all) })
	}
	if text := testkit.Caddyfile(t, w.e); strings.Contains(text, "filter.sock") {
		t.Error("停止之後，新的請求不用再經過中間層")
	}
	eventually(t, "收掉內層", func() bool { return !strings.Contains(testkit.Caddyfile(t, w.e), "inner.sock") })
	time.Sleep(200 * time.Millisecond) // 收掉之後也要正常
	close(stop)
	wait.Wait()
	if wrong.Load() > 0 || asked.Load() < 100 {
		t.Errorf("%d 個請求有 %d 個失敗，例如 %v", asked.Load(), wrong.Load(), said.Load())
	}
}

// 時間到就換回直接接，記下的內容留著。
func TestTendStopsOnTime(t *testing.T) {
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
		t.Error("停了之後還要看得到")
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
	w.watching(func(all engine.Watching) {
		all[engine.ProjectKey("p1")] = engine.Watched{Until: time.Now().Add(time.Hour), Hosts: []string{"cart.localhost", "cart-main.localhost"}}
	})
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
	// 這時候 Caddy 正在換設定，新的連線可能被切斷，第一次打開的網域也可能還簽不到憑證。再試就好
	try := func(domain, path string) string {
		res, err := w.h2.Get(w.url(domain, path))
		if err != nil {
			return ""
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	eventually(t, "換成新的分支的內容", func() bool { return try("mine", "/") == "fix-cart" })
	eventually(t, "記新的分支", func() bool {
		try("cart-fix-cart", "/new")
		return slices.ContainsFunc(w.f.List(), func(x filter.Summary) bool { return x.URI == "/new" && x.Of == "project:p1" })
	})
}

func TestTendKeepsQuietWithoutProjects(t *testing.T) {
	b := newBench(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	b.f.Tend(ctx, 10*time.Millisecond, func(err error) { t.Errorf("沒有事情要做：%v", err) })
}
