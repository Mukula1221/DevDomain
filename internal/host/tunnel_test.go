package host

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/scan"
	"devdomain/internal/testkit/freeport"
)

// 管理程式替每個目標開的 socket，從這裡接到伺服器。只開在 ::1 的也要連得到。
func TestTunnel(t *testing.T) {
	k := serve(t, t.TempDir())
	c := control.Local(k.o)
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("這台電腦沒有 IPv6")
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "你好 ", r.URL.Path) }))
	s.Listener.Close()
	s.Listener = l
	s.Start()
	defer s.Close()
	port := l.Addr().(*net.TCPAddr).Port

	conn, err := c.Tunnel(t.Context(), port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	in := bufio.NewReader(conn)
	for _, path := range []string{"/a", "/b"} { // 同一條連線可以一直用
		fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: shop.localhost\r\n\r\n", path)
		res, err := http.ReadResponse(in, nil)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(res.Body); string(b) != "你好 "+path {
			t.Errorf("得到 %q", b)
		}
	}

	if _, err := c.Tunnel(t.Context(), freeport.Pick(t)); err == nil || errors.Is(err, control.ErrDown) {
		t.Errorf("伺服器沒開，不是 devdomain-host 沒開，得到 %v", err)
	}
	c.Token = "wrong"
	if _, err := c.Tunnel(t.Context(), port); err == nil {
		t.Error("沒有 token 的不能借 devdomain-host 連到任何 port")
	}
	c.Address = "127.0.0.1:" + strconv.Itoa(freeport.Pick(t))
	if _, err := c.Tunnel(t.Context(), port); !errors.Is(err, control.ErrDown) {
		t.Errorf("連不到 devdomain-host 時要分得出來，得到 %v", err)
	}
}

func TestListening(t *testing.T) {
	k := serve(t, t.TempDir())
	c := control.Local(k.o)
	a, b := freeport.Pick(t), freeport.Pick(t)
	if got, err := c.Listening(t.Context(), []int{a, b}, nil); err != nil || len(got) != 0 {
		t.Fatalf("都還沒開，得到 %v %v", got, err)
	}
	ask := func(before []int) chan []int {
		out := make(chan []int, 1)
		go func() { got, _ := c.Listening(t.Context(), []int{a, b}, before); out <- got }()
		return out
	}
	waiting := ask([]int{})
	select {
	case got := <-waiting:
		t.Fatalf("沒有變化就不用回答，得到 %v", got)
	case <-time.After(1500 * time.Millisecond):
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(a))
	if err != nil {
		t.Fatal(err)
	}
	// 測試的伺服器跟 devdomain-host 是同一個程式，不會算進去，所以另外開一個
	l.Close()
	server := launchOn(t, a)
	select {
	case got := <-waiting:
		if !slices.Equal(got, []int{a}) {
			t.Errorf("得到 %v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("伺服器開了，要馬上回答")
	}
	waiting = ask([]int{a})
	server.kill()
	select {
	case got := <-waiting:
		if len(got) != 0 {
			t.Errorf("停掉了，得到 %v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("伺服器停了，要馬上回答")
	}

	server = launchOn(t, b)
	defer server.kill()
	if got, err := c.Listening(t.Context(), []int{a, b}, nil); err != nil || !slices.Equal(got, []int{b}) {
		t.Errorf("剛開起來的，第一次問就要看得到，得到 %v %v", got, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := c.Listening(ctx, []int{a}, []int{}); err == nil {
		t.Error("對方不等了就要結束")
	}
}

func TestListeningKeepsTheNewest(t *testing.T) {
	at := time.Now()
	seen := func(port uint16) []scan.Socket {
		return []scan.Socket{{PID: 1, Addr: netip.AddrPortFrom(netip.IPv6Loopback(), port)}}
	}
	l := listening{}
	l.set(seen(5173), at)
	l.set(seen(5174), at.Add(-time.Second)) // 比較早開始看，比較晚看完
	if open, _ := l.get(); !open[5173] || open[5174] {
		t.Errorf("舊的不能蓋掉新的，得到 %v", open)
	}
	l.set(seen(5174), at.Add(time.Second))
	if open, _ := l.get(); open[5173] || !open[5174] {
		t.Errorf("新的要換上去，得到 %v", open)
	}
}

// launchOn 另外開一個程式，聽指定的 port。
func launchOn(t *testing.T, port int) child {
	t.Helper()
	t.Setenv("PORT", strconv.Itoa(port))
	return launch(t, "given", t.TempDir(), "other")
}
