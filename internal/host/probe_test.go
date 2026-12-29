package host

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// raw 開一個 port，每條連線都交給 talk。
func raw(t *testing.T, talk func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); talk(c) }()
		}
	}()
	return l.Addr().String()
}

func TestProbe(t *testing.T) {
	var asked atomic.Int32
	app := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) })
	web, safe := httptest.NewUnstartedServer(app), httptest.NewUnstartedServer(app)
	for _, s := range []*httptest.Server{web, safe} {
		s.Config.DisableGeneralOptionsHandler = true // Go 平常會自己回答 OPTIONS *，Node 不會
	}
	web.Start()
	safe.StartTLS()
	defer web.Close()
	defer safe.Close()
	picky := raw(t, func(c net.Conn) { // 看不懂就直接斷線的 server
		if line, _ := bufio.NewReader(c).ReadString('\n'); strings.HasSuffix(line, " HTTP/1.1\r\n") {
			fmt.Fprint(c, "HTTP/1.1 204 No Content\r\n\r\n")
		}
	})
	database := raw(t, func(c net.Conn) { // 先打招呼，再等對方登入
		fmt.Fprint(c, "\x4a\x00\x00\x00\x0a8.4.0\x00\x08\x00\x00\x00")
		io.Copy(io.Discard, c)
	})
	mute := raw(t, func(net.Conn) {})
	busy := raw(t, func(c net.Conn) { <-t.Context().Done() })
	for addr, want := range map[string]answer{
		web.Listener.Addr().String(): plain, safe.Listener.Addr().String(): secure, picky: plain, database: notHTTP, mute: closed, busy: silent, "127.0.0.1:1": silent,
	} {
		if got := probe(t.Context(), []string{addr}); got != want {
			t.Errorf("%s 得到 %v，要的是 %v", addr, got, want)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("只是要確認是不是網站，不能打到專案的程式，結果打了 %d 次", n)
	}
}
