// Package testkit 讓測試可以跑起一套完整的服務，用的是真的 Caddy。只給測試使用。
package testkit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/caddy/supervisor"
	"devdomain/internal/engine"
	"devdomain/internal/filter"
	"devdomain/internal/release"
	"devdomain/internal/testkit/freeport"
)

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *buffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *buffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// PortOf 是測試用 server 開在哪個 port。
func PortOf(t *testing.T, address string) int {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Open 準備好引擎，還不啟動 Caddy。github 是 nil 時，查新版一律失敗。
func Open(t *testing.T, github http.Handler) *engine.Engine {
	t.Helper()
	if github == nil {
		github = http.NotFoundHandler()
	}
	srv := httptest.NewServer(github)
	t.Cleanup(srv.Close)
	e, err := engine.Open(engine.Options{
		DataDir: t.TempDir(), RunDir: t.TempDir(), PagesDir: "/pages", SitesDir: t.TempDir(), InstallDir: "../../../scripts", SeedCaddy: "/usr/local/bin/caddy",
		HTTPPort: freeport.Pick(t), HTTPSPort: freeport.Pick(t), UIPort: freeport.Pick(t), UI: true, HostOverride: "127.0.0.1",
		Source:   caddy.Source{HTTP: srv.Client(), LatestURL: srv.URL + "/latest", DownloadURL: srv.URL + "/download", Arch: "amd64"},
		Releases: release.Source{HTTP: srv.Client(), Base: srv.URL + "/releases"}, Version: "0.1.0",
		SitesMax: 500, SitesDepth: 3, ReachTTL: 4 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Settled 等到新的設定真的生效。
//
// Caddy 說改好了的時候，舊的 server 可能還開著同一個 port。連到的話，得到的是改之前的結果，或直接斷線。
// 只有 Linux 會同時開兩個，其他系統沒有這個檔案。
func Settled(t *testing.T, ports ...int) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		listening := map[string]int{}
		for _, name := range []string{"tcp", "tcp6"} {
			b, err := os.ReadFile("/proc/net/" + name)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			for line := range strings.Lines(string(b)) {
				if f := strings.Fields(line); len(f) > 3 && f[3] == "0A" { // 0A 是在等連線
					listening[name+f[1]]++
				}
			}
		}
		twice := slices.ContainsFunc(slices.Collect(maps.Keys(listening)), func(at string) bool {
			return listening[at] > 1 && slices.ContainsFunc(ports, func(p int) bool { return strings.HasSuffix(at, fmt.Sprintf(":%04X", p)) })
		})
		if !twice {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("舊的設定一直沒有結束")
		}
	}
}

// Caddyfile 是寫給 Caddy 下次啟動時讀的設定檔。
func Caddyfile(t *testing.T, e *engine.Engine) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.DataDir, "devdomain", "Caddyfile"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Filter 啟動中間層，要在 Start 之前呼叫。測試結束時會自動停掉。
func Filter(t *testing.T, e *engine.Engine) *filter.Filter {
	t.Helper()
	f := filter.New(e)
	l, err := f.Listen()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- f.Serve(l) }()
	t.Cleanup(func() {
		if err := errors.Join(f.Close(), <-done); err != nil {
			t.Error(err)
		}
	})
	return f
}

// Start 啟動 Caddy，等到可以用才回來。測試結束時會自動停掉。
func Start(t *testing.T, e *engine.Engine) (s *supervisor.Supervisor, stop func()) {
	t.Helper()
	log := &buffer{}
	s = supervisor.New(e.Caddy, e.PrepareCaddyfile, log)
	s.Note, e.NextStart = e.Note, s.NextStart
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	stop = sync.OnceFunc(func() { cancel(); <-done })
	t.Cleanup(func() {
		stop()
		if t.Failed() {
			t.Log(log.String())
		}
	})
	WaitRunning(t, s)
	return s, stop
}

func WaitRunning(t *testing.T, s *supervisor.Supervisor) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if err := s.WaitRunning(ctx); err != nil {
		t.Fatalf("%v：%+v", err, s.Status())
	}
}
