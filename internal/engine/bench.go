package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io/fs"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/bench"
	"devdomain/internal/caddy"
	"devdomain/internal/config"
	"devdomain/internal/fsutil"
	"devdomain/internal/host/control"
	"devdomain/internal/mask"
	"devdomain/lang"
)

// 沒有寫時的值。
const (
	benchClients = 10
	benchTime    = "10s"

	benchFastest = 10_000 // 每秒最多幾次，再多只會量到這個程式自己有多快
)

var benchMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}

// benchToken 讀記號，沒有就新的一個。網頁和指令是不同的程式，要用同一個。
func benchToken(file string) (string, error) {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		b, err := os.ReadFile(file)
		if token := strings.TrimSpace(string(b)); err != nil || token != "" {
			return token, err
		}
		if err = os.Remove(file); err != nil { // 上次寫到一半就當掉
			return "", err
		}
		return benchToken(file)
	}
	if err != nil {
		return "", err
	}
	token := rand.Text()
	_, err = f.WriteString(token + "\n")
	return token, errors.Join(err, f.Close())
}

// BenchInput 是使用者要怎麼量，沒寫的用預設值。
type BenchInput struct {
	Host    string `json:"host"`
	Path    string `json:"path"`
	Method  string `json:"method"`
	Clients int    `json:"clients"`
	Time    string `json:"time"`
	Count   int    `json:"count"`
	Rate    int    `json:"rate"`
	Body    string `json:"body"`
	Type    string `json:"type"` // 內容的 Content-Type
}

// Bench 是準備好、可以開始量的。用完一定要 Do 或 Close，不然別人不能量。
type Bench struct {
	Plan   bench.Plan
	Target string // 接到哪裡，不是轉出去的是空白
	Live   *bench.Live

	e     *Engine
	here  accesslog.Here
	way   bench.Way
	keep  int
	Close func()
}

func (e *Engine) benchBook() bench.Book {
	return bench.Book{Path: filepath.Join(e.DataDir, "devdomain", "bench.json")}
}

// Benches 是最近量過的，新的在前面。
func (e *Engine) Benches() ([]bench.Result, error) { return e.benchBook().List() }

// RemoveBench 刪掉一次。
func (e *Engine) RemoveBench(id string) error {
	found, err := e.benchBook().Remove(id)
	if err == nil && !found {
		return lang.T("找不到這次的結果，可能已刪除")
	}
	return err
}

// ErrBenching 是已經有人在量了。
var ErrBenching = lang.T("另一項測試進行中，請等待完成或先停止")

// PrepareBench 檢查可不可以量，並先送一次，看接到哪裡。這一次不算在結果裡。
func (e *Engine) PrepareBench(ctx context.Context, in BenchInput) (*Bench, error) {
	c, err := e.Store.Load()
	if err != nil {
		return nil, err
	}
	b, err := e.planBench(c, in)
	if err != nil {
		return nil, err
	}
	unlock, err := fsutil.TryLock(e.benchBook().Path + ".running")
	if errors.Is(err, fsutil.ErrLocked) {
		return nil, ErrBenching
	}
	if err != nil {
		return nil, err
	}
	b.Close = unlock
	if err := b.try(ctx); err != nil {
		unlock()
		return nil, err
	}
	return b, nil
}

func (e *Engine) planBench(c config.Config, in BenchInput) (*Bench, error) {
	var ps config.Problems
	report := func(field string, why *lang.Text) { ps = append(ps, config.NewProblem("", "bench."+field, why)) }
	s := c.Settings
	in.Path, in.Method = cmp.Or(strings.TrimSpace(in.Path), "/"), cmp.Or(strings.ToUpper(in.Method), "GET")
	in.Clients = cmp.Or(in.Clients, benchClients)
	if in.Time == "" {
		if in.Time = benchTime; in.Count > 0 { // 只寫幾次的，時間不要擋在前面
			in.Time = cmp.Or(s.BenchTime, "0s")
		}
	} else if in.Time == "0" {
		in.Time = "0s"
	}
	site, host, err := benchSite(c, in.Host)
	if err != nil {
		report("host", lang.Wrap(err))
	}
	plain := site.Options.HTTPS == config.HTTPSOff
	path, err := url.Parse(in.Path)
	if err != nil || !strings.HasPrefix(in.Path, "/") || path.Host != "" || strings.ContainsAny(in.Path, " \t\r\n\\") {
		report("path", lang.T("路徑「{path}」格式錯誤，格式例如 /api", in.Path))
		path = &url.URL{Path: "/"}
	}
	if !slices.Contains(benchMethods, in.Method) {
		report("method", lang.T("「{what}」不是可以選的值", in.Method))
	}
	if in.Body != "" && (in.Method == "GET" || in.Method == "HEAD") {
		report("body", lang.T("{method}不能包含內容", in.Method))
	}
	if in.Clients < 1 || in.Clients > s.BenchClients {
		report("clients", lang.T("連線數必須介於 1 到{most}", s.BenchClients))
	}
	longest, _ := config.ParseDuration(s.BenchTime) // 存進來時檢查過了
	timeout, _ := config.ParseDuration(s.BenchTimeout)
	last, err := config.ParseDuration(in.Time) // 0 是不限時間
	right := err == nil && (last >= 100*time.Millisecond || (last == 0 && longest == 0))
	if longest > 0 && (!right || last > longest) {
		report("time", lang.T("最多{most}，例如 10s", s.BenchTime))
	} else if !right {
		report("time", lang.T("時間格式錯誤：「{what}」", in.Time))
	}
	if in.Count < 0 || in.Count > math.MaxInt32 {
		report("count", lang.T("請求數必須介於 1 到{most}", math.MaxInt32))
	}
	if in.Rate < 0 || in.Rate > benchFastest {
		report("rate", lang.T("請求數必須介於 1 到{most}", benchFastest))
	}
	if len(ps) > 0 {
		return nil, ps
	}

	address, tlsConfig := net.JoinHostPort("127.0.0.1", strconv.Itoa(e.HTTPSPort)), &tls.Config{ServerName: host, RootCAs: x509.NewCertPool()}
	if plain {
		address, tlsConfig = net.JoinHostPort("127.0.0.1", strconv.Itoa(e.HTTPPort)), nil
	} else {
		root, err := e.RootCert()
		if err != nil {
			return nil, err
		}
		tlsConfig.RootCAs.AppendCertsFromPEM(root)
		if _, ok := e.loadCert(site.Options.Cert); ok { // 使用者自己的憑證不是 DevDomain 簽的，也要認得
			own, err := os.ReadFile(e.ownFiles(site.Options.Cert).Cert)
			if err != nil {
				return nil, err
			}
			tlsConfig.RootCAs.AppendCertsFromPEM(own)
		}
	}
	full := site.URL(host, e.ports()) + path.RequestURI()
	b := &Bench{e: e, here: e.Here(), keep: s.BenchKeep, Live: &bench.Live{}}
	b.Plan = bench.Plan{URL: mask.Text(full), Host: host, Path: mask.Text(path.RequestURI()), Method: in.Method, Clients: in.Clients, Seconds: last.Seconds(), Count: in.Count, Rate: in.Rate, Body: len(in.Body)}
	b.way = bench.Way{
		Address: address, URL: full, TLS: tlsConfig, HTTP2: !slices.Contains(s.Protocols, "h1"), Body: in.Body, Timeout: timeout,
		Header: http.Header{caddy.BenchHeader: {e.benchToken}, "User-Agent": {"DevDomain"}, "Accept": {"*/*"}, "Accept-Encoding": {"gzip, br, zstd"}},
	}
	if in.Body != "" {
		b.way.Header.Set("Content-Type", cmp.Or(in.Type, "application/json"))
	}
	return b, nil
}

// benchSite 找出是哪一筆網域。自動偵測的專案沒有存過，回傳預設的設定。
func benchSite(c config.Config, name string) (config.Site, string, error) {
	host, err := config.NormalizeDomain(name)
	switch {
	case err != nil:
		return config.NewSite(), "", err
	case strings.HasPrefix(host, "*"):
		return config.NewSite(), "", lang.T("請填寫完整網域，例如 shop.localhost")
	case host == config.ReservedDomain:
		return config.NewSite(), "", lang.T("{domain}是 DevDomain 保留的網域，請使用其他名稱", host)
	}
	_, parent, _ := strings.Cut(host, ".")
	for _, want := range []string{host, "*." + parent} {
		for _, s := range c.Sites {
			if !slices.Contains(s.Domains, want) {
				continue
			}
			if s.Options.Username != "" || s.Options.AuthURL != "" {
				return s, "", lang.T("{domain}需要登入，請先在「設定」的「登入」停用後再測試", host)
			}
			return s, host, nil
		}
	}
	if !strings.HasSuffix(host, ".localhost") {
		return config.NewSite(), "", lang.T("{domain}不是 DevDomain 的網域，無法測試", host)
	}
	return config.NewSite(), host, nil
}

// try 先送一次。打不開的、會送到公開網站的，不能量。
func (b *Bench) try(ctx context.Context) error {
	a := b.way.Try(ctx, b.Plan.Method)
	if a.Status == 0 {
		return lang.T("{address}沒有回應：{why}", b.Plan.URL, cause(a.Why))
	}
	if page := a.Header.Get("X-Devdomain-Page"); page != "" { // 量提示頁沒有意義
		return lang.T("目前無法測試{address}：{why}", b.Plan.URL, cmp.Or(accesslog.Request{Page: page}.Why(), lang.T("目標沒有回應")))
	}
	target := b.served(a.Header)
	if public(target) {
		return lang.T("{address}會送往{target}。僅能測試這台電腦和同一個網路中的伺服器，不能對外部網站大量送出請求", b.Plan.URL, target)
	}
	b.Target = target
	return nil
}

func cause(err error) error {
	var outer *url.Error
	if errors.As(err, &outer) { // 不要再寫一次網址，裡面可能有 token
		return outer.Err
	}
	return err
}

// served 是接到哪裡，寫法跟連線記錄一樣。
func (b *Bench) served(h http.Header) string {
	return b.here.Served(h.Get(caddy.BenchHeader), h.Get(control.ServedHeader)).Target
}

// public 是不是公開的網站。沒有點的名稱（例如 container 的名稱）和自己網路裡的 IP 不算。
func public(target string) bool {
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		return false // 不是轉出去的，或 DevDomain 自己回答的
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast()
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return strings.Contains(host, ".") && !slices.ContainsFunc([]string{".localhost", ".internal", ".local", ".test"}, func(s string) bool { return strings.HasSuffix(host, s) })
}

// Do 開始量，量完存起來。ctx 結束就停，留下到目前為止的。一次都沒有結果就不存。
func (b *Bench) Do(ctx context.Context) (bench.Result, error) {
	defer b.Close()
	r := b.way.Run(ctx, b.Plan, b.Live, func(a bench.Answer) (lost, away bool) {
		return a.Header.Get("X-Devdomain-Page") != "", public(b.served(a.Header))
	})
	r.Target = b.Target
	if r.Sent == 0 {
		return r, nil
	}
	return b.e.benchBook().Add(r, b.keep)
}
