package engine

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/fsutil"
	"devdomain/internal/host/view"
	"devdomain/lang"
)

// OwnCert 是使用者自己的憑證的資訊。私鑰只存在檔案裡，不會給任何人看。
type OwnCert struct {
	ID       string    `json:"id"`
	Names    []string  `json:"names"`
	Issuer   string    `json:"issuer"`
	NotAfter time.Time `json:"notAfter"`
	Broken   bool      `json:"broken"` // 檔案不見或壞掉了，先用 DevDomain 簽的
}

const mostCert = 256 << 10

var certIDRE = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

func (e *Engine) ownFiles(id string) caddy.CertFiles {
	base := filepath.Join(e.DataDir, "devdomain", "certs", "own", id)
	return caddy.CertFiles{Cert: base + ".crt", Key: base + ".key"}
}

// pair 讀一組憑證和私鑰，檢查是不是一對。說明不能帶到私鑰的內容。
func pair(cert, key []byte) (*x509.Certificate, []byte, []byte, error) {
	var certs, keys []byte
	for _, rest := range [][]byte{cert, key} {
		for {
			var b *pem.Block
			if b, rest = pem.Decode(rest); b == nil {
				break
			}
			switch {
			case b.Type == "CERTIFICATE":
				certs = append(certs, pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes})...)
			case strings.Contains(b.Type, "ENCRYPTED") || b.Headers["DEK-Info"] != "":
				return nil, nil, nil, lang.T("私鑰有密碼保護，請先解除")
			case strings.HasSuffix(b.Type, "PRIVATE KEY") && keys == nil:
				keys = pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes})
			}
		}
	}
	switch {
	case certs == nil:
		return nil, nil, nil, lang.T("找不到憑證。必須是 PEM 格式，以 -----BEGIN CERTIFICATE----- 開頭")
	case keys == nil:
		return nil, nil, nil, lang.T("找不到私鑰。必須是 PEM 格式，以 -----BEGIN PRIVATE KEY----- 開頭")
	}
	both, err := tls.X509KeyPair(certs, keys)
	if err != nil {
		if first, _ := pem.Decode(certs); first != nil {
			if _, bad := x509.ParseCertificate(first.Bytes); bad != nil {
				return nil, nil, nil, lang.T("無法讀取憑證")
			}
		}
		if _, bad := parseKey(keys); bad != nil {
			return nil, nil, nil, lang.T("無法讀取私鑰")
		}
		return nil, nil, nil, lang.T("私鑰與憑證不符。包含多張憑證時，網站憑證必須放在第一張")
	}
	return both.Leaf, certs, keys, nil
}

func ownInfo(id string, c *x509.Certificate) OwnCert {
	names := slices.Clone(c.DNSNames)
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	issuer := c.Issuer.CommonName
	if issuer == "" && len(c.Issuer.Organization) > 0 {
		issuer = c.Issuer.Organization[0]
	}
	if names == nil {
		names = []string{}
	}
	return OwnCert{ID: id, Names: names, Issuer: issuer, NotAfter: c.NotAfter}
}

// AddCert 存一張使用者自己的憑證。cert 和 key 可以在同一段文字裡。存檔之前先檢查能不能用。
func (e *Engine) AddCert(cert, key []byte) (OwnCert, error) {
	if len(cert)+len(key) > mostCert {
		return OwnCert{}, lang.T("憑證過大")
	}
	leaf, certs, keys, err := pair(cert, key)
	if err != nil {
		return OwnCert{}, err
	}
	if !time.Now().Before(leaf.NotAfter) {
		return OwnCert{}, lang.T("憑證已於{date}過期", leaf.NotAfter.Local().Format("2006/01/02"))
	}
	e.dropUnusedCerts()
	id := config.NewID()
	files := e.ownFiles(id)
	if err := os.MkdirAll(filepath.Dir(files.Cert), 0o700); err != nil {
		return OwnCert{}, err
	}
	if err := fsutil.WriteFile(files.Key, keys, 0o600); err != nil {
		return OwnCert{}, lang.T("無法儲存憑證：{why}", err)
	}
	if err := fsutil.WriteFile(files.Cert, certs, 0o600); err != nil {
		return OwnCert{}, lang.T("無法儲存憑證：{why}", err)
	}
	return ownInfo(id, leaf), nil
}

func (e *Engine) loadCert(id string) (*x509.Certificate, bool) {
	if !certIDRE.MatchString(id) {
		return nil, false
	}
	files := e.ownFiles(id)
	cert, err := os.ReadFile(files.Cert)
	key, bad := os.ReadFile(files.Key)
	if err != nil || bad != nil {
		return nil, false
	}
	leaf, _, _, err := pair(cert, key)
	return leaf, err == nil
}

// certFiles 給 Caddyfile 用。讀不到的不能寫進去，不然 Caddy 會整份設定都不收，其他網域也不能改了。
func (e *Engine) certFiles(c config.Config) map[string]caddy.CertFiles {
	out := map[string]caddy.CertFiles{}
	for _, s := range c.Sites {
		if id := s.Options.Cert; id != "" {
			if _, ok := e.loadCert(id); ok {
				out[id] = e.ownFiles(id)
			}
		}
	}
	return out
}

// OwnCerts 是正在用的，用編號找。
func (e *Engine) OwnCerts(c config.Config) map[string]OwnCert {
	out := map[string]OwnCert{}
	for _, s := range c.Sites {
		id := s.Options.Cert
		if id == "" {
			continue
		}
		if leaf, ok := e.loadCert(id); ok {
			out[id] = ownInfo(id, leaf)
		} else {
			out[id] = OwnCert{ID: id, Names: []string{}, Broken: true}
		}
	}
	return out
}

// checkCert 看要用的憑證還在不在、有沒有包含每個網域。跟原本一樣的不擋，不然憑證壞掉時，其他設定也改不了。
func (e *Engine) checkCert(old config.Config, s config.Site) error {
	id := s.Options.Cert
	if id == "" {
		return nil
	}
	if i := old.SiteIndex(s.ID); i >= 0 && old.Sites[i].Options.Cert == id && slices.Equal(old.Sites[i].Domains, s.Domains) {
		return nil
	}
	leaf, ok := e.loadCert(id)
	if !ok {
		return config.Problems{config.NewProblem(s.ID, "options.cert", lang.T("找不到這張憑證，請重新選擇"))}
	}
	for _, d := range s.Domains {
		if !covers(leaf, d) {
			return config.Problems{config.NewProblem(s.ID, "options.cert", lang.T("這張憑證不包含 {domain}", d))}
		}
	}
	return nil
}

// covers 是憑證有沒有包含這個網域。*.shop.test 要憑證裡也寫 *.shop.test 才算。
func covers(c *x509.Certificate, domain string) bool {
	if strings.HasPrefix(domain, "*.") {
		return slices.ContainsFunc(c.DNSNames, func(n string) bool { return strings.EqualFold(n, domain) })
	}
	return c.VerifyHostname(domain) == nil
}

// dropUnusedCerts 刪掉沒有人用的。變更紀錄裡還有的要留著，還原時才能用。剛存進來的可能正在填表單。
func (e *Engine) dropUnusedCerts() {
	history, err := e.Store.History()
	if err != nil {
		return
	}
	used := map[string]bool{}
	note := func(c config.Config, err error) bool {
		for _, s := range c.Sites {
			used[s.Options.Cert] = true
		}
		return err == nil
	}
	ok := note(e.Store.Load())
	for _, h := range history {
		ok = note(e.Store.At(h.ID)) && ok
	}
	if !ok {
		return // 有一份讀不出來，不知道有沒有在用
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(e.ownFiles("x").Cert), "*.*")) // 寫法固定，不會錯
	for _, f := range files {
		id, _, _ := strings.Cut(filepath.Base(f), ".")
		if info, err := os.Stat(f); err == nil && !used[id] && time.Since(info.ModTime()) > 24*time.Hour {
			os.Remove(f)
		}
	}
}

const mostNames = 20

// 這幾種結尾不會是真的網站，見 RFC 6761、RFC 8375 和 ICANN 保留的 .internal。
var localEndings = []string{".localhost", ".test", ".internal", ".home.arpa"}

// IssueFor 簽一張給別的程式用的憑證。這台電腦信任 DevDomain 的根憑證，所以不能簽真的網站，不然可以拿來冒充。
func (e *Engine) IssueFor(ctx context.Context, names []string, lifetime string) (Issued, []string, error) {
	clean, long, err := e.issuable(ctx, names, lifetime)
	if err != nil {
		return Issued{}, nil, err
	}
	got, err := e.Issue(clean, long)
	return got, clean, err
}

// issuable 看這些名稱和效期能不能簽，回傳整理過的。
func (e *Engine) issuable(ctx context.Context, names []string, lifetime string) (clean []string, long time.Duration, err error) {
	c, err := e.Store.Load()
	if err != nil {
		return nil, 0, err
	}
	if lifetime == "" {
		lifetime = c.Settings.DownloadLifetime
	}
	long, err = config.ParseDuration(lifetime)
	if err != nil || long < time.Hour || long > 825*24*time.Hour {
		return nil, 0, config.Problems{config.NewProblem("", "lifetime", lang.T("必須介於{min}到{max}", "1h", "825d"))}
	}
	var mine []view.Address
	for _, name := range names {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if ip, err := netip.ParseAddr(name); err == nil {
			if ip = ip.Unmap(); !ip.IsLoopback() {
				if mine == nil {
					mine = e.computerAddresses(ctx, c.Settings)
				}
				if !slices.ContainsFunc(mine, func(a view.Address) bool { return a.IP == ip.String() }) {
					return nil, 0, badName(lang.T("{address}不是這台電腦的位址", name))
				}
			}
			clean = append(clean, ip.String())
			continue
		}
		d, err := config.NormalizeDomain(name)
		if err != nil {
			return nil, 0, badName(lang.Wrap(err))
		}
		if d == config.ReservedDomain || (d != "localhost" && !slices.ContainsFunc(localEndings, func(x string) bool { return strings.HasSuffix(d, x) })) {
			return nil, 0, badName(lang.T("無法簽發{name}。僅支援{endings}結尾的網域，和這台電腦的位址", d, lang.Join(localEndings)))
		}
		if !slices.Contains(clean, d) {
			clean = append(clean, d)
		}
	}
	if len(clean) == 0 {
		return nil, 0, badName(lang.T("尚未填寫名稱"))
	}
	if len(clean) > mostNames {
		return nil, 0, badName(lang.T("一張憑證最多{most}個名稱", mostNames))
	}
	return clean, long, nil
}

func badName(why *lang.Text) error { return config.Problems{config.NewProblem("", "names", why)} }

// computerAddresses 是這台電腦在區域網路上的位址。container 自己看不到，要問背景程式，問不到就是沒有。
func (e *Engine) computerAddresses(ctx context.Context, s config.Settings) []view.Address {
	out := []view.Address{}
	if s.ShareAddress != "" {
		out = append(out, view.Address{IP: s.ShareAddress})
	}
	host := e.Host(s)
	if host == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, edgeLimit)
	defer cancel()
	var now view.Sharing
	if host.Call(ctx, http.MethodGet, "share", nil, &now) == nil {
		out = append(out, now.Addresses...)
	}
	return out
}
