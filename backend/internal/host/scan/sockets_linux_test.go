package scan

import (
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"testing"
)

func listen(t testing.TB) (*net.TCPListener, netip.AddrPort) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l.(*net.TCPListener), l.Addr().(*net.TCPAddr).AddrPort()
}

func has(t *testing.T, want Socket) bool {
	t.Helper()
	all, err := Sockets()
	if err != nil {
		t.Fatal(err)
	}
	return slices.Contains(all, want)
}

// 記住上次的結果之後，新開的、關掉的、換了程式的都要馬上看得出來。
func TestSocketsAreFresh(t *testing.T) {
	me := os.Getpid()
	first, a := listen(t)
	if !has(t, Socket{me, a}) {
		t.Fatal("看不到自己開的 port")
	}
	_, b := listen(t)
	if !has(t, Socket{me, b}) || !has(t, Socket{me, a}) {
		t.Error("新開的 port 要馬上看得到")
	}
	// 把 port 交給別的程式，自己關掉
	f, err := first.File()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sleep", "30")
	cmd.ExtraFiles = []*os.File{f}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	first.Close()
	owners.at = owners.at.Add(-lookAgain) // 自己沒有結束，要等下一次重看才會發現
	if !has(t, Socket{cmd.Process.Pid, a}) || has(t, Socket{me, a}) {
		t.Error("換了程式要看得出來")
	}
	cmd.Process.Kill()
	cmd.Wait()
	if has(t, Socket{cmd.Process.Pid, a}) {
		t.Error("程式結束了，port 還在")
	}
}

func BenchmarkSockets(b *testing.B) {
	for range 10 {
		listen(b)
	}
	b.Run("記住", func(b *testing.B) {
		for b.Loop() {
			if _, err := Sockets(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("每次都看", func(b *testing.B) {
		for b.Loop() {
			owners.of = nil
			if _, err := Sockets(); err != nil {
				b.Fatal(err)
			}
		}
	})
}
