package edge

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

// 一筆轉送現在怎樣。
const (
	Listening = "listening"
	Paused    = "paused"
	Busy      = "busy"   // port 被佔住了，對方放掉就會自己接上
	Broken    = "broken" // 要使用者處理才會好
)

// Status 是一筆轉送的現況。
type Status struct {
	State   string   `json:"state"`
	Why     string   `json:"why"` // 沒有開著的原因
	Conns   int      `json:"conns"`
	Targets []Target `json:"targets"`
	SSH     *Tunnel  `json:"ssh"` // 沒有透過 SSH 是 null

	why *lang.Text
}

// Target 是一個目標的現況。
type Target struct {
	Address string `json:"address"`
	State   string `json:"state"` // ok、refused、timeout、unresolved、failed。空白是還不知道
	Why     string `json:"why"`
	Conns   int    `json:"conns"`

	why *lang.Text
}

// Detail 是點進一筆轉送看到的。
type Detail struct {
	Status
	Since    time.Time `json:"since"` // 下面的數字從什麼時候開始算
	Total    int64     `json:"total"`
	Sent     int64     `json:"sent"`     // 來源送出去的
	Received int64     `json:"received"` // 目標送回來的
	Recent   []Conn    `json:"recent"`   // 還連著的和新的在前面
}

// Conn 是一條連線，或 UDP 的一段來回。
type Conn struct {
	ID       int64     `json:"id"`
	From     string    `json:"from"`
	To       string    `json:"to"` // 沒有接到任何一個目標是空白
	At       time.Time `json:"at"`
	Millis   int64     `json:"millis"`
	Sent     int64     `json:"sent"`
	Received int64     `json:"received"`
	Open     bool      `json:"open"`
	End      string    `json:"end"` // 為什麼結束
	Bad      bool      `json:"bad"` // 不是正常結束

	end *lang.Text
}

func (s Status) said(c lang.Code) Status {
	s.Why = s.why.In(c)
	s.Targets = slices.Clone(s.Targets)
	for i, t := range s.Targets {
		s.Targets[i].Why = t.why.In(c)
	}
	if s.SSH != nil {
		s.SSH = &Tunnel{State: s.SSH.State, Why: s.SSH.why.In(c), why: s.SSH.why}
	}
	return s
}

// Said 是換成某一種語言的。
func (d Detail) Said(c lang.Code) any {
	d.Status = d.Status.said(c)
	d.Recent = slices.Clone(d.Recent)
	for i, x := range d.Recent {
		d.Recent[i].End = x.end.In(c)
	}
	return d
}

// setup 是整理好的設定，做好之後不會再改。換設定時整個換掉，已經接上的連線繼續用舊的。
type setup struct {
	config.Forward
	dial, idle, retry, delay, grace time.Duration

	allow   []netip.Prefix
	recent  int
	accept  *tls.Config // 收 TLS 用的，不收是 nil
	expires time.Time   // accept 的憑證什麼時候過期
	broken  *lang.Text  // 不能開的原因：設定讀不懂，或憑證還沒好
}

func newSetup(f config.Forward, p Plan) *setup {
	s := &setup{Forward: f, recent: p.Recent, grace: p.grace()}
	o := f.Options
	for _, x := range []struct {
		text string
		into *time.Duration
	}{{o.DialTimeout, &s.dial}, {o.RetryAfter, &s.retry}, {o.IdleTimeout, &s.idle}, {o.Delay, &s.delay}} {
		if x.text == "" {
			continue
		}
		d, err := config.ParseDuration(x.text)
		if err != nil {
			s.broken = lang.Wrap(err)
		}
		*x.into = d
	}
	for _, raw := range o.Allow {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			s.broken = lang.Wrap(err)
		}
		s.allow = append(s.allow, p)
	}
	s.secure(p.Certs)
	return s
}

func (s *setup) allows(ip netip.Addr) bool {
	return len(s.allow) == 0 || slices.ContainsFunc(s.allow, func(p netip.Prefix) bool { return p.Contains(ip) })
}

type forward struct {
	edge   *Edge
	now    atomic.Pointer[setup]
	looked atomic.Int64 // 最後一次有人在看的時間

	sent, received atomic.Int64

	opening sync.Mutex // 一次只有一個人開 port。一起開的話，慢的那一個會以為被別的程式佔用

	mu       sync.Mutex
	at       place
	doors    []io.Closer
	busy     bool
	why      *lang.Text // 沒有開起來的原因
	gone     bool       // 刪掉了，或正在關閉
	round    context.Context
	hang     context.CancelCauseFunc // 請這一輪的連線都結束，原因會寫在記錄裡
	targets  []*target
	tunnel   *tunnel
	live     map[*link]struct{}
	finished []*link // 新的在後面
	count    int64
	since    time.Time
}

func newForward(e *Edge) *forward {
	f := &forward{edge: e, live: map[*link]struct{}{}, since: time.Now()}
	f.round, f.hang = context.WithCancelCause(context.Background())
	return f
}

// change 換成新的設定。port 不用換的話，不會中斷。
func (f *forward) change(s *setup) {
	if s.Options.SSH != "" && f.edge.o.SSH == nil {
		s.broken = lang.T("目前的啟動方式不支援 SSH")
	}
	f.now.Store(s)
	f.mu.Lock()
	f.targets = keepTargets(f.targets, s.Targets)
	f.mu.Unlock()
	f.dig(s)
	if s.Paused { // 要在放掉 port 之前，UDP 才會記得真正的原因
		f.hangUp(lang.T("轉送已暫停"))
	}
	if s.Paused || s.broken != nil || f.place() != (place{s.Protocol, s.Port}) {
		f.shut()
		return
	}
	go f.check(untried) // 剛加進來和剛恢復的，畫面才說得出連不連得到
}

// dig 照現在的設定開或關 SSH。沒有改到的話不用重連。
func (f *forward) dig(s *setup) {
	f.mu.Lock()
	defer f.mu.Unlock()
	needed := s != nil && s.Options.SSH != "" && !s.Paused && s.broken == nil
	if needed && f.tunnel.same(s) {
		return
	}
	if f.tunnel != nil {
		f.tunnel.retire()
		f.tunnel = nil
	}
	if needed {
		f.tunnel = f.edge.openTunnel(s, func() { f.check(0) })
	}
}

func (f *forward) via() *tunnel {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tunnel
}

func (f *forward) place() place {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

// end 之後不會再開。要先記下來再放掉 port，不然定時檢查的可能剛好又開起來。
func (f *forward) end(why *lang.Text) {
	f.mu.Lock()
	f.gone = true
	f.mu.Unlock()
	f.hangUp(why)
	f.shut()
	f.dig(nil)
}

// shut 放掉 port。已經接上的連線不受影響。
func (f *forward) shut() {
	f.mu.Lock()
	defer f.mu.Unlock()
	closeAll(f.doors)
	f.doors, f.at, f.why, f.busy = nil, place{}, nil, false
}

// hangUp 請全部的連線結束，不會等。
func (f *forward) hangUp(why *lang.Text) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hang(why)
	f.round, f.hang = context.WithCancelCause(context.Background())
}

// closed 是該開著、但是還沒有開。要先拿到鎖。
func (f *forward) closed(s *setup) bool {
	return !s.Paused && s.broken == nil && !f.gone && len(f.doors) == 0 && f.now.Load() == s
}

// listen 把 port 開起來。已經開著，或不用開的話什麼都不做。
func (f *forward) listen() {
	f.opening.Lock()
	defer f.opening.Unlock()
	s := f.now.Load()
	f.mu.Lock()
	closed := f.closed(s)
	f.mu.Unlock()
	if !closed {
		return
	}
	open := f.edge.tcp(f.serve)
	if s.Protocol == config.UDP {
		open = f.openUDP
	}
	doors, why, busy := f.edge.claim(place{s.Protocol, s.Port}, open)
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed(s) { // 開的時候已經換了設定，或別人開好了
		closeAll(doors)
		return
	}
	f.why, f.busy = why, busy
	if doors != nil {
		f.doors, f.at = doors, place{s.Protocol, s.Port}
		go f.check(0)
	}
}

func (f *forward) serve(c *net.TCPConn) {
	defer c.Close()
	s := f.now.Load()
	l := f.begin(s, c.RemoteAddr().(*net.TCPAddr).AddrPort())
	if l == nil {
		return
	}
	why, bad := f.carry(l, s, c)
	f.finish(s, l, why, bad)
}

// carry 接上目標，把資料送到結束為止。回傳為什麼結束。
func (f *forward) carry(l *link, s *setup, c *net.TCPConn) (why *lang.Text, bad bool) {
	from, err := s.welcome(l.round, c)
	if err != nil {
		return l.why(err), true
	}
	defer from.Close()
	to, err := f.connect(l, s, l.source, c.LocalAddr().(*net.TCPAddr).AddrPort())
	if err != nil {
		return l.why(err), true
	}
	defer to.Close()
	return newFlow(l, s, from, to).run()
}

// link 是一條連線，或 UDP 的一段來回。
type link struct {
	id     int64
	source netip.AddrPort
	at     time.Time
	round  context.Context // 結束時代表要收尾了，原因在 context.Cause

	sent, received atomic.Int64
	last           atomic.Int64 // 最後一次有動靜

	// 下面的要先拿到 forward 的鎖
	target *target
	ended  time.Time
	end    *lang.Text
	bad    bool
}

// why 是還沒接上就結束的原因。正在收尾的話，不是連線本身有問題。
func (l *link) why(err error) *lang.Text {
	if l.round.Err() != nil {
		err = context.Cause(l.round)
	}
	return lang.Wrap(err)
}

func (l *link) touch() { l.last.Store(time.Now().UnixNano()) }

// quiet 是多久沒有動靜了。
func (l *link) quiet() time.Duration { return time.Since(time.Unix(0, l.last.Load())) }

func (l *link) conn() Conn {
	c := Conn{ID: l.id, From: l.source.String(), At: l.at, Sent: l.sent.Load(), Received: l.received.Load(), Open: l.ended.IsZero(), End: l.end.String(), Bad: l.bad, end: l.end}
	until := l.ended
	if c.Open {
		until = time.Now()
	}
	c.Millis = until.Sub(l.at).Milliseconds()
	if l.target != nil {
		c.To = l.target.address
	}
	return c
}

// refuses 是不收這個來源的原因，可以收是 nil。
func (f *forward) refuses(s *setup, from netip.AddrPort) *lang.Text {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refusal(s, from.Addr().Unmap().WithZone(""))
}

func (f *forward) refusal(s *setup, from netip.Addr) *lang.Text {
	switch {
	case !s.allows(from):
		return lang.T("來源不在允許清單中")
	case s.Options.MaxConns > 0 && len(f.live) >= s.Options.MaxConns:
		return lang.T("已達連線數上限")
	}
	return nil
}

// begin 記下一條新的連線。不收的話回傳 nil，原因會留在記錄裡。
func (f *forward) begin(s *setup, from netip.AddrPort) *link {
	from = netip.AddrPortFrom(from.Addr().Unmap().WithZone(""), from.Port())
	l := &link{source: from, at: time.Now()}
	l.touch()
	f.mu.Lock()
	defer f.mu.Unlock()
	if s.Paused || f.gone { // 剛好在暫停的時候連進來
		return nil
	}
	f.count++
	l.id, l.round = f.count, f.round
	if l.end = f.refusal(s, from.Addr()); l.end != nil {
		l.bad = true
		f.keep(s, l)
		return nil
	}
	f.live[l] = struct{}{}
	return l
}

func (f *forward) finish(s *setup, l *link, why *lang.Text, bad bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.live, l)
	if l.target != nil {
		l.target.conns--
	}
	l.end, l.bad = why, bad
	f.sent.Add(l.sent.Load())
	f.received.Add(l.received.Load())
	f.keep(s, l)
}

// keep 把結束的連線留在記錄裡。
func (f *forward) keep(s *setup, l *link) {
	l.ended = time.Now()
	f.finished = append(f.finished, l)
	if extra := len(f.finished) - s.recent; extra > 0 {
		f.finished = slices.Delete(f.finished, 0, extra)
	}
}

func (f *forward) status() Status {
	s := f.now.Load()
	f.looked.Store(time.Now().UnixNano())
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.summary(s)
}

func (f *forward) summary(s *setup) Status {
	out := Status{State: Broken, why: f.why, Conns: len(f.live), Targets: make([]Target, len(f.targets))}
	switch {
	case s.Paused:
		out.State = Paused
	case s.broken != nil:
		out.why = s.broken
	case s.accept != nil && time.Now().After(s.expires):
		out.why = lang.T("憑證已過期")
	case len(f.doors) > 0:
		out.State = Listening
	case f.busy:
		out.State = Busy
	}
	out.Why = out.why.String()
	if f.tunnel != nil {
		out.SSH = f.tunnel.status()
	}
	for i, t := range f.targets {
		out.Targets[i] = Target{Address: t.address, State: t.state, Why: t.why.String(), Conns: t.conns, why: t.why}
	}
	return out
}

func (f *forward) detail() Detail {
	s := f.now.Load()
	f.looked.Store(time.Now().UnixNano())
	f.mu.Lock()
	defer f.mu.Unlock()
	d := Detail{Status: f.summary(s), Since: f.since, Total: f.count, Sent: f.sent.Load(), Received: f.received.Load(), Recent: []Conn{}}
	for l := range f.live {
		d.Sent, d.Received = d.Sent+l.sent.Load(), d.Received+l.received.Load()
		d.Recent = append(d.Recent, l.conn())
	}
	slices.SortFunc(d.Recent, func(a, b Conn) int { return int(b.ID - a.ID) })
	for _, l := range slices.Backward(f.finished) {
		d.Recent = append(d.Recent, l.conn())
	}
	d.Recent = d.Recent[:min(len(d.Recent), s.recent)]
	return d
}
