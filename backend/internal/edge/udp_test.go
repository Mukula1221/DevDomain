package edge

import (
	"bytes"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
)

// udpServer 開一個 UDP 伺服器，收到一個就用 answer 決定要送回哪幾個。
func udpServer(t testing.TB, answer func(from netip.AddrPort, b []byte) [][]byte) string {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadBuffer(4 << 20)
	c.SetWriteBuffer(udpBuffer)
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, from, err := c.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			for _, b := range answer(from, bytes.Clone(buf[:n])) {
				c.WriteToUDPAddrPort(b, from)
			}
		}
	}()
	return c.LocalAddr().String()
}

func dialUDP(t testing.TB, addr string) *net.UDPConn {
	t.Helper()
	c, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	roomy(c.(*net.UDPConn))
	return c.(*net.UDPConn)
}

func receive(t testing.TB, c *net.UDPConn) string {
	t.Helper()
	buf := make([]byte, 64<<10)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, err := c.Read(buf)
	if err != nil {
		t.Fatalf("沒有收到回答：%v", err)
	}
	return string(buf[:n])
}

func udp(f *config.Forward) { f.Protocol = config.UDP }

// 每個來源分開算，回答要送回原本的那一個。
func TestUDPKeepsSourcesApart(t *testing.T) {
	k := open(t)
	at := k.add("a", udp, udpServer(t, func(from netip.AddrPort, b []byte) [][]byte {
		return [][]byte{fmt.Appendf(nil, "%d:%s", from.Port(), b), []byte("again")}
	}))
	a, b := dialUDP(t, at), dialUDP(t, at)
	a.Write([]byte("from a"))
	b.Write([]byte("from b"))
	first, second := receive(t, a), receive(t, b)
	portA, textA, _ := strings.Cut(first, ":")
	portB, textB, _ := strings.Cut(second, ":")
	if textA != "from a" || textB != "from b" || portA == portB {
		t.Errorf("得到 %q %q", first, second)
	}
	if receive(t, a) != "again" || receive(t, b) != "again" {
		t.Error("一個問題可以有好幾個回答")
	}
	a.Write([]byte("more"))
	if got := receive(t, a); got != portA+":more" {
		t.Errorf("同一個來源要用同一段，得到 %q", got)
	}
	d := k.detail("a")
	if d.State != Listening || d.Conns != 2 || d.Total != 2 || len(d.Recent) != 2 || !d.Recent[0].Open {
		t.Errorf("得到 %+v", d)
	}
	if d.Sent != int64(len("from afrom bmore")) || d.Targets[0].State != "" {
		t.Errorf("得到 %+v", d)
	}
}

func TestUDPEndsWhenIdle(t *testing.T) {
	k := open(t)
	at := k.add("a", func(f *config.Forward) { udp(f); f.Options.IdleTimeout = "200ms" }, udpServer(t, func(_ netip.AddrPort, b []byte) [][]byte { return [][]byte{b} }))
	c := dialUDP(t, at)
	for range 4 { // 一直有動靜就不能結束
		c.Write([]byte("x"))
		receive(t, c)
		time.Sleep(100 * time.Millisecond)
	}
	if d := k.detail("a"); d.Total != 1 {
		t.Errorf("得到 %+v", d)
	}
	k.until("閒置就結束", func() bool {
		d := k.detail("a")
		return d.Conns == 0 && strings.Contains(d.Recent[0].End, "閒置") && !d.Recent[0].Bad
	})
	c.Write([]byte("y"))
	if got := receive(t, c); got != "y" {
		t.Errorf("結束之後還可以再用，得到 %q", got)
	}
}

func TestUDPBigDatagram(t *testing.T) {
	want := strings.Repeat("0123456789abcdef", 60000/16)
	k := open(t)
	at := k.add("a", udp, udpServer(t, func(_ netip.AddrPort, b []byte) [][]byte { return [][]byte{b} }))
	c := dialUDP(t, at)
	c.Write([]byte(want))
	if got := receive(t, c); got != want {
		t.Errorf("得到 %d bytes，要的是 %d", len(got), len(want))
	}
}

func TestUDPLimits(t *testing.T) {
	echo := udpServer(t, func(_ netip.AddrPort, b []byte) [][]byte { return [][]byte{b} })
	k := open(t)
	at := k.add("a", func(f *config.Forward) { udp(f); f.Options.MaxConns = 1 }, echo)
	a, b := dialUDP(t, at), dialUDP(t, at)
	a.Write([]byte("a"))
	receive(t, a)
	b.Write([]byte("b"))
	b.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if n, err := b.Read(make([]byte, 10)); err == nil {
		t.Errorf("超過上限的不能收，得到 %d", n)
	}
	for range 100 { // 被擋掉的每送一次就記一筆的話，記錄會被洗掉
		b.Write([]byte("b"))
	}
	time.Sleep(50 * time.Millisecond)
	refused := 0
	for _, r := range k.detail("a").Recent {
		if r.Bad {
			refused++
		}
	}
	if refused != 1 {
		t.Errorf("同一個來源只記一次，記了 %d 次", refused)
	}
	slow := k.add("b", func(f *config.Forward) { udp(f); f.Options.Delay = "150ms" }, echo)
	c := dialUDP(t, slow)
	start := time.Now()
	c.Write([]byte("x"))
	receive(t, c)
	if took := time.Since(start); took < 150*time.Millisecond || took > time.Second {
		t.Errorf("等了 %s", took)
	}
}

func TestUDPPauseAndEdit(t *testing.T) {
	name := func(n string) string {
		return udpServer(t, func(_ netip.AddrPort, b []byte) [][]byte { return [][]byte{[]byte(n)} })
	}
	k := open(t)
	at := k.add("a", udp, name("old"))
	c := dialUDP(t, at)
	c.Write([]byte("x"))
	if got := receive(t, c); got != "old" {
		t.Fatalf("得到 %q", got)
	}
	fresh := name("new")
	k.edit("a", func(f *config.Forward) { f.Targets = []string{fresh} })
	c.Write([]byte("x"))
	if got := receive(t, c); got != "old" {
		t.Errorf("還在用的那一段要照舊，得到 %q", got)
	}
	d := dialUDP(t, at)
	d.Write([]byte("x"))
	if got := receive(t, d); got != "new" {
		t.Errorf("得到 %q", got)
	}
	k.edit("a", func(f *config.Forward) { f.Paused = true })
	k.until("都結束", func() bool { return k.detail("a").Conns == 0 })
	port, _ := strconv.Atoi(at[strings.LastIndexByte(at, ':')+1:])
	l, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Errorf("暫停之後要放掉 port：%v", err)
	} else {
		l.Close()
	}
}

// 還沒送出去的回答不用等，不然模擬延遲多久，暫停和關閉就要等多久。
func TestUDPDelayDoesNotHoldUpClosing(t *testing.T) {
	asked := make(chan struct{}, 1)
	k := open(t)
	at := k.add("a", func(f *config.Forward) { udp(f); f.Options.Delay = "30s" }, udpServer(t, func(_ netip.AddrPort, b []byte) [][]byte {
		asked <- struct{}{}
		return [][]byte{b}
	}))
	dialUDP(t, at).Write([]byte("x"))
	<-asked
	k.until("回答在排隊", func() bool { return k.detail("a").Received == 1 })
	start := time.Now()
	k.e.Close()
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("關閉等了 %s", took)
	}
}

func TestUDPBalance(t *testing.T) {
	name := func(n string) string {
		return udpServer(t, func(_ netip.AddrPort, b []byte) [][]byte { return [][]byte{[]byte(n)} })
	}
	k := open(t)
	at := k.add("a", func(f *config.Forward) { udp(f); f.Options.Balance = "round_robin" }, name("a"), name("b"))
	got := ""
	for range 4 {
		c := dialUDP(t, at)
		c.Write([]byte("x"))
		got += receive(t, c)
	}
	if got != "abab" {
		t.Errorf("得到 %q", got)
	}
}
