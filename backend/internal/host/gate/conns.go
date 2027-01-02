package gate

import (
	"net"
	"sync"
	"time"
)

// connSet 記住開著的連線，結束時才關得乾淨。
type connSet struct {
	mu  sync.Mutex
	all map[*tracked]struct{}
}

type tracked struct {
	net.Conn
	set *connSet
}

func (s *connSet) add(c net.Conn) *tracked {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all == nil {
		s.all = map[*tracked]struct{}{}
	}
	t := &tracked{c, s}
	s.all[t] = struct{}{}
	return t
}

func (t *tracked) Close() error {
	t.set.mu.Lock()
	delete(t.set.all, t)
	t.set.mu.Unlock()
	return t.Conn.Close()
}

// CloseWrite 告訴對方「我講完了」，對方可以正常收尾。
func (t *tracked) CloseWrite() error {
	if c, ok := t.Conn.(interface{ CloseWrite() error }); ok {
		return c.CloseWrite()
	}
	return t.Conn.Close()
}

func (s *connSet) list() []*tracked {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*tracked, 0, len(s.all))
	for t := range s.all {
		out = append(out, t)
	}
	return out
}

func (s *connSet) closeAll() {
	for _, t := range s.list() {
		t.Close()
	}
}

// finish 先告訴每個對方要結束了，等對方關好。等不到的才直接關掉。
func (s *connSet) finish(wait time.Duration) {
	for _, t := range s.list() {
		t.CloseWrite()
	}
	for end := time.Now().Add(wait); len(s.list()) > 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	s.closeAll()
}
