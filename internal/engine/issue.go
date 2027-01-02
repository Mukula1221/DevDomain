package engine

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// Issued 是用根憑證簽好的一張憑證。
type Issued struct {
	Cert, Key []byte // PEM
	NotBefore time.Time
	NotAfter  time.Time
}

// clockSkew 是憑證從多早以前開始算。Podman 的虛擬機睡醒之後，時間可能會慢一點。
const clockSkew = time.Hour

// root 是 Caddy 產生的根憑證和私鑰。還沒產生的話是 ErrNoCert。
func (e *Engine) root() (*x509.Certificate, crypto.Signer, error) {
	b, err := e.RootCert()
	if err != nil {
		return nil, nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, nil, lang.T("無法讀取根憑證")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, lang.T("無法讀取根憑證：{why}", err)
	}
	b, err = os.ReadFile(filepath.Join(filepath.Dir(e.Caddy.RootCert()), "root.key"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, ErrNoCert
	}
	if err != nil {
		return nil, nil, err
	}
	key, err := parseKey(b)
	return cert, key, err
}

func parseKey(b []byte) (crypto.Signer, error) {
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, lang.T("無法讀取根憑證的私鑰")
	}
	if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil { // Caddy 用的
		return key, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if signer, ok := key.(crypto.Signer); ok && err == nil {
		return signer, nil
	}
	return nil, lang.T("無法讀取根憑證的私鑰")
}

// Issue 用根憑證簽一張憑證。names 是網域或 IP。
func (e *Engine) Issue(names []string, lifetime time.Duration) (Issued, error) {
	root, signer, err := e.root()
	if err != nil {
		return Issued{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Issued{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return Issued{}, err
	}
	now := time.Now().Truncate(time.Second)
	shape := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: names[0]},
		NotBefore: now.Add(-clockSkew), NotAfter: now.Add(lifetime),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	if shape.NotAfter.After(root.NotAfter) {
		shape.NotAfter = root.NotAfter
	}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			shape.IPAddresses = append(shape.IPAddresses, ip)
		} else {
			shape.DNSNames = append(shape.DNSNames, name)
		}
	}
	raw, err := x509.CreateCertificate(rand.Reader, shape, root, key.Public(), signer)
	if err != nil {
		return Issued{}, lang.T("無法簽發憑證：{why}", err)
	}
	secret, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return Issued{}, err
	}
	return Issued{
		Cert: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw}), Key: pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: secret}), NotBefore: now, NotAfter: shape.NotAfter,
	}, nil
}

// namesOf 是給轉送和收信用的憑證要包含哪些名稱。port 開在這台電腦，工具通常直接填 localhost。
func namesOf(domain string) []string {
	names := []string{"localhost", "127.0.0.1", "::1"}
	if domain != "" && domain != names[0] {
		names = slices.Insert(names, 0, domain)
	}
	return names
}

func (e *Engine) certFile(domain string) string {
	name := strings.ReplaceAll(domain, "*", "_") // 檔名不能有星號
	if name == "" {
		name = "localhost"
	}
	return filepath.Join(e.DataDir, "devdomain", "certs", name+".pem")
}

// fits 是這張還能不能用：現在的根憑證簽的、網域都有、沒有改過有效時間，而且還剩三分之一以上。
func fits(c, root *x509.Certificate, names []string, lifetime time.Duration, now time.Time) bool {
	if c.CheckSignatureFrom(root) != nil {
		return false
	}
	for _, name := range names {
		if c.VerifyHostname(strings.Replace(name, "*", "x", 1)) != nil {
			return false
		}
	}
	from := c.NotBefore.Add(clockSkew)
	full := c.NotAfter.Sub(from)
	wanted := min(lifetime, root.NotAfter.Sub(from)) // 不會比根憑證長
	return (full-wanted).Abs() < time.Minute && c.NotAfter.Sub(now) > full/3
}

// certFor 是某個網域的憑證。簽過而且還能用的就沿用，不然執行的那一邊會一直收到不一樣的設定。
func (e *Engine) certFor(domain string, s config.Settings) (edge.Cert, error) {
	lifetime, err := config.ParseDuration(s.IssuedLifetime)
	if err != nil {
		return edge.Cert{}, err
	}
	root, _, err := e.root()
	if err != nil {
		return edge.Cert{}, err
	}
	file, names := e.certFile(domain), namesOf(domain)
	if b, err := os.ReadFile(file); err == nil {
		if pair, err := tls.X509KeyPair(b, b); err == nil && fits(pair.Leaf, root, names, lifetime, time.Now()) {
			cert, key, _ := bytes.Cut(b, []byte("-----BEGIN EC"))
			return edge.Cert{Cert: string(cert), Key: "-----BEGIN EC" + string(key)}, nil
		}
	}
	got, err := e.Issue(names, lifetime)
	if err != nil {
		return edge.Cert{}, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return edge.Cert{}, err
	}
	if err := filesys.WriteFile(file, slices.Concat(got.Cert, got.Key), 0o600); err != nil {
		return edge.Cert{}, lang.T("無法儲存憑證：{why}", err)
	}
	return edge.Cert{Cert: string(got.Cert), Key: string(got.Key)}, nil
}
