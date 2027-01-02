package filter

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/lang"
)

// network 是模擬瀏覽器和伺服器中間的網路。
type network struct {
	delay, jitter time.Duration
	fail, status  int
	paths         paths
	down, up      *pace // 不限速度是 nil
}

func newNetwork(o config.Options) *network {
	if !o.Network {
		return nil
	}
	return &network{
		delay: length(o.NetworkDelay), jitter: length(o.NetworkJitter), fail: o.NetworkFail, status: o.NetworkFailStatus,
		paths: newPaths(o.NetworkPaths), down: newPace(o.NetworkDownload), up: newPace(o.NetworkUpload),
	}
}

func (n *network) wait() time.Duration {
	d := n.delay
	if n.jitter > 0 {
		d += rand.N(2*n.jitter+1) - n.jitter
	}
	return max(0, d)
}

// travel 是請求走到伺服器之前：等一段時間，運氣不好就到不了。回傳 false 代表已經回答了。
// raw 是沒有在記的那一個，斷線時瀏覽器什麼都收不到，不能記成有回應。
func (f *Filter) travel(w, raw http.ResponseWriter, r *http.Request, t *trip) bool {
	n := t.network
	if n == nil {
		return true
	}
	wait, failed := n.wait(), rand.IntN(100) < n.fail
	f.note(t, func(x *record) { x.network = &NetworkUse{Delay: millis(wait), Failed: failed} })
	if sleep(r.Context(), wait) != nil {
		return false
	}
	switch {
	case !failed:
		return true
	case n.status == 0:
		f.note(t, func(x *record) { x.broken = Dropped })
		raw.Header().Set(caddy.DropHeader, "1")
		raw.WriteHeader(http.StatusBadGateway)
	default:
		drain(r, t)
		f.answer(w, r, t, control.ByNetwork, n.status, lang.T("模擬網路失敗"))
	}
	return false
}

// pace 讓經過的資料不超過某個速度。整個網域共用一個，跟真的網路一樣，同時下載兩個就各分一半。
type pace struct {
	rate float64 // 每秒幾個 byte

	mu   sync.Mutex
	free time.Time // 什麼時候才輪得到下一段
}

func newPace(speed string) *pace {
	if n := size(speed); n > 0 {
		return &pace{rate: float64(n)}
	}
	return nil
}

// piece 是一次送多少。太大的話會一頓一頓的。
func (p *pace) piece() int { return min(32<<10, max(256, int(p.rate/20))) }

// pass 等到這一段送得完。
func (p *pace) pass(ctx context.Context, n int) error {
	p.mu.Lock()
	if now := time.Now(); p.free.Before(now) {
		p.free = now
	}
	p.free = p.free.Add(time.Duration(float64(n) / p.rate * float64(time.Second)))
	wait := time.Until(p.free)
	p.mu.Unlock()
	if wait < time.Millisecond { // 太短的睡不準，累積起來再等
		return ctx.Err()
	}
	return sleep(ctx, wait)
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// slowReader 慢慢讀，讓送的那一邊也慢下來。
type slowReader struct {
	io.ReadCloser
	ctx  context.Context
	pace *pace
}

func (s *slowReader) Read(p []byte) (int, error) {
	n, err := s.ReadCloser.Read(p[:min(len(p), s.pace.piece())])
	if n > 0 {
		if gone := s.pace.pass(s.ctx, n); gone != nil {
			return n, gone
		}
	}
	return n, err
}

// slowWriter 慢慢往瀏覽器送。
type slowWriter struct {
	http.ResponseWriter
	ctx  context.Context
	pace *pace
}

func (s *slowWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *slowWriter) Write(p []byte) (done int, err error) {
	for done < len(p) {
		next := p[done:min(len(p), done+s.pace.piece())]
		if err := s.pace.pass(s.ctx, len(next)); err != nil {
			return done, err
		}
		n, err := s.ResponseWriter.Write(next)
		if done += n; err != nil {
			return done, err
		}
		if err := http.NewResponseController(s.ResponseWriter).Flush(); err != nil {
			return done, err
		}
	}
	return done, nil
}

// slowWire 是升級之後的連線，兩個方向各有各的速度。
type slowWire struct {
	wire
	ctx      context.Context
	down, up *pace
}

func (s *slowWire) Read(p []byte) (int, error) {
	n, err := s.wire.Read(p)
	return n, s.pass(s.down, n, err)
}

func (s *slowWire) Write(p []byte) (int, error) {
	n, err := s.wire.Write(p)
	return n, s.pass(s.up, n, err)
}

func (s *slowWire) pass(p *pace, n int, err error) error {
	if p == nil || n == 0 {
		return err
	}
	if gone := p.pass(s.ctx, n); gone != nil {
		return gone
	}
	return err
}
