// Package testkit 讓測試可以跑起一套完整的服務，用的是真的 Caddy。只給測試使用。
package testkit

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/caddy/supervisor"
	"devdomain/internal/engine"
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
		DataDir: t.TempDir(), RunDir: t.TempDir(), PagesDir: "/pages", SitesDir: t.TempDir(), InstallDir: "../../scripts", SeedCaddy: "/usr/local/bin/caddy",
		HTTPPort: freeport.Pick(t), HTTPSPort: freeport.Pick(t), UIPort: freeport.Pick(t), UI: true, HostOverride: "127.0.0.1",
		Source:   caddy.Source{HTTP: srv.Client(), LatestURL: srv.URL + "/latest", DownloadURL: srv.URL + "/download", Arch: "amd64"},
		Releases: release.Source{HTTP: srv.Client(), Base: srv.URL + "/releases"}, Version: "0.1.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Start 啟動 Caddy，等到可以用才回來。測試結束時會自動停掉。
func Start(t *testing.T, e *engine.Engine) (s *supervisor.Supervisor, stop func()) {
	t.Helper()
	log := &buffer{}
	s = supervisor.New(e.Caddy, e.PrepareCaddyfile, log)
	s.Note = e.Note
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
