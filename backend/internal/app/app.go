// Package app 把整個服務跑起來。有介面的版本和 cmd 版的差別都在這裡。
package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"devdomain/internal/api"
	"devdomain/internal/caddy"
	"devdomain/internal/caddy/supervisor"
	"devdomain/internal/config"
	"devdomain/internal/engine"
	"devdomain/internal/filter"
	"devdomain/internal/host/control"
	"devdomain/internal/hostaddr"
	"devdomain/internal/lowport"
	"devdomain/internal/relay"
	"devdomain/internal/release"
	"devdomain/lang"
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
		return 0, lang.T("{setting}不是正確的 port", name+"="+os.Getenv(name))
	}
	return n, nil
}

// OptionsFromEnv 讀 container 的環境變數。服務和指令看到的是同一組。version 是 DevDomain 的版本。
func OptionsFromEnv(version string) (engine.Options, error) {
	o := engine.Options{
		Version:      version,
		DataDir:      env("DEVDOMAIN_DATA", "/data"),
		RunDir:       env("DEVDOMAIN_RUN", "/run/devdomain"),
		PagesDir:     env("DEVDOMAIN_PAGES", "/opt/devdomain/pages"),
		SitesDir:     env("DEVDOMAIN_SITES", "/srv"),
		InstallDir:   env("DEVDOMAIN_INSTALL", "/opt/devdomain/install"),
		SeedCaddy:    env("DEVDOMAIN_CADDY", "/opt/devdomain/caddy"),
		HostOverride: os.Getenv("DEVDOMAIN_HOST"),
		HostToken:    os.Getenv("DEVDOMAIN_HOST_TOKEN"),
		HostOS:       os.Getenv("DEVDOMAIN_HOST_OS"),
		Lang:         cmp.Or(lang.FromEnv(), lang.English),
	}
	switch mode := env("DEVDOMAIN_MODE", "ui"); mode {
	case "ui":
		o.UI = true
	case "cmd":
	default:
		return o, lang.T("{setting}不對，只能填 ui 或 cmd", "DEVDOMAIN_MODE="+mode)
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
		return o, lang.T("{setting}不對，要在 1s 到 1h 之間，例如 90s", "DEVDOMAIN_MCP_WAIT="+wait)
	}
	text := env("DEVDOMAIN_MCP_MAX_TEXT", "20000")
	if o.MCPMaxText, err = strconv.Atoi(text); err != nil || o.MCPMaxText < 1000 || o.MCPMaxText > 200_000 {
		return o, lang.T("{setting}不對，要在 1000 到 200000 之間，例如 20000", "DEVDOMAIN_MCP_MAX_TEXT="+text)
	}
	sites := env("DEVDOMAIN_SITES_MAX", "500")
	if o.SitesMax, err = strconv.Atoi(sites); err != nil || o.SitesMax < 10 || o.SitesMax > 10_000 {
		return o, lang.T("{setting}不對，要在 {least} 到 {most} 之間，例如 {example}", "DEVDOMAIN_SITES_MAX="+sites, 10, 10_000, 500)
	}
	depth := env("DEVDOMAIN_SITES_DEPTH", "3")
	if o.SitesDepth, err = strconv.Atoi(depth); err != nil || o.SitesDepth < 1 || o.SitesDepth > 10 {
		return o, lang.T("{setting}不對，要在 {least} 到 {most} 之間，例如 {example}", "DEVDOMAIN_SITES_DEPTH="+depth, 1, 10, 3)
	}
	reach := env("DEVDOMAIN_REACH_TTL", "4s")
	if o.ReachTTL, err = config.ParseDuration(reach); err != nil || o.ReachTTL < time.Second || o.ReachTTL > time.Minute {
		return o, lang.T("{setting}不對，要在 {least} 到 {most} 之間，例如 {example}", "DEVDOMAIN_REACH_TTL="+reach, "1s", "1m", "4s")
	}
	if o.Source, err = caddy.GitHub(os.Getenv("DEVDOMAIN_PROXY")); err != nil {
		return o, err
	}
	o.Releases, err = release.From(os.Getenv("DEVDOMAIN_PROXY"), os.Getenv("DEVDOMAIN_RELEASES"))
	return o, err
}

func logf(source string, args ...any) {
	fmt.Fprintln(os.Stderr, "devdomain: "+lang.T(source, args...).In(lang.Console()))
}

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
	e.Opened(version)
	sup := supervisor.New(e.Caddy, e.PrepareCaddyfile, os.Stderr)
	sup.Note, e.NextStart = e.Note, sup.NextStart
	token := rand.Text()
	middle := filter.New(e)
	server := &api.Server{Engine: e, Supervisor: sup, Filter: middle, Version: version, Token: token, UI: ui}
	server.Detect = func(ctx context.Context) error {
		_, changed, ok, err := detect(ctx, e, o.UIPort, token)
		switch {
		case err != nil:
			return err
		case !ok:
			return lang.T("無法偵測本機位址，請在設定中填寫")
		case changed:
			return e.Reapply(ctx)
		}
		return nil
	}

	listener, err := net.Listen("tcp", ":"+strconv.Itoa(o.UIPort))
	if err != nil {
		return lang.T("管理畫面無法啟動：{why}", err)
	}
	socket, err := middle.Listen()
	if err != nil {
		return lang.T("請求檢查功能無法啟動：{why}", err)
	}
	defer middle.Close()
	httpServer := &http.Server{Handler: server.Handler(), ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 2)
	go func() { failed <- httpServer.Serve(listener) }()
	go func() { failed <- middle.Serve(socket) }()
	logf("管理畫面在 http://localhost:{port}", o.UIPort)

	if o.HostToken != "" {
		startRelay(ctx, e)
	}
	caddyDone := make(chan struct{})
	go func() { sup.Run(ctx); close(caddyDone) }()
	go detectAtStart(ctx, e, sup, server, token)
	go checkUpdates(ctx, e)
	go e.WatchTargets(ctx)
	go e.WatchDisks(ctx)
	go e.RunAlerts(ctx, func(err error) { logf("讀不到事件，不能通知：{why}", err) })
	if o.HostToken == "" {
		closeEdge, err := serveEdge(e)
		if err != nil {
			return err
		}
		defer closeEdge()
	}
	go e.KeepEdge(ctx, func(why error) { logf("轉送和收信的設定送不過去：{why}", why) })
	go middle.Tend(ctx, 2*time.Second, func(err error) { logf("改不了要記哪些網域：{why}", err) })
	counted := make(chan struct{})
	go func() {
		e.Stats.Run(ctx, func(err error) { logf("統計出錯：{why}", err) })
		close(counted)
	}()

	select {
	case <-ctx.Done():
	case err = <-failed:
		stop()
	}
	<-caddyDone
	<-counted
	e.Closed()
	shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	httpServer.Shutdown(shutdown)
	return err
}

// startRelay 替好幾個目標的網域開 socket。先開好，Caddy 起來之後才連得到。
func startRelay(ctx context.Context, e *engine.Engine) {
	r := &relay.Relay{
		Dir: e.RelayDir(), File: e.Store.Path(), Load: e.Store.Load,
		Host: func(s config.Settings) *control.Client {
			addr, _ := e.HostAddress(s)
			return &control.Client{Address: net.JoinHostPort(addr, strconv.Itoa(e.HostPort)), Token: e.HostToken, HTTP: http.DefaultClient}
		},
		Direct: func(s config.Settings) string { addr, _ := e.HostAddress(s); return addr },
	}
	e.BeforeApply = r.Prepare
	if c, err := e.Store.Load(); err == nil {
		if err := r.Prepare(ctx, c); err != nil {
			logf("{why}", err)
		}
	}
	go func() {
		if err := r.Run(ctx); err != nil {
			logf("{why}", err)
		}
	}()
}

// detectAtStart 在啟動後試幾次。container 對外的 port 要過一下才會通。
func detectAtStart(ctx context.Context, e *engine.Engine, sup *supervisor.Supervisor, server *api.Server, token string) {
	if !needsDetect(e) {
		return
	}
	for range 20 {
		addr, changed, ok, err := detect(ctx, e, e.UIPort, token)
		if err != nil {
			logf("記不住本機位址：{why}", err)
			return
		}
		if ok {
			logf("本機位址是{address}", addr)
			if changed && sup.WaitRunning(ctx) == nil {
				if err := e.Reapply(ctx); err != nil {
					logf("換成新的本機位址時出錯：{why}", err)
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
	logf("偵測不到本機位址，先用{address}", hostaddr.Fallback)
}

func checkUpdates(ctx context.Context, e *engine.Engine) {
	asked := "" // 請背景程式下載過哪一版。失敗了也不用一直試，按更新的時候會再下載
	for {
		c, err := e.Store.Load()
		every := time.Duration(c.Settings.UpdateCheckHours) * time.Hour
		if err == nil && every > 0 && time.Since(e.Caddy.Versions.Status().CheckedAt) > every {
			if _, err := e.Caddy.Versions.Check(ctx); err != nil && ctx.Err() == nil {
				logf("查不到 Caddy 新版：{why}", err)
			}
		}
		if err == nil && e.Release.Due(every) {
			if _, err := e.Release.Check(ctx); err != nil && ctx.Err() == nil {
				logf("查不到 DevDomain 新版：{why}", err)
			}
		}
		if newer := e.NewRelease(); err == nil && newer != asked && newer != "" && c.Settings.AutoDownload {
			if host := e.Host(c.Settings); host != nil && host.Call(ctx, http.MethodPost, "update", map[string]any{"version": newer, "prepare": true}, nil) == nil {
				asked = newer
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
	if err := lowport.Keep(); err != nil {
		logf("{why}", err) // 平常用不到，開不了 80 和 443 時 Caddy 會說
	}
	if _, version := e.Caddy.Versions.Active(); version == "" {
		logf("第一次啟動，正在準備最新穩定版的 Caddy")
	}
	if err := e.Caddy.Versions.EnsureFirst(ctx, nil); err != nil {
		return err
	}
	if needsDetect(e) {
		if addr, ok := detectBeforeCaddy(ctx, e); ok {
			logf("本機位址是{address}", addr)
		} else {
			addr, _ := e.HostAddress(engineSettings(e))
			logf("這次偵測不到本機位址，用{address}", addr)
		}
	}
	reverted, err := e.Caddy.Versions.BeforeExec()
	if err != nil {
		return err
	}
	_, version := e.Caddy.Versions.Active()
	if reverted {
		logf("新版 Caddy 一直起不來，已經換回{version}", version)
	}
	if err := e.PrepareCaddyfile(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	logf("cmd 版啟動，Caddy {version}", version)
	return lang.T("切換到 Caddy 失敗：{why}", e.Caddy.Exec())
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
