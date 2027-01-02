package edge

import (
	"context"
	"crypto/tls"
	"errors"
	"hash/fnv"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/hostaddr"
	"devdomain/lang"
)

// failed 是連得到，但是加密或憑證有問題。其他的狀態跟網域的目標用同一組。
const failed = "failed"

// target 是一個目標。要先拿到 forward 的鎖。
type target struct {
	address string
	config.Target

	state string
	why   *lang.Text
	tried time.Time // 最後一次連的時間
	conns int
	owed  int // 輪流時還欠幾次，照比重分用的
}

// keepTargets 還在的目標留著原本的狀態，不用重新檢查。
func keepTargets(old []*target, addresses []string) []*target {
	out := make([]*target, 0, len(addresses))
	for _, address := range addresses {
		if i := slices.IndexFunc(old, func(t *target) bool { return t.address == address }); i >= 0 {
			out = append(out, old[i])
			continue
		}
		t, err := config.ParseEndpoint(address)
		one := &target{address: address, Target: t}
		if err != nil {
			one.state, one.why = failed, lang.Wrap(err)
		}
		out = append(out, one)
	}
	return out
}

// down 是剛剛連不到，先試別的。
func (t *target) down(retry time.Duration) bool {
	return t.state != "" && t.state != hostaddr.Reachable && time.Since(t.tried) < retry
}

// active 是沒有停用的目標。要先拿到 forward 的鎖。
func (f *forward) active(s *setup) []*target {
	return slices.DeleteFunc(slices.Clone(f.targets), func(t *target) bool { return s.Share(t.address).Off })
}

// turn 是這次輪到第幾個。跟 nginx 一樣平均錯開：比重 3 和 1 是 a a b a，不是 a a a b。
func turn(s *setup, list []*target) int {
	next, all := 0, 0
	for i, t := range list {
		weight := s.Share(t.address).Weight
		t.owed += weight
		if all += weight; t.owed > list[next].owed {
			next = i
		}
	}
	list[next].owed -= all
	return next
}

// choose 排出要依序試的目標。剛剛連不到的排到最後，全部都連不到時還是會試一次。
func (f *forward) choose(s *setup, from netip.Addr) []*target {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := f.active(s)
	if len(list) == 0 {
		return nil
	}
	first := 0
	switch s.Options.Balance {
	case "round_robin":
		first = turn(s, list)
	case "random":
		rand.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
	case "least_conn":
		slices.SortStableFunc(list, func(a, b *target) int { return a.conns - b.conns })
	case "ip_hash":
		sum := fnv.New32a()
		sum.Write(from.AsSlice())
		first = int(sum.Sum32() % uint32(len(list)))
	}
	list = slices.Concat(list[first:], list[:first])
	rank := func(t *target) int {
		if t.down(s.retry) {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b *target) int { return rank(a) - rank(b) })
	return list
}

// connect 接上一個目標。都連不到時，回傳最後一個的原因。
func (f *forward) connect(l *link, s *setup, from, local netip.AddrPort) (half, error) {
	var last error = lang.T("沒有目標")
	for _, t := range f.choose(s, from.Addr()) {
		c, err := f.dial(l.round, s, t, from, local)
		if l.round.Err() != nil { // 正在暫停，不是目標的問題
			if err == nil {
				c.Close()
			}
			return nil, l.round.Err()
		}
		var tunnel errTunnel
		if errors.As(err, &tunnel) { // 每個目標都走同一條 SSH，不用再試別的
			return nil, tunnel.Text
		}
		why := f.mark(t, err)
		if err == nil {
			f.mu.Lock()
			l.target = t
			t.conns++
			f.mu.Unlock()
			return c, nil
		}
		last = why
	}
	return nil, last
}

// mark 記下目標連不連得到，回傳連不到的原因。
func (f *forward) mark(t *target, err error) *lang.Text {
	state, why := hostaddr.Reachable, (*lang.Text)(nil)
	if err != nil {
		state, why = explain(t.Target, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.state, t.why, t.tried = state, why, time.Now()
	return why
}

// explain 說明為什麼連不到目標。
func explain(t config.Target, err error) (state string, why *lang.Text) {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var slow net.Error
	var said *lang.Text
	switch {
	case errors.As(err, &said):
		return failed, said
	case errors.As(err, &dns) && !dns.IsTimeout:
		return hostaddr.Unresolved, lang.T("找不到主機{host}", t.Host)
	case errors.As(err, &cert):
		return failed, lang.T("{host}的憑證不被這台電腦信任", t.Host)
	case errors.Is(err, connectionRefused):
		return hostaddr.Refused, lang.T("{targets}沒有回應", t)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded), errors.As(err, &slow) && slow.Timeout():
		return hostaddr.Timeout, lang.T("{targets}沒有回應", t)
	}
	return failed, lang.T("無法連線到{host}：{why}", t, bare(err))
}

// dial 連到目標，加密和開頭要說的話都處理好。
func (f *forward) dial(ctx context.Context, s *setup, t *target, from, local netip.AddrPort) (half, error) {
	ctx, cancel := context.WithTimeout(ctx, s.dial)
	defer cancel()
	c, err := f.reach(ctx, t)
	if err != nil {
		return nil, err
	}
	out, err := s.prepare(ctx, c, t.Target, from, local)
	if err != nil {
		c.Close()
		return nil, err
	}
	return out, nil
}

// reach 建立到目標的 TCP 連線。
func (f *forward) reach(ctx context.Context, t *target) (half, error) {
	if via := f.via(); via != nil {
		return via.dial(ctx, t.address)
	}
	hosts := []string{t.Host}
	if t.Local {
		hosts = f.edge.o.Hosts()
	}
	var d net.Dialer
	var last error
	for _, host := range hosts {
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(t.Port)))
		if err == nil {
			return c.(*net.TCPConn), nil
		}
		last = err
	}
	return nil, last
}

// check 試連每個目標，讓畫面說得出連不連得到。剛試過不到 fresh 的不用再試。
// 不能一直試：MySQL 會把連上又馬上斷線的電腦擋掉。
func (f *forward) check(fresh time.Duration) {
	s := f.now.Load()
	if s.Paused || s.broken != nil || s.Protocol != config.TCP {
		return
	}
	via := f.via()
	if via != nil && via.status().State != Connected { // 接上之後會再檢查一次
		return
	}
	f.mu.Lock()
	list := slices.DeleteFunc(f.active(s), func(t *target) bool { return !t.tried.IsZero() && time.Since(t.tried) < fresh })
	for _, t := range list {
		t.tried = time.Now() // 同時有人來問時，不要重複試
	}
	f.mu.Unlock()
	self := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(s.Port))
	var wait sync.WaitGroup
	for _, t := range list {
		wait.Go(func() {
			c, err := f.dial(f.edge.ctx, s, t, self, self)
			if err == nil {
				defer c.Close()
			}
			if f.edge.ctx.Err() != nil {
				return
			}
			var tunnel errTunnel
			if errors.As(err, &tunnel) { // 剛好斷線了，接上之後會再檢查
				return
			}
			if err == nil && via != nil && s.Options.TargetTLS == config.TLSOff && refusedThere(c) {
				err = lang.T("{host}無法連線到{targets}", s.Options.SSH, t.Target)
			}
			f.mark(t, err)
		})
	}
	wait.Wait()
}

const (
	lookedLately = 30 * time.Second
	recheckEvery = 10 * time.Second
	untried      = 1<<63 - 1 // 只試還沒試過的
)

// recheck 有人在看的時候，再試一次連不到的目標。連得到的不試，平常的連線就看得出來。
func (f *forward) recheck() {
	if time.Since(time.Unix(0, f.looked.Load())) > lookedLately {
		return
	}
	s := f.now.Load()
	f.mu.Lock()
	bad := slices.ContainsFunc(f.active(s), func(t *target) bool {
		return t.state != "" && t.state != hostaddr.Reachable && time.Since(t.tried) >= recheckEvery
	})
	f.mu.Unlock()
	if bad {
		go f.check(recheckEvery)
	}
}
