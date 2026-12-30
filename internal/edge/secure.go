package edge

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"time"

	"devdomain/internal/config"
	"devdomain/lang"
)

// Cert 是一張憑證和它的私鑰，PEM 格式。
type Cert struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

// server 是收 TLS 要用的設定。until 是憑證到期的時間。
func (c Cert) server() (conf *tls.Config, until time.Time, err error) {
	pair, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key))
	if err != nil {
		return nil, until, err
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, pair.Leaf.NotAfter, nil
}

const (
	postgresName = "postgresql" // PostgreSQL 規定用 TLS 時要報這個名稱（ALPN）

	// 連線的第一個封包固定 8 個 byte，後面四個是在問什麼
	askTLS = 80877103
	askGSS = 80877104
)

// secure 準備收 TLS 要用的憑證。
func (s *setup) secure(certs map[string]Cert) {
	if !s.Secure() {
		return
	}
	cert, ok := certs[s.Options.CertDomain]
	if !ok {
		s.broken = lang.T("憑證尚未就緒")
		return
	}
	var err error
	if s.accept, s.expires, err = cert.server(); err != nil {
		s.broken = lang.T("無法讀取憑證：{why}", err)
		return
	}
	if s.Options.TLS == config.TLSPostgres {
		s.accept.NextProtos = []string{postgresName}
	}
}

// greetLimit 是連進來之後，多久要把加密談好。
const greetLimit = 15 * time.Second

// welcome 跟連進來的那一邊談好加密。
func (s *setup) welcome(ctx context.Context, c *net.TCPConn) (half, error) {
	asks := s.Options.TLS == config.TLSPostgres || s.Options.TargetTLS == config.TLSPostgres
	if s.accept == nil && !asks {
		return c, nil
	}
	ctx, cancel := context.WithTimeout(ctx, greetLimit)
	defer cancel()
	defer context.AfterFunc(ctx, func() { c.SetDeadline(time.Now()) })()
	defer c.SetDeadline(time.Time{})
	if asks {
		return s.welcomePostgres(ctx, c)
	}
	return encrypt(ctx, c, s.accept)
}

func encrypt(ctx context.Context, c half, conf *tls.Config) (half, error) {
	t := tls.Server(c, conf)
	if err := t.HandshakeContext(ctx); err != nil {
		return nil, lang.T("TLS 交握失敗：{why}", err)
	}
	return t, nil
}

// welcomePostgres 回答 PostgreSQL 的工具能不能加密。能就加密，不能就照沒有加密的繼續。
func (s *setup) welcomePostgres(ctx context.Context, c *net.TCPConn) (half, error) {
	for {
		head := make([]byte, 8)
		if _, err := io.ReadFull(c, head); err != nil {
			return nil, lang.T("來源在開始前關閉連線")
		}
		if head[0] == 0x16 && s.accept != nil { // 沒有先問，直接開始加密。PostgreSQL 17 以後可以這樣連
			return encrypt(ctx, &peeked{c, io.MultiReader(bytes.NewReader(head), c)}, s.accept)
		}
		size, code := binary.BigEndian.Uint32(head), binary.BigEndian.Uint32(head[4:])
		if size == 8 && code == askTLS && s.accept != nil {
			if _, err := io.WriteString(c, "S"); err != nil {
				return nil, err
			}
			return encrypt(ctx, c, s.accept)
		}
		if size == 8 && (code == askTLS || code == askGSS) {
			if _, err := io.WriteString(c, "N"); err != nil {
				return nil, err
			}
			continue
		}
		return &peeked{c, io.MultiReader(bytes.NewReader(head), c)}, nil
	}
}

// peeked 是已經先讀過前面幾個 byte 的連線。
type peeked struct {
	half
	r io.Reader
}

func (p *peeked) Read(b []byte) (int, error) { return p.r.Read(b) }

// verifies 是要不要檢查目標的憑證。
func (s *setup) verifies(t config.Target) bool {
	return s.Options.VerifyTarget == config.VerifyOn || (s.Options.VerifyTarget != config.VerifyOff && !t.Local)
}

// prepare 在連上目標之後，送出開頭要說的話，再談好加密。
func (s *setup) prepare(ctx context.Context, c half, t config.Target, from, local netip.AddrPort) (half, error) {
	defer context.AfterFunc(ctx, func() { c.SetDeadline(time.Now()) })()
	defer c.SetDeadline(time.Time{})
	if v := s.Options.ProxyProtocol; v != config.ProxyOff {
		if _, err := c.Write(proxyHeader(v, from, local)); err != nil {
			return nil, err
		}
	}
	conf := &tls.Config{ServerName: t.Host, InsecureSkipVerify: !s.verifies(t)}
	switch s.Options.TargetTLS {
	case config.TLSOff:
		return c, nil
	case config.TLSPostgres:
		answer := make([]byte, 1)
		if _, err := c.Write(binary.BigEndian.AppendUint32([]byte{0, 0, 0, 8}, askTLS)); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(c, answer); err != nil {
			return nil, err
		}
		if answer[0] != 'S' {
			return nil, lang.T("{targets}不支援 TLS", t)
		}
		conf.NextProtos = []string{postgresName}
	}
	out := tls.Client(c, conf)
	err := out.HandshakeContext(ctx)
	var plain tls.RecordHeaderError
	if errors.As(err, &plain) {
		return nil, lang.T("{targets}不支援 TLS", t)
	}
	if ctx.Err() == nil && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || dropped(err)) {
		return nil, lang.T("{targets}在 TLS 交握時中斷連線，可能不支援 TLS", t)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
