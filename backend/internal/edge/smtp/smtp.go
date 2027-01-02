// Package smtp 收下寄信的程式送來的信，照 RFC 5321。只收不寄。
package smtp

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// Settings 是怎麼收信。
type Settings struct {
	Name    string      // 怎麼稱呼自己
	MaxSize int64       // 一封信最多幾個 byte
	TLS     *tls.Config // 沒有的話不能 STARTTLS
	Idle    time.Duration
	// Deliver 收下一封信。body 讀到 io.EOF 才算收完，太大時會讀到 ErrTooBig。id 會告訴對方
	Deliver func(from string, to []string, body io.Reader) (id string, err error)
}

// ErrTooBig 是信超過 MaxSize。
var ErrTooBig = errors.New("message is too big")

const (
	// RFC 5321 說至少要等 5 分鐘
	defaultIdle  = 5 * time.Minute
	longestLine  = 16 << 10 // 登入的那一行最長是 12288
	mostRcpt     = 1000     // 規格說至少要收 100 個
	mostMistakes = 20
	lingers      = 500 * time.Millisecond // 說完再見之後，最多等對方多久
)

type session struct {
	Settings
	ctx context.Context
	c   net.Conn
	r   *bufio.Reader
	w   *bufio.Writer

	secure, greeted, authed bool
	mistakes                int
	loose                   bool // 最後一行只用 LF 換行

	sending bool // 說過 MAIL 了
	from    string
	to      []string
}

// Talk 跟一個寄信的程式說話，到對方離開或 ctx 結束為止。
func Talk(ctx context.Context, c net.Conn, s Settings) {
	s.Idle = cmp.Or(s.Idle, defaultIdle)
	x := &session{Settings: s, ctx: ctx}
	x.use(c)
	defer func() { x.c.Close() }()
	defer context.AfterFunc(ctx, func() { c.SetReadDeadline(time.Now()) })()
	x.reply("220 %s DevDomain ESMTP", s.Name)
	for {
		line, err := x.line()
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			x.wrong("500 Line too long")
			continue
		case err != nil:
			var slow net.Error
			if errors.As(err, &slow) && slow.Timeout() {
				x.reply("421 %s closing connection", s.Name)
				x.farewell()
			}
			return
		}
		if x.mistakes >= mostMistakes {
			x.reply("421 Too many mistakes")
			x.farewell()
			return
		}
		if !x.command(line) {
			x.farewell()
			return
		}
	}
}

// farewell 把最後的回答送完，等對方關掉。還有沒讀的資料就直接關的話，在 Windows 上，已經送出去的回答會一起不見。
func (s *session) farewell() {
	c, ok := s.c.(interface{ CloseWrite() error })
	if s.w.Flush() != nil || !ok || c.CloseWrite() != nil {
		return
	}
	s.c.SetReadDeadline(time.Now().Add(lingers))
	io.Copy(io.Discard, io.LimitReader(s.c, 1<<20)) // 只是在等，讀到什麼都沒關係
}

func (s *session) use(c net.Conn) {
	s.c = c
	s.r, s.w = bufio.NewReaderSize(patient{c, s}, longestLine), bufio.NewWriter(c)
}

// patient 每讀一次都重新開始算時間。
type patient struct {
	net.Conn
	s *session
}

func (p patient) Read(b []byte) (int, error) {
	p.SetReadDeadline(time.Now().Add(p.s.Idle))
	if p.s.ctx.Err() != nil { // 剛好同時要關掉，上面設的會蓋掉
		p.SetReadDeadline(time.Now())
	}
	return p.Conn.Read(b)
}

// line 讀一行。對方可以一次送好幾個指令，都處理完才把回答送出去。
func (s *session) line() (string, error) {
	if s.r.Buffered() == 0 {
		if err := s.w.Flush(); err != nil {
			return "", err
		}
	}
	b, err := s.r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		for errors.Is(err, bufio.ErrBufferFull) {
			_, err = s.r.ReadSlice('\n')
		}
		return "", cmp.Or(err, bufio.ErrBufferFull)
	}
	if err != nil {
		return "", err
	}
	text := bytes.TrimSuffix(b, []byte("\n"))
	s.loose = !bytes.HasSuffix(text, []byte("\r"))
	return string(bytes.TrimSuffix(text, []byte("\r"))), nil
}

func (s *session) reply(format string, args ...any) { fmt.Fprintf(s.w, format+"\r\n", args...) }

// wrong 是對方說錯了。一直說錯的，通常不是寄信的程式。
func (s *session) wrong(text string) {
	s.mistakes++
	s.reply("%s", text)
}

func (s *session) reset() { s.sending, s.from, s.to = false, "", nil }

// command 處理一行指令。回傳 false 是要結束了。
func (s *session) command(line string) bool {
	verb, rest, _ := strings.Cut(line, " ")
	rest = strings.TrimSpace(rest)
	switch strings.ToUpper(verb) {
	case "EHLO", "HELO":
		s.hello(strings.ToUpper(verb) == "EHLO", rest)
	case "MAIL":
		s.mail(rest)
	case "RCPT":
		s.rcpt(rest)
	case "DATA":
		return s.data()
	case "RSET":
		s.reset()
		s.reply("250 OK")
	case "NOOP":
		s.reply("250 OK")
	case "VRFY":
		s.reply("252 Every address is accepted")
	case "HELP":
		s.reply("214 Commands: EHLO HELO MAIL RCPT DATA RSET NOOP VRFY STARTTLS AUTH QUIT")
	case "EXPN":
		s.reply("502 Not implemented")
	case "STARTTLS":
		return s.startTLS(rest)
	case "AUTH":
		return s.auth(rest)
	case "QUIT":
		s.reply("221 %s closing connection", s.Name)
		return false
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "CONNECT", "TRACE":
		// 別的網站叫瀏覽器送來的。後面的內容可能夾帶指令，不能再讀下去
		s.reply("421 This is a mail server, not a website")
		return false
	default:
		s.wrong("500 Command not recognized")
	}
	return true
}

func (s *session) hello(extended bool, name string) {
	if name == "" {
		s.wrong("501 Say who you are, for example EHLO localhost")
		return
	}
	s.reset()
	s.greeted = true
	if !extended {
		s.reply("250 %s", s.Name)
		return
	}
	s.reply("250-%s greets %s", s.Name, name)
	s.reply("250-PIPELINING")
	s.reply("250-SIZE %d", s.MaxSize)
	s.reply("250-8BITMIME")
	s.reply("250-SMTPUTF8")
	if s.TLS != nil && !s.secure {
		s.reply("250-STARTTLS")
	}
	s.reply("250 AUTH PLAIN LOGIN")
}

// path 從「FROM:<a@b.c> SIZE=100」拆出位址和後面的參數。
func path(text, word string) (address string, params []string, ok bool) {
	if len(text) < len(word) || !strings.EqualFold(text[:len(word)], word) {
		return "", nil, false
	}
	text = strings.TrimLeft(text[len(word):], " ") // 規格說中間不能有空白，但是很多程式會寫
	if !strings.HasPrefix(text, "<") {
		fields := strings.Fields(text)
		if len(fields) == 0 {
			return "", nil, false
		}
		return fields[0], fields[1:], true
	}
	quoted := false
	for i, c := range text {
		switch {
		case c == '"':
			quoted = !quoted
		case c == '>' && !quoted:
			address = text[1:i]
			if strings.HasPrefix(address, "@") { // 舊的寫法，前面是要經過哪些主機
				_, address, _ = strings.Cut(address, ":")
			}
			return address, strings.Fields(text[i+1:]), true
		}
	}
	return "", nil, false
}

func (s *session) mail(rest string) {
	if !s.greeted {
		s.wrong("503 Say EHLO first")
		return
	}
	if s.sending {
		s.wrong("503 Already sending a message")
		return
	}
	from, params, ok := path(rest, "FROM:")
	if !ok || (from != "" && !strings.Contains(from, "@")) {
		s.wrong("501 Write it as MAIL FROM:<you@example.com>")
		return
	}
	for _, p := range params {
		name, value, _ := strings.Cut(p, "=")
		switch strings.ToUpper(name) {
		case "SIZE":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				s.wrong("501 SIZE needs a number")
				return
			}
			if n > s.MaxSize {
				s.reply("552 The message is too big, the limit is %d bytes", s.MaxSize)
				return
			}
		case "BODY", "SMTPUTF8", "AUTH":
		default:
			s.wrong("555 Parameter not recognized")
			return
		}
	}
	s.sending, s.from = true, from
	s.reply("250 OK")
}

func (s *session) rcpt(rest string) {
	if !s.sending {
		s.wrong("503 Say MAIL first")
		return
	}
	to, params, ok := path(rest, "TO:")
	switch {
	case !ok || (!strings.Contains(to, "@") && !strings.EqualFold(to, "postmaster")):
		s.wrong("501 Write it as RCPT TO:<someone@example.com>")
	case len(params) > 0:
		s.wrong("555 Parameter not recognized")
	case len(s.to) >= mostRcpt:
		s.reply("452 Too many recipients")
	default:
		s.to = append(s.to, to)
		s.reply("250 OK")
	}
}

func (s *session) data() bool {
	if len(s.to) == 0 {
		s.wrong("503 Say MAIL and RCPT first")
		return true
	}
	s.reply("354 Start mail input; end with <CRLF>.<CRLF>")
	if s.w.Flush() != nil {
		return false
	}
	b := &body{r: s.r, loose: s.loose, fresh: true, left: s.MaxSize}
	id, err := s.Deliver(s.from, s.to, b)
	big := errors.Is(b.err, ErrTooBig)
	if b.skip() != nil { // 還沒收完就斷線了
		return false
	}
	s.reset()
	switch {
	case big:
		s.reply("552 The message is too big, the limit is %d bytes", s.MaxSize)
	case err != nil:
		s.reply("451 The message could not be stored")
	default:
		s.reply("250 OK, stored as %s", id)
	}
	return true
}

// body 讀一封信的內容，到單獨一行的「.」為止。
type body struct {
	r     *bufio.Reader
	loose bool // 對方整段都只用 LF 換行
	fresh bool // 現在在一行的開頭
	cr    bool // 上一段的最後是 CR。一行太長時，CR 和 LF 可能分兩次讀到
	left  int64
	rest  []byte
	err   error // 讀到結尾是 io.EOF
}

func (b *body) Read(p []byte) (int, error) {
	for len(b.rest) == 0 {
		if b.err != nil {
			return 0, b.err
		}
		b.next()
	}
	n := copy(p, b.rest)
	b.rest = b.rest[n:]
	return n, nil
}

func (b *body) next() {
	line, err := b.r.ReadSlice('\n')
	if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
		b.err = cmp.Or(noEOF(err), io.ErrUnexpectedEOF)
		return
	}
	if b.fresh && line[0] == '.' {
		if string(line) == ".\r\n" || (b.loose && string(line) == ".\n") {
			b.err = io.EOF
			return
		}
		line = line[1:]
	}
	// 只有 CRLF 才算換行。單獨的 LF 後面就算是一個點，也是內容的一部分
	b.fresh = err == nil && (b.loose || bytes.HasSuffix(line, []byte("\r\n")) || (b.cr && len(line) == 1))
	b.cr = bytes.HasSuffix(line, []byte("\r"))
	if b.left -= int64(len(line)); b.left < 0 {
		b.err = ErrTooBig
		return
	}
	b.rest = line
}

// noEOF 對方中途斷線時也會讀到 io.EOF，不能當成信的結尾。
func noEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// skip 讀到信的結尾。沒有存下來的也要讀完，後面才接得上下一個指令。
func (b *body) skip() error {
	b.rest = nil
	if b.err == nil || errors.Is(b.err, ErrTooBig) {
		b.left = 1 << 62
		for b.err = nil; b.err == nil; {
			b.next()
		}
	}
	return noEOF(b.err)
}

func (s *session) startTLS(rest string) bool {
	switch {
	case rest != "":
		s.wrong("501 STARTTLS takes no parameters")
		return true
	case s.secure:
		s.wrong("503 Already using TLS")
		return true
	case s.TLS == nil:
		s.wrong("502 TLS is not available")
		return true
	}
	s.reply("220 Go ahead")
	if s.w.Flush() != nil {
		return false
	}
	t := tls.Server(s.c, s.TLS)
	ctx, cancel := context.WithTimeout(s.ctx, s.Idle)
	defer cancel()
	if t.HandshakeContext(ctx) != nil {
		return false
	}
	s.use(t) // 加密之前就跟著送來的都不要，那可能是中間的人塞的
	s.reset()
	s.secure, s.greeted, s.authed = true, false, false
	return true
}

// auth 帳號密碼填什麼都可以，看過就丟掉，不會記下來。
func (s *session) auth(rest string) bool {
	fields := strings.Fields(rest)
	switch {
	case len(fields) == 0 || len(fields) > 2:
		s.wrong("501 Write it as AUTH PLAIN or AUTH LOGIN")
		return true
	case !s.greeted || s.sending || s.authed:
		s.wrong("503 Not now")
		return true
	}
	first := ""
	if len(fields) == 2 {
		first = fields[1]
	}
	var ask []string // 還要問對方什麼
	switch strings.ToUpper(fields[0]) {
	case "PLAIN":
		ask = []string{""}
	case "LOGIN":
		ask = []string{"Username:", "Password:"}
	default:
		s.wrong("504 Only PLAIN and LOGIN are supported")
		return true
	}
	for i, question := range ask {
		answer := first
		if i > 0 || first == "" {
			s.reply("334 %s", base64.StdEncoding.EncodeToString([]byte(question)))
			line, err := s.line()
			if err != nil {
				return false
			}
			answer = line
		}
		if answer == "*" {
			s.reply("501 Cancelled")
			return true
		}
		if _, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(answer, "=")); err != nil { // 單獨一個 = 是空的
			s.wrong("501 That is not base64")
			return true
		}
	}
	s.authed = true
	s.reply("235 Authentication successful")
	return true
}
