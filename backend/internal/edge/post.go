package edge

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge/mailbox"
	"devdomain/internal/edge/smtp"
	"devdomain/lang"
)

// Mail 是怎麼收信。
type Mail struct {
	On      bool   `json:"on"`
	Port    int    `json:"port"`
	Keep    int    `json:"keep"`
	MaxSize string `json:"maxSize"`
	TLS     bool   `json:"tls"` // 告訴寄信的程式可以加密
	Notify  bool   `json:"notify"`
}

// MailState 是收信的現況。State 跟轉送的一樣，沒有打開是 paused。
type MailState struct {
	State  string `json:"state"`
	Why    string `json:"why"`
	Unread int    `json:"unread"`
	Total  int    `json:"total"`

	why *lang.Text
}

// gatherFor 是收到信之後等多久才通知。這段時間又收到的合成一則。
const gatherFor = time.Second

// post 是收信的 port，收到的放進 box。
type post struct {
	edge   *Edge
	box    *mailbox.Box
	broken *lang.Text // 放信的資料夾打不開

	opening sync.Mutex // 跟 forward 的一樣

	mu    sync.Mutex
	want  Mail
	size  int64
	tls   *tls.Config
	doors []io.Closer
	at    place
	why   *lang.Text // 沒有開起來的原因
	busy  bool
	lost  *lang.Text // 上一封信存不進去的原因
	gone  bool
	round context.Context
	hang  context.CancelFunc
	fresh []mailbox.Letter // 還沒通知的
}

func newPost(e *Edge) *post {
	p := &post{edge: e}
	p.round, p.hang = context.WithCancel(context.Background())
	var err error
	if p.box, err = mailbox.Open(filepath.Join(e.o.Dir, "mail")); err != nil {
		p.broken = lang.T("無法開啟信件資料夾：{why}", bare(err))
	}
	return p
}

// change 換成新的設定。port 不用換的話，正在寄的不會中斷。
func (p *post) change(m Mail, certs map[string]Cert) {
	size, err := config.ParseSize(m.MaxSize)
	p.mu.Lock()
	defer p.mu.Unlock()
	if !m.On || m.Port != p.want.Port {
		p.why, p.busy = nil, false
	}
	p.want, p.size, p.tls = m, size, nil
	if err != nil { // 存設定的時候檢查過了，這裡只會是檔案被改過
		p.want.On = false
	}
	if m.TLS {
		p.tls, _, _ = certs[""].server() // 憑證還沒準備好的話先不加密，好了會再送一次設定
	}
	if !p.want.On {
		p.hang()
		p.round, p.hang = context.WithCancel(context.Background())
	}
	if p.at != (place{}) && (!p.want.On || p.at.port != m.Port) {
		p.shut()
	}
	if p.box != nil && p.want.On {
		p.lost = notStored(p.box.Trim(m.Keep))
	}
}

// shut 放掉 port。要先拿到鎖。
func (p *post) shut() {
	closeAll(p.doors)
	p.doors, p.at = nil, place{}
}

func (p *post) end() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gone = true
	p.hang()
	p.shut()
}

func (p *post) place() place {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.at
}

// closed 是該開著、但是還沒有開。要先拿到鎖。
func (p *post) closed(port int) bool {
	return p.want.On && p.box != nil && !p.gone && p.at == place{} && p.want.Port == port
}

func (p *post) listen() {
	p.opening.Lock()
	defer p.opening.Unlock()
	p.mu.Lock()
	port := p.want.Port
	closed := p.closed(port)
	p.mu.Unlock()
	if !closed {
		return
	}
	at := place{config.TCP, port}
	doors, why, busy := p.edge.claim(at, p.edge.tcp(p.serve))
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed(port) {
		closeAll(doors)
		return
	}
	if p.why, p.busy = why, busy; doors != nil {
		p.doors, p.at = doors, at
	}
}

func (p *post) serve(c *net.TCPConn) {
	p.mu.Lock()
	round, keep := p.round, p.want.Keep
	s := smtp.Settings{Name: "localhost", MaxSize: p.size, TLS: p.tls}
	on := p.want.On && !p.gone
	p.mu.Unlock()
	if !on { // 剛好在停止的時候連進來
		c.Close()
		return
	}
	s.Deliver = func(from string, to []string, body io.Reader) (string, error) {
		l, err := p.box.Add(from, to, body, keep)
		p.stored(l, err)
		return strconv.Itoa(l.ID), err
	}
	smtp.Talk(round, c, s)
}

func notStored(err error) *lang.Text {
	if err == nil {
		return nil
	}
	return lang.T("無法儲存信件：{why}", bare(err))
}

// stored 記下有沒有存好，要通知的就通知。
func (p *post) stored(l mailbox.Letter, err error) {
	var cut net.Error
	if errors.Is(err, smtp.ErrTooBig) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &cut) {
		return // 對方的問題，已經告訴對方了
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lost = notStored(err)
	if err != nil || !p.want.Notify || p.edge.o.Arrived == nil {
		return
	}
	if p.fresh = append(p.fresh, l); len(p.fresh) == 1 {
		time.AfterFunc(p.edge.o.gather, p.tell)
	}
}

func (p *post) tell() {
	p.mu.Lock()
	list, gone := p.fresh, p.gone
	p.fresh = nil
	p.mu.Unlock()
	if !gone {
		p.edge.o.Arrived(list)
	}
}

func (p *post) state() MailState {
	s := MailState{State: Broken}
	if p.box != nil {
		s.Unread, s.Total = p.box.Count()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch s.why = p.why; {
	case p.broken != nil:
		s.why = p.broken
	case !p.want.On:
		s.State = Paused
	case p.at != place{}:
		s.State, s.why = Listening, p.lost
	case p.busy:
		s.State = Busy
	}
	s.Why = s.why.String()
	return s
}

func (s MailState) said(c lang.Code) MailState {
	s.Why = s.why.In(c)
	return s
}
