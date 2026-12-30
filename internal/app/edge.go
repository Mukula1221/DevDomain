package app

import (
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"devdomain/internal/edge"
	"devdomain/internal/engine"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// serveEdge 在沒有 devdomain-host 時，由管理程式自己轉送和收信。close 要在結束前呼叫。
// 指令是另外一支程式，所以開一個 socket 給它用，說話的方式跟 devdomain-host 一樣。
func serveEdge(e *engine.Engine) (close func(), err error) {
	// 目標寫 localhost 時，是使用者的電腦，不是 container
	hosts := func() []string {
		addr, _ := e.HostAddress(engineSettings(e))
		return []string{addr}
	}
	// 開在全部的位址，-p 開放的 port 才接得到
	running, err := edge.New(edge.Options{Dir: filepath.Join(e.DataDir, "devdomain", "edge"), Hosts: hosts})
	if err != nil {
		return nil, err
	}
	if err := os.Remove(e.EdgeSocket()); err != nil && !errors.Is(err, fs.ErrNotExist) { // 上次沒有正常結束留下來的
		return nil, err
	}
	l, err := net.Listen("unix", e.EdgeSocket())
	if err != nil {
		return nil, lang.T("轉送和收信功能無法啟動：{why}", err)
	}
	speaks := func(r *http.Request) lang.Code {
		if c := lang.Code(r.Header.Get(control.LangHeader)); lang.Valid(c) {
			return c
		}
		return e.Speaks()
	}
	server := &http.Server{Handler: http.StripPrefix(strings.TrimSuffix(control.Path, "/"), running.Handler(speaks)), ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(l)
	return func() {
		server.Close()
		running.Close()
	}, nil
}
