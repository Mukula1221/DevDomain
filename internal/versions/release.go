package versions

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"devdomain/lang"
)

const maxArchiveSize = 300 << 20

var stableRE = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)$`)

// Newer 看 a 是不是比 b 新的穩定版。
func Newer(a, b string) bool {
	pa, pb := stableRE.FindStringSubmatch(a), stableRE.FindStringSubmatch(b)
	if pa == nil || pb == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		na, _ := strconv.Atoi(pa[i])
		nb, _ := strconv.Atoi(pb[i])
		if na != nb {
			return na > nb
		}
	}
	return false
}

// Source 是下載 Caddy 的地方。
type Source struct {
	HTTP        *http.Client
	LatestURL   string
	DownloadURL string
	Arch        string
}

// GitHub 從 Caddy 官方的發布頁下載。proxy 空白代表直接連線。
func GitHub(proxy string) (Source, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return Source{}, lang.T("proxy 網址不對：{why}", err)
		}
		transport.Proxy = http.ProxyURL(u)
	}
	return Source{
		HTTP:        &http.Client{Transport: transport},
		LatestURL:   "https://github.com/caddyserver/caddy/releases/latest",
		DownloadURL: "https://github.com/caddyserver/caddy/releases/download",
		Arch:        runtime.GOARCH,
	}, nil
}

// latest 用轉址查最新穩定版。GitHub 的 API 對沒登入的人有次數限制，公司共用對外 IP 時容易用完。
func (s Source) latest(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.LatestURL, nil)
	if err != nil {
		return "", err
	}
	client := *s.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return "", lang.T("連不到 GitHub：{why}", err)
	}
	res.Body.Close()
	version := path.Base(res.Header.Get("Location"))
	if !stableRE.MatchString(version) {
		return "", lang.T("GitHub 沒有給出最新版本（回應{code}）", res.StatusCode)
	}
	return version, nil
}

func (s Source) open(ctx context.Context, version, name string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.DownloadURL+"/"+version+"/"+name, nil)
	if err != nil {
		return nil, err
	}
	res, err := s.HTTP.Do(req)
	if err != nil {
		return nil, lang.T("下載{name}失敗：{why}", name, err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, lang.T("下載{name}失敗：GitHub 回應{code}", name, res.StatusCode)
	}
	return res, nil
}

// fetch 下載、核對檢查碼，再把 caddy 執行檔解到 dir。
func (s Source) fetch(ctx context.Context, version, dir string, progress func(done, total int64)) error {
	plain := strings.TrimPrefix(version, "v")
	name := fmt.Sprintf("caddy_%s_linux_%s.tar.gz", plain, s.Arch)

	res, err := s.open(ctx, version, "caddy_"+plain+"_checksums.txt")
	if err != nil {
		return err
	}
	sums, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	if err != nil {
		return lang.T("下載檢查碼失敗：{why}", err)
	}
	want := ""
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			want = f[0]
		}
	}
	if want == "" {
		return lang.T("官方的檢查碼裡沒有{name}", name)
	}

	res, err = s.open(ctx, version, name)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	archive := filepath.Join(dir, name)
	f, err := os.Create(archive)
	if err != nil {
		return err
	}
	defer os.Remove(archive)
	defer f.Close()

	sum := sha512.New()
	body := &counter{r: io.LimitReader(res.Body, maxArchiveSize), total: res.ContentLength, report: progress}
	if _, err := io.Copy(io.MultiWriter(f, sum), body); err != nil {
		return lang.T("下載到一半中斷：{why}", err)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != want {
		return lang.T("下載的檔案跟官方的檢查碼不一樣，已經丟掉")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return extract(f, filepath.Join(dir, "caddy"))
}

func extract(archive io.Reader, dst string) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return lang.T("解壓縮失敗：{why}", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return lang.T("壓縮檔裡沒有 caddy")
		}
		if err != nil {
			return lang.T("解壓縮失敗：{why}", err)
		}
		if h.Name != "caddy" || h.Typeflag != tar.TypeReg {
			continue
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, io.LimitReader(tr, maxArchiveSize))
		return errors.Join(err, out.Close())
	}
}

type counter struct {
	r           io.Reader
	done, total int64
	report      func(done, total int64)
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.report != nil && n > 0 {
		c.report(c.done, c.total)
	}
	return n, err
}
