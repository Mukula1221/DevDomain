package edge

import (
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/testkit/freeport"
)

// 跟直接連比較，經過轉送會慢多少。執行：go test -run=- -bench=. ./internal/edge

// routes 是要比較的幾種走法，target 是真正的伺服器。
func routes(b *testing.B, target string, protocol string) map[string]string {
	b.Helper()
	e, err := New(Options{Dir: b.TempDir(), Listen: []string{"127.0.0.1"}})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(e.Close)
	f := config.NewForward()
	f.ID, f.Protocol, f.Port, f.Targets, f.Options.MaxConns = "a", protocol, freeport.Pick(b), []string{target}, 0
	if err := e.Apply(Plan{Forwards: []config.Forward{f}, Recent: 50, Grace: "1s"}); err != nil {
		b.Fatal(err)
	}
	return map[string]string{"直接連": target, "經過轉送": netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(f.Port)).String()}
}

// 一條連線一直收資料，例如匯出整張資料表。
func BenchmarkStream(b *testing.B) {
	chunk := make([]byte, 1<<20)
	target := server(b, func(c *net.TCPConn) {
		for {
			if _, err := c.Write(chunk); err != nil {
				return
			}
		}
	})
	for name, at := range routes(b, target, config.TCP) {
		b.Run(name, func(b *testing.B) {
			c, err := net.Dial("tcp", at)
			if err != nil {
				b.Fatal(err)
			}
			defer c.Close()
			buf := make([]byte, 1<<20)
			b.SetBytes(int64(len(buf)))
			for b.Loop() {
				if _, err := io.ReadFull(c, buf); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// 每次都開新的連線，問一句就關掉，例如沒有 connection pool 的程式。
func BenchmarkShort(b *testing.B) {
	for name, at := range routes(b, named(b, "db"), config.TCP) {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if got := ask(b, at, "select 1"); got != "db:select 1" {
					b.Fatalf("得到 %q", got)
				}
			}
		})
	}
}

// 送一個封包，等到回答才送下一個。
func BenchmarkDatagram(b *testing.B) {
	for name, at := range routes(b, udpServer(b, func(_ netip.AddrPort, said []byte) [][]byte { return [][]byte{said} }), config.UDP) {
		b.Run(name, func(b *testing.B) {
			c, err := net.Dial("udp", at)
			if err != nil {
				b.Fatal(err)
			}
			defer c.Close()
			buf, lost := make([]byte, 2048), 0
			for b.Loop() {
				c.Write(buf[:512])
				c.SetReadDeadline(time.Now().Add(time.Second))
				if _, err := c.Read(buf); err != nil {
					lost++
				}
			}
			b.ReportMetric(float64(lost), "lost")
		})
	}
}
