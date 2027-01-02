package caddyfile

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"devdomain/internal/config"
)

// ownCert 存一張使用者自己的憑證。
func ownCert(t *testing.T, names ...string) CertFiles {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	shape := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "Mine"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: names}
	raw, err := x509.CreateCertificate(rand.Reader, shape, shape, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "有 空白")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := CertFiles{filepath.Join(dir, "a.crt"), filepath.Join(dir, "a.key")}
	for f, b := range map[string]*pem.Block{files.Cert: {Type: "CERTIFICATE", Bytes: raw}, files.Key: {Type: "EC PRIVATE KEY", Bytes: secret}} {
		if err := os.WriteFile(f, pem.EncodeToMemory(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func TestOwnCertificate(t *testing.T) {
	plain := func(domain string, edit func(*config.Options)) config.Site {
		s := config.NewSite()
		s.Domains, s.Type, s.Body = []string{domain}, config.TypeRespond, domain
		edit(&s.Options)
		return s
	}
	c := newConfig(t,
		plain("own.test", func(o *config.Options) { o.Cert, o.MinTLS = "a", "tls1.3" }),
		plain("*.wild.localhost", func(o *config.Options) { o.Cert = "b" }),
		plain("app.wild.localhost", func(*config.Options) {}),
		plain("gone.localhost", func(o *config.Options) { o.Cert = "nope" }),
		plain("plain.localhost", func(o *config.Options) { o.Cert, o.HTTPS = "a", config.HTTPSOff }),
	)
	certs := map[string]CertFiles{"a": ownCert(t, "own.test"), "b": ownCert(t, "*.wild.localhost")}
	s := startCaddy(t, c, nil, func(e *Env) { e.Certs = certs })
	who := func(name string, version uint16) string {
		conn, err := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", s.env.HTTPSPort), &tls.Config{ServerName: name, InsecureSkipVerify: true, MaxVersion: version})
		if err != nil {
			return "連不上"
		}
		defer conn.Close()
		if conn.ConnectionState().PeerCertificates[0].Subject.CommonName == "Mine" {
			return "自己的"
		}
		return "DevDomain"
	}
	for name, want := range map[string]string{
		"own.test": "自己的", "x.wild.localhost": "自己的", "gone.localhost": "DevDomain", "devdomain.localhost": "DevDomain",
		"app.wild.localhost": "自己的", // 萬用網域的憑證也包含它，Caddy 就不會再另外簽一張
	} {
		if got := who(name, 0); got != want {
			t.Errorf("%s 用的是%s的憑證，要的是%s", name, got, want)
		}
	}
	if got := who("own.test", tls.VersionTLS12); got != "連不上" {
		t.Errorf("TLS 最低版本要一起有效，得到 %s", got)
	}
}
