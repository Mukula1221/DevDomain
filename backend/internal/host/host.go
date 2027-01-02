// Package host 是在使用者電腦上跑的 devdomain-host：認出開發 server，讓網域自動偵測。
package host

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
	"devdomain/lang"
)

func logf(source string, args ...any) {
	fmt.Fprintln(os.Stderr, time.Now().Format("01/02 15:04:05 ")+lang.T(source, args...).In(lang.Console()))
}

// Serve 會一直執行到 ctx 結束，或有人從 API 叫它停。
func Serve(ctx context.Context, o control.Options) error {
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return err
	}
	listeners, err := listen(&o)
	if err != nil {
		return err
	}
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	token, err := o.ReadToken(true)
	if err != nil {
		return lang.T("無法讀取 token：{why}", err)
	}
	reg, err := registry.Open(o.Path("projects.json"))
	if err != nil {
		return err
	}
	g := gate.New(reg, o.HTTPSPort, o.Listen...)
	g.Speaks = func(r *http.Request) lang.Code {
		return cmp.Or(o.Chosen(), lang.FromHeader(r.Header.Get("Accept-Language")), o.System)
	}
	a := newAgent(ctx, o, reg, g)
	if err := a.openEdge(); err != nil {
		return err
	}
	defer a.edge.Close()
	defer a.shares.Close()
	defer a.linuxes.close()
	// 開始回應之前就要寫好，不然別人連得到，卻不知道開在哪個 port
	if err := o.WriteInfo(); err != nil {
		return err
	}
	last := a.recall()
	server := &http.Server{Handler: a.handler(token, quit), ReadHeaderTimeout: time.Minute}
	for _, l := range listeners {
		go server.Serve(l)
	}
	logf("devdomain-host {version}開在 port {port}", o.Version, o.Port)
	a.diary.opened(o.Version)
	if scan.Elevated() {
		logf("目前以系統管理員身分執行")
	}
	c := showIcon(ctx, o)
	go c.watch(a.ended, a.upgraded)
	go c.deliver(a.mail)
	go c.welcome(a.restored)
	a.upgrade.Check()
	go a.upgrade.Resume()
	go a.watchBoxes()
	go a.watchStock()
	go a.tidy()
	go a.reopen(last)
	a.run()
	a.shares.Close()
	a.runner.Close() // 這些 server 沒有視窗，留著會找不到地方關
	a.diary.closed()
	c.icon.Close()
	a.edge.Close()
	// 先放掉 port、把連線收乾淨，開發 server 才不會收到斷線錯誤
	g.Close()
	os.Remove(o.InfoFile()) // 要在放掉 port 之前。放掉之後新的可能已經開起來，會刪到它的
	shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if server.Shutdown(shutdown) != nil {
		server.Close()
	}
	logf("已停止")
	return nil
}
