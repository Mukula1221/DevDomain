// Package release 查 DevDomain 自己有沒有新版，下載並核對發布在 GitHub 的檔案。
// 管理程式用來通知有新版，devdomain-host 用來下載。
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/internal/semver"
	"devdomain/lang"
)

// Home 是發布的地方。測試時用環境變數 DEVDOMAIN_RELEASES 換成別的。
const Home = "https://github.com/Mukula1221/DevDomain/releases"

const (
	manifestName = "devdomain.json"
	maxManifest  = 1 << 20
	maxZip       = 200 << 20
)

// Manifest 是跟著每一版發布的說明檔，tools/pack.mjs 產生的。
type Manifest struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	Zip     File   `json:"zip"`
	Image   Image  `json:"image"`
	Notes   []Note `json:"notes"` // 最近幾版改了什麼，新的在前面
}

type File struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Image 是建好的 image。Digest 是空白的話，代表這一版沒有放上去，要自己建立。
type Image struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// Ref 是下載時要寫的名稱。用內容的雜湊指定，下載到的一定是發版時建好的那一個。
func (i Image) Ref() string {
	if i.Name == "" || i.Digest == "" {
		return ""
	}
	return i.Name + "@" + i.Digest
}

type Note struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	Text    string `json:"text"` // CHANGELOG.md 那一版的內容
}

var (
	fileRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	hashRE   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	imageRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(:[0-9]+)?(/[a-z0-9][a-z0-9._-]*)+$`)
)

// check 檔名和 image 的名稱之後會放進網址和指令，不能什麼都收。
func (m Manifest) check() error {
	good := semver.Stable(m.Version) && !strings.HasPrefix(m.Version, "v") && fileRE.MatchString(m.Zip.Name) && hashRE.MatchString(m.Zip.SHA256) && m.Zip.Size > 0 && m.Zip.Size <= maxZip
	if m.Image != (Image{}) {
		good = good && imageRE.MatchString(m.Image.Name) && (m.Image.Digest == "" || digestRE.MatchString(m.Image.Digest))
	}
	if !good {
		return lang.T("發布的說明檔內容不對")
	}
	return nil
}

// Source 是下載的地方。
type Source struct {
	HTTP *http.Client
	Base string
}

// From 用哪個 proxy 連出去，空白是直接連。base 空白就是 GitHub。
func From(proxy, base string) (Source, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return Source{}, lang.T("proxy 網址不對：{why}", err)
		}
		transport.Proxy = http.ProxyURL(u)
	}
	if base == "" {
		base = Home
	}
	return Source{HTTP: &http.Client{Transport: transport}, Base: strings.TrimSuffix(base, "/")}, nil
}

// PageURL 是某一版的發布頁。
func (s Source) PageURL(version string) string { return s.Base + "/tag/v" + version }

func (s Source) open(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := s.HTTP.Do(req)
	if err != nil {
		return nil, lang.T("連不到 GitHub：{why}", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, lang.T("GitHub 回應{code}", res.StatusCode)
	}
	return res, nil
}

func (s Source) manifest(ctx context.Context, address string) (m Manifest, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := s.open(ctx, address)
	if err != nil {
		return m, err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, maxManifest)).Decode(&m); err != nil {
		return m, lang.T("發布的說明檔讀不懂：{why}", err)
	}
	return m, m.check()
}

// Latest 是最新的穩定版。
func (s Source) Latest(ctx context.Context) (Manifest, error) {
	return s.manifest(ctx, s.Base+"/latest/download/"+manifestName)
}

// Of 是指定的那一版。
func (s Source) Of(ctx context.Context, version string) (Manifest, error) {
	if !semver.Stable(version) || strings.HasPrefix(version, "v") {
		return Manifest{}, lang.T("版本號不對：「{version}」", version)
	}
	m, err := s.manifest(ctx, s.Base+"/download/v"+version+"/"+manifestName)
	if err == nil && m.Version != version {
		return m, lang.T("發布的說明檔內容不對")
	}
	return m, err
}

// Fetch 把這一版的 zip 下載到 file，檢查碼不對就丟掉。
func (s Source) Fetch(ctx context.Context, m Manifest, file string, progress func(done, total int64)) (err error) {
	res, err := s.open(ctx, s.Base+"/download/v"+m.Version+"/"+m.Zip.Name)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	out, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err = errors.Join(err, out.Close()); err != nil {
			os.Remove(file)
		}
	}()
	sum := sha256.New()
	body := &counted{r: io.LimitReader(res.Body, m.Zip.Size+1), total: m.Zip.Size, report: progress}
	if _, err := io.Copy(io.MultiWriter(out, sum), body); err != nil {
		return lang.T("下載到一半中斷：{why}", err)
	}
	if hex.EncodeToString(sum.Sum(nil)) != m.Zip.SHA256 {
		return lang.T("下載的檔案跟官方的檢查碼不一樣，已經丟掉")
	}
	return nil
}

type counted struct {
	r           io.Reader
	done, total int64
	report      func(done, total int64)
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.report != nil && n > 0 {
		c.report(c.done, c.total)
	}
	return n, err
}

// Since 是比 version 新的那幾版改了什麼。
func (m Manifest) Since(version string) []Note {
	return slices.DeleteFunc(slices.Clone(m.Notes), func(n Note) bool { return !semver.Newer(n.Version, version) })
}
