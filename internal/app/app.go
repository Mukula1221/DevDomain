// Package app 把整個服務跑起來。有介面的版本和 cmd 版的差別都在這裡。
package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"

	"devdomain/internal/api"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/hostaddr"
	"devdomain/internal/supervisor"
	"devdomain/internal/versions"
)

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func portFrom(name string, fallback int) (int, error) {
	n, err := strconv.Atoi(env(name, strconv.Itoa(fallback)))
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("%s=%s 不是正確的 port", name, os.Getenv(name))
	}
	return n, nil
}

// OptionsFromEnv 讀 container 的環境變數。服務和指令看到的是同一組。
func OptionsFromEnv() (engine.Options, error) {
	o := engine.Options{
		DataDir:      env("DEVDOMAIN_DATA", "/data"),
		RunDir:       env("DEVDOMAIN_RUN", "/run/devdomain"),
		PagesDir:     env("DEVDOMAIN_PAGES", "/opt/devdomain/pages"),
		SitesDir:     env("DEVDOMAIN_SITES", "/srv"),
		SeedCaddy:    env("DEVDOMAIN_CADDY", "/opt/devdomain/caddy"),
		HostOverride: os.Getenv("DEVDOMAIN_HOST"),
		HostToken:    os.Getenv("DEVDOMAIN_HOST_TOKEN"),
		HostOS:       os.Getenv("DEVDOMAIN_HOST_OS"),
	}
	switch mode := env("DEVDOMAIN_MODE", "ui"); mode {
	case "ui":
		o.UI = true
	case "cmd":
	default:
		return o, fmt.Errorf("DEVDOMAIN_MODE=%s 不對，只能填 ui 或 cmd", mode)
	}
	var err error
	if o.HTTPPort, err = portFrom("DEVDOMAIN_HTTP_PORT", 80); err != nil {
		return o, err
	}
	if o.HTTPSPort, err = portFrom("DEVDOMAIN_HTTPS_PORT", 443); err != nil {
		return o, err
	}
	if o.UIPort, err = portFrom("DEVDOMAIN_UI_PORT", 8900); err != nil {
		return o, err
	}
	if o.HostPort, err = portFrom("DEVDOMAIN_HOST_PORT", 8901); err != nil {
		return o, err
	}
	wait := env("DEVDOMAIN_MCP_WAIT", "90s")
	if o.MCPWait, err = config.ParseDuration(wait); err != nil || o.MCPWait < time.Second || o.MCPWait > time.Hour {
		return o, fmt.Errorf("DEVDOMAIN_MCP_WAIT=%s 不對，要在 1s 到 1h 之間，例如 90s", wait)
	}
	text := env("DEVDOMAIN_MCP_MAX_TEXT", "20000")
	if o.MCPMaxText, err = strconv.Atoi(text); err != nil || o.MCPMaxText < 1000 || o.MCPMaxText > 200_000 {
		return o, fmt.Errorf("DEVDOMAIN_MCP_MAX_TEXT=%s 不對，要在 1000 到 200000 之間，例如 20000", text)
	}
	o.Source, err = versions.GitHub(os.Getenv("DEVDOMAIN_PROXY"))
	return o, err
}

func logf(format string, args ...any) { fmt.Fprintf(os.Stderr, "devdomain: "+format+"\n", args...) }

// detect 找出連回使用者電腦的位址並記住。沒找到時回傳 false。
func detect(ctx context.Context, e *engine.Engine, port int, token string) (addr string, changed, ok bool, err error) {
	addr, ok = hostaddr.Detect(ctx, hostaddr.Candidates, port, token)
	if !ok {
		return "", false, false, nil
	}
	changed, err = e.RememberHost(addr)
	return addr, changed, true, err
}

func engineSettings(e *engine.Engine) config.Settings {
	c, err := e.Store.Load()
	if err != nil {
		return config.DefaultSettings()
	}
	return c.Settings
}

// needsDetect 使用者自己指定位址時就不用偵測。
func needsDetect(e *engine.Engine) bool {
	return e.HostOverride == "" && engineSettings(e).HostAddress == ""
}

// ServeUI 是有介面的版本：管理程式常駐，看守 Caddy，並提供管理畫面。
func ServeUI(o engine.Options, version string, ui fs.FS) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	e, err := engine.Open(o)
	if err != nil {
		return err
	}
	sup := supervisor.New(e, os.Stderr)
	token := rand.Text()
	server := &api.Server{Engine: e, Supervisor: sup, Version: version, Token: token, UI: ui}
	server.Detect = func(ctx context.Context) error {
		_, changed, ok, err := detect(ctx, e, o.UIPort, token)
		switch {
		case err != nil:
			return err
		case !ok:
			return errors.New("偵測不到本機位址，可以到設定自己填")
		case changed:
			return e.Reapply(ctx)
		}
		return nil
	}

	listener, err := net.Listen("tcp", ":"+strconv.Itoa(o.UIPort))
	if err != nil {
		return fmt.Errorf("管理畫面開不起來：%w", err)
	}
	httpServer := &http.Server{Handler: server.Handler(), ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- httpServer.Serve(listener) }()
	logf("管理畫面在 http://localhost:%d", o.UIPort)

	caddyDone := make(chan struct{})
	go func() { sup.Run(ctx); close(caddyDone) }()
	go detectAtStart(ctx, e, sup, server, token)
	go checkUpdates(ctx, e)

	select {
	case <-ctx.Done():
	case err = <-failed:
		stop()
	}
	<-caddyDone
	shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	httpServer.Shutdown(shutdown)
	return err
}

// detectAtStart 在啟動後試幾次。container 對外的 port 要過一下才會通。
func detectAtStart(ctx context.Context, e *engine.Engine, sup *supervisor.Supervisor, server *api.Server, token string) {
	if !needsDetect(e) {
		return
	}
	for range 20 {
		addr, changed, ok, err := detect(ctx, e, e.UIPort, token)
		if err != nil {
			logf("記不住本機位址：%v", err)
			return
		}
		if ok {
			logf("本機位址是 %s", addr)
			if changed && sup.WaitRunning(ctx) == nil {
				if err := e.Reapply(ctx); err != nil {
					logf("換成新的本機位址時出錯：%v", err)
				}
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	logf("偵測不到本機位址，先用 %s", hostaddr.Fallback)
}

func checkUpdates(ctx context.Context, e *engine.Engine) {
	for {
		c, err := e.Store.Load()
		hours := c.Settings.UpdateCheckHours
		if err == nil && hours > 0 && time.Since(e.Versions.Status().CheckedAt) > time.Duration(hours)*time.Hour {
			if _, err := e.Versions.Check(ctx); err != nil && ctx.Err() == nil {
				logf("查不到 Caddy 新版：%v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

// ServeCmd 是 cmd 版：準備好之後直接換成 Caddy 執行，管理程式不留在記憶體裡。
func ServeCmd(o engine.Options) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	e, err := engine.Open(o)
	if err != nil {
		return err
	}
	if _, version := e.Versions.Active(); version == "" {
		logf("第一次啟動，正在準備最新穩定版的 Caddy")
	}
	if err := e.Versions.EnsureFirst(ctx, nil); err != nil {
		return err
	}
	if needsDetect(e) {
		if addr, ok := detectBeforeCaddy(ctx, e); ok {
			logf("本機位址是 %s", addr)
		} else {
			addr, _ := e.HostAddress(engineSettings(e))
			logf("這次偵測不到本機位址，用 %s", addr)
		}
	}
	reverted, err := e.Versions.BeforeExec()
	if err != nil {
		return err
	}
	bin, version := e.Versions.Active()
	if reverted {
		logf("新版 Caddy 一直起不來，已經換回 %s", version)
	}
	if err := e.PrepareCaddyfile(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	logf("cmd 版啟動，Caddy %s", version)
	args := []string{"caddy", "run", "--config", e.CaddyfilePath(), "--adapter", "caddyfile"}
	return fmt.Errorf("換成 Caddy 執行失敗：%w", syscall.Exec(bin, args, slices.Clone(e.CaddyEnv())))
}

// detectBeforeCaddy 趁 Caddy 還沒佔用 port，先借用 http 的 port 來偵測。
func detectBeforeCaddy(ctx context.Context, e *engine.Engine) (string, bool) {
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(e.HTTPPort))
	if err != nil {
		return "", false
	}
	token := rand.Text()
	srv := &http.Server{Handler: hostaddr.PingHandler(token), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(listener)
	defer srv.Close()

	tries := 8
	if _, known := e.HostAddress(engineSettings(e)); known {
		tries = 2 // 之前偵測過，確認一下就好，不要拖慢啟動
	}
	for range tries {
		if addr, _, ok, err := detect(ctx, e, e.HTTPPort, token); ok && err == nil {
			return addr, true
		}
		select {
		case <-ctx.Done():
			return "", false
		case <-time.After(500 * time.Millisecond):
		}
	}
	return "", false
}
