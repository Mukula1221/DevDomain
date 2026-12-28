// Package testkit 讓測試可以跑起一套完整的服務，用的是真的 Caddy。只給測試使用。
package testkit

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"devdomain/internal/engine"
	"devdomain/internal/supervisor"
	"devdomain/internal/versions"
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

// FreePort 挑一個沒有人用的 port。不用系統給的：那個範圍連出去的連線也會用，等 Caddy 要開時可能已經被別的測試搶走。
func FreePort(t *testing.T) int {
	t.Helper()
	for range 50 {
		port := 10000 + rand.IntN(20000)
		if l, err := net.Listen("tcp", fmt.Sprintf(":%d", port)); err == nil {
			l.Close()
			return port
		}
	}
	t.Fatal("找不到空的 port")
	return 0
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
		DataDir: t.TempDir(), RunDir: t.TempDir(), PagesDir: "/pages", SitesDir: t.TempDir(), SeedCaddy: "/usr/local/bin/caddy",
		HTTPPort: FreePort(t), HTTPSPort: FreePort(t), UIPort: FreePort(t), UI: true, HostOverride: "127.0.0.1",
		Source: versions.Source{HTTP: srv.Client(), LatestURL: srv.URL + "/latest", DownloadURL: srv.URL + "/download", Arch: "amd64"},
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
	s = supervisor.New(e, log)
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
