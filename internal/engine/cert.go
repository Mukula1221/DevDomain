package engine

import (
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"time"

	"devdomain/lang"
)

// ErrNoCert 代表 Caddy 還沒產生根憑證。
var ErrNoCert = lang.T("根憑證還沒準備好，等 Caddy 啟動完再試一次")

// CertInfo 是根憑證的資訊。SHA1 是 Windows 憑證視窗裡顯示的「憑證指紋」。
type CertInfo struct {
	Name     string    `json:"name"`
	SHA1     string    `json:"sha1"`
	SHA256   string    `json:"sha256"`
	NotAfter time.Time `json:"notAfter"`
}

// RootCert 回傳根憑證的 PEM 內容。這是公開的憑證，不含私鑰。
func (e *Engine) RootCert() ([]byte, error) {
	b, err := os.ReadFile(e.Caddy.RootCert())
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoCert
	}
	return b, err
}

func (e *Engine) CertInfo() (CertInfo, error) {
	b, err := e.RootCert()
	if err != nil {
		return CertInfo{}, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return CertInfo{}, lang.T("根憑證的內容讀不出來")
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return CertInfo{}, lang.T("根憑證的內容讀不出來：{why}", err)
	}
	return CertInfo{
		Name:     c.Subject.CommonName,
		SHA1:     fmt.Sprintf("%X", sha1.Sum(c.Raw)),
		SHA256:   fmt.Sprintf("%X", sha256.Sum256(c.Raw)),
		NotAfter: c.NotAfter,
	}, nil
}
