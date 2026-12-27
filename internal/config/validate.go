package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/mask"
)

// Problem 指出哪一筆網域的哪個欄位有問題。Site 空白代表是整體設定。
type Problem struct {
	Site    string `json:"site"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type Problems []Problem

func (p Problems) Error() string {
	lines := make([]string, len(p))
	for i, x := range p {
		lines[i] = x.Message
	}
	return strings.Join(lines, "\n")
}

// Ports 是 DevDomain 自己佔用的 port，目標不能指到前兩個，不然會繞回自己。
type Ports struct{ HTTP, HTTPS, UI int }

var (
	labelRE    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	digitsRE   = regexp.MustCompile(`^[0-9]+$`)
	pathRE     = regexp.MustCompile(`^/[A-Za-z0-9\-._~!$&'()+,;=:@%/]+$`)
	durationRE = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?(ms|s|m|h|d))+$`)
	sizeRE     = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)(B|KB|MB|GB|KIB|MIB|GIB)?$`)
	headerRE   = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
	hostRE     = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
	dayPartRE  = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)d`)
)

var (
	Balances  = []string{"random", "round_robin", "first", "least_conn", "ip_hash", "cookie"}
	LogLevels = []string{"DEBUG", "INFO", "WARN", "ERROR"}
	protocols = []string{"h1", "h2", "h3"}
)

func NormalizeDomain(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if host, port, ok := strings.Cut(s, ":"); ok && (port == "" || digitsRE.MatchString(port)) {
		s = host
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" {
		return "", errors.New("還沒填網域")
	}
	for _, r := range s {
		if r > 127 {
			return "", fmt.Errorf("「%s」不能用。網域只能用英文、數字和 -", s)
		}
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return "", fmt.Errorf("「%s」是 IP，這裡要填網域，例如 shop.localhost", s)
	}
	if s != "localhost" && s != "*" && !strings.Contains(strings.TrimPrefix(s, "*."), ".") {
		s += defaultSuffix
	}
	labels := strings.Split(s, ".")
	for i, l := range labels {
		if i == 0 && l == "*" && len(labels) > 1 {
			continue
		}
		if !labelRE.MatchString(l) {
			return "", fmt.Errorf("「%s」不能用。網域只能用英文、數字和 -", s)
		}
	}
	if len(s) > 253 {
		return "", errors.New("網域太長了，最多 253 個字")
	}
	return s, nil
}

// Target 是開發 server 的位置。
type Target struct {
	Host   string
	Port   int
	Scheme string // 使用者有寫 http:// 或 https:// 才有值
	Local  bool   // 在使用者的電腦上，不是別台主機
}

func (t Target) String() string {
	return net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
}

var schemes = map[string]string{"http": "http", "https": "https", "h2c": "h2c", "ws": "http", "wss": "https"}

func ParseTarget(raw string) (Target, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return Target{}, errors.New("還沒填目標，例如 localhost:5173")
	}
	var t Target
	if scheme, rest, ok := strings.Cut(s, "://"); ok {
		mapped, known := schemes[scheme]
		if !known {
			return Target{}, fmt.Errorf("目標不支援 %s://，請用 http 或 https", scheme)
		}
		t.Scheme, s = mapped, rest
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		if extra := s[i:]; extra != "/" {
			return Target{}, fmt.Errorf("目標不能帶路徑（%s）。要依路徑分開，請加路徑規則", extra)
		}
		s = s[:i]
	}

	host, port := s, ""
	switch {
	case digitsRE.MatchString(s):
		host, port = "localhost", s
	case strings.HasPrefix(s, ":"):
		host, port = "localhost", s[1:]
	default:
		if h, p, err := net.SplitHostPort(s); err == nil {
			host, port = h, p
		} else {
			host = strings.Trim(s, "[]")
		}
	}

	if ip, err := netip.ParseAddr(host); err == nil {
		t.Local = ip.IsLoopback() || ip.IsUnspecified()
	} else if !hostRE.MatchString(host) {
		return Target{}, fmt.Errorf("「%s」不是正確的目標，要像 localhost:5173 這樣", strings.TrimSpace(raw))
	} else {
		t.Local = slices.Contains([]string{"localhost", "host.docker.internal", "host.containers.internal"}, host)
	}
	if t.Local {
		host = "localhost"
	}
	t.Host = host

	if port == "" && !t.Local {
		port = map[string]string{"http": "80", "https": "443"}[t.Scheme]
	}
	if port == "" {
		return Target{}, fmt.Errorf("目標要寫 port，例如 %s:5173", host)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return Target{}, fmt.Errorf("port %s 不對，要在 1 到 65535 之間", port)
	}
	t.Port = n
	return t, nil
}

// Normalize 把使用者貼進來的各種寫法整理成同一種。看不懂的原樣留著，交給 Validate 報錯。
func Normalize(c *Config) {
	c.Schema = SchemaVersion
	c.Settings.normalize()
	if c.Sites == nil {
		c.Sites = []Site{}
	}
	for i := range c.Sites {
		c.Sites[i].normalize()
	}
}

func (s *Site) normalize() {
	s.Name = strings.TrimSpace(s.Name)
	domains := []string{}
	for _, d := range s.Domains {
		if strings.TrimSpace(d) == "" {
			continue
		}
		if fixed, err := NormalizeDomain(d); err == nil {
			d = fixed
		}
		if !slices.Contains(domains, d) {
			domains = append(domains, d)
		}
	}
	s.Domains = domains
	s.Action.normalize()
	if s.Rules == nil {
		s.Rules = []Rule{}
	}
	for i := range s.Rules {
		r := &s.Rules[i]
		r.Path = normalizePath(r.Path)
		r.Action.normalize()
	}
	s.Options.normalize()
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimSuffix(strings.TrimSuffix(p, "*"), "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func (a *Action) normalize() {
	if a.Type == "" {
		a.Type = TypeProxy
	}
	targets, scheme := []string{}, ""
	for _, raw := range a.Targets {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		t, err := ParseTarget(raw)
		// 混用不同協定時留著原本的寫法，Validate 才看得出來。
		if err == nil && (t.Scheme == "" || scheme == "" || t.Scheme == scheme) {
			raw = t.String()
			if t.Scheme != "" {
				scheme = t.Scheme
			}
		}
		if !slices.Contains(targets, raw) {
			targets = append(targets, raw)
		}
	}
	a.Targets = targets
	if scheme != "" {
		a.Scheme = scheme
	}
	if a.Scheme == "" {
		a.Scheme = "http"
	}

	a.Folder = strings.Trim(strings.ReplaceAll(strings.TrimSpace(a.Folder), `\`, "/"), "/")

	a.RedirectTo = strings.TrimSpace(a.RedirectTo)
	if a.RedirectTo != "" && !strings.HasPrefix(a.RedirectTo, "/") && !strings.Contains(a.RedirectTo, "://") {
		a.RedirectTo = "https://" + a.RedirectTo
	}
	if a.RedirectCode == 0 {
		a.RedirectCode = 302
	}
	if a.Status == 0 {
		a.Status = 200
	}
	a.ContentType = strings.TrimSpace(a.ContentType)
	if a.ContentType == "" {
		a.ContentType = NewAction().ContentType
	}
	a.Body = strings.ReplaceAll(a.Body, "\r\n", "\n")
}

func (o *Options) normalize() {
	for _, d := range []*string{&o.DialTimeout, &o.ResponseTimeout, &o.StreamCloseDelay} {
		*d = tidyDuration(*d)
	}
	o.MaxBody = tidySize(o.MaxBody)
	o.HostHeaderValue = strings.TrimSpace(o.HostHeaderValue)
	o.Username = strings.TrimSpace(o.Username)
	if o.Username == "" {
		o.PasswordHash = ""
	}
	origins := []string{}
	for _, v := range o.CORSOrigins {
		if v = strings.TrimSuffix(strings.TrimSpace(v), "/"); v != "" && !slices.Contains(origins, v) {
			origins = append(origins, v)
		}
	}
	o.CORSOrigins = origins
	o.RequestHeaders = tidyHeaders(o.RequestHeaders)
	o.ResponseHeaders = tidyHeaders(o.ResponseHeaders)
	o.Custom = tidyBlock(o.Custom)
}

func (s *Settings) normalize() {
	for _, d := range []*string{&s.ReadHeaderTimeout, &s.ReadBodyTimeout, &s.WriteTimeout, &s.IdleTimeout, &s.GracePeriod, &s.CertLifetime, &s.IntermediateLifetime} {
		*d = tidyDuration(*d)
	}
	s.MaxHeaderSize = tidySize(s.MaxHeaderSize)
	s.LogMaxSize = tidySize(s.LogMaxSize)
	s.LogLevel = strings.ToUpper(strings.TrimSpace(s.LogLevel))
	s.CAName = strings.TrimSpace(s.CAName)
	s.HostAddress = strings.TrimSpace(s.HostAddress)
	s.GlobalOptions = tidyBlock(s.GlobalOptions)
	s.ExtraCaddyfile = tidyBlock(s.ExtraCaddyfile)
	picked := []string{}
	for _, p := range protocols {
		if slices.Contains(s.Protocols, p) {
			picked = append(picked, p)
		}
	}
	s.Protocols = picked
}

func tidyDuration(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}
func tidySize(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

func tidyBlock(s string) string {
	return strings.Trim(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func tidyHeaders(in []HeaderRule) []HeaderRule {
	out := []HeaderRule{}
	for _, h := range in {
		h.Name = strings.TrimSpace(h.Name)
		if h.Op == "" {
			h.Op = "set"
		}
		if h.Op == "remove" { // 改成移除之前填的內容。編輯畫面看不到，留著會跟著匯出
			h.Value = ""
		}
		if h.Name == "" && h.Value == "" {
			continue
		}
		out = append(out, h)
	}
	return out
}

// Validate 檢查整份設定。呼叫前要先 Normalize。
func Validate(c Config, ports Ports) Problems {
	var ps Problems
	validateSettings(c.Settings, func(field, msg string) {
		ps = append(ps, Problem{Field: "settings." + field, Message: msg})
	})
	owner := map[string]string{}
	for _, s := range c.Sites {
		report := func(field, msg string) {
			ps = append(ps, Problem{Site: s.ID, Field: field, Message: msg})
		}
		if len(s.Domains) == 0 {
			report("domains", "還沒填網域")
		}
		for _, d := range s.Domains {
			if _, err := NormalizeDomain(d); err != nil {
				report("domains", err.Error())
				continue
			}
			if d == ReservedDomain {
				report("domains", d+" 是 DevDomain 自己要用的，請換一個")
				continue
			}
			if other, taken := owner[d]; taken {
				report("domains", fmt.Sprintf("%s 已經用在「%s」", d, other))
				continue
			}
			owner[d] = s.Title()
		}
		if len([]rune(s.Name)) > 60 {
			report("name", "名稱最多 60 個字")
		}
		validateAction(s.Action, ports, report)
		seen := map[string]bool{}
		for i, r := range s.Rules {
			prefix := fmt.Sprintf("rules[%d].", i)
			switch {
			case r.Path == "/":
				report(prefix+"path", "還沒填路徑，例如 /api")
			case !pathRE.MatchString(r.Path):
				report(prefix+"path", fmt.Sprintf("路徑「%s」不能用，要像 /api 這樣", r.Path))
			case seen[r.Path]:
				report(prefix+"path", fmt.Sprintf("路徑 %s 重複了", r.Path))
			}
			seen[r.Path] = true
			validateAction(r.Action, ports, func(field, msg string) { report(prefix+field, msg) })
		}
		validateOptions(s.Options, s.Paused, func(field, msg string) { report("options."+field, msg) })
	}
	return ps
}

func validateAction(a Action, ports Ports, report func(field, msg string)) {
	switch a.Type {
	case TypeProxy:
		if len(a.Targets) == 0 {
			report("targets", "還沒填目標，例如 localhost:5173")
			return
		}
		for _, raw := range a.Targets {
			t, err := ParseTarget(raw)
			if err != nil {
				report("targets", err.Error())
				return
			}
			if t.Scheme != "" && t.Scheme != a.Scheme {
				report("targets", "同一組目標要用同一種協定，不能混用 http 和 https")
				return
			}
			if t.Local && (t.Port == ports.HTTP || t.Port == ports.HTTPS) {
				report("targets", fmt.Sprintf("%s 是 DevDomain 自己的 port，會繞回自己", t))
				return
			}
		}
		if !slices.Contains([]string{"http", "https", "h2c"}, a.Scheme) {
			report("scheme", "協定要選 http 或 https")
		}
	case TypeFiles:
		if clean := path.Clean("/" + a.Folder); strings.Trim(clean, "/") != a.Folder || strings.ContainsAny(a.Folder, "\n\x00") {
			report("folder", "資料夾只能選 sites 裡面的")
		}
	case TypeRedirect:
		if a.RedirectTo == "" {
			report("redirectTo", "還沒填要轉去哪裡")
		} else if u, err := url.Parse(a.RedirectTo); err != nil || strings.ContainsAny(a.RedirectTo, " \n") || (u.Host == "" && !strings.HasPrefix(a.RedirectTo, "/")) {
			report("redirectTo", "網址不對，要像 https://shop.localhost 這樣")
		}
		if !slices.Contains([]int{301, 302, 307, 308}, a.RedirectCode) {
			report("redirectCode", "轉址代碼要選 301、302、307 或 308")
		}
	case TypeRespond:
		if a.Status < 200 || a.Status > 599 {
			report("status", "狀態碼要在 200 到 599 之間")
		}
		if strings.ContainsAny(a.ContentType, "\n\r") {
			report("contentType", "內容類型不能換行")
		}
	default:
		report("type", "類型不對")
	}
}

// paused 的還沒啟動，密碼和 token 可以先不填，例如剛從匯出檔匯入的。
func validateOptions(o Options, paused bool, report func(field, msg string)) {
	oneOf := func(field, value string, allowed ...string) {
		if !slices.Contains(allowed, value) {
			report(field, fmt.Sprintf("「%s」不是可以選的值", value))
		}
	}
	oneOf("https", o.HTTPS, HTTPSRedirect, HTTPSBoth, HTTPSOff)
	oneOf("minTLS", o.MinTLS, "", "tls1.2", "tls1.3")
	oneOf("hostHeader", o.HostHeader, HostAuto, HostKeep, HostTarget, HostCustom)
	oneOf("verifyTarget", o.VerifyTarget, VerifyAuto, VerifyOn, VerifyOff)
	oneOf("balance", o.Balance, Balances...)
	if o.HostHeader == HostCustom && (o.HostHeaderValue == "" || strings.ContainsAny(o.HostHeaderValue, " \n\t")) {
		report("hostHeaderValue", "還沒填要傳的 Host，例如 localhost:5173")
	}
	checkDuration(report, "dialTimeout", o.DialTimeout)
	checkDuration(report, "responseTimeout", o.ResponseTimeout)
	checkDuration(report, "streamCloseDelay", o.StreamCloseDelay)
	checkSize(report, "maxBody", o.MaxBody)
	if o.CORS {
		for _, v := range o.CORSOrigins {
			u, err := url.Parse(v)
			if err != nil || u.Host == "" || u.Path != "" || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(v, " \n") {
				report("corsOrigins", fmt.Sprintf("「%s」不對，要像 https://shop.localhost 這樣", v))
				break
			}
		}
	}
	checkHeaders(report, "requestHeaders", o.RequestHeaders, paused)
	checkHeaders(report, "responseHeaders", o.ResponseHeaders, paused)
	if o.Username != "" {
		if strings.ContainsAny(o.Username, " :\n\t") {
			report("username", "帳號不能有空白或冒號")
		}
		if o.PasswordHash == "" && !paused {
			report("password", "還沒設定密碼")
		}
	}
}

func checkHeaders(report func(field, msg string), field string, headers []HeaderRule, paused bool) {
	for i, h := range headers {
		at := fmt.Sprintf("%s[%d].", field, i)
		if !headerRE.MatchString(h.Name) {
			report(at+"name", fmt.Sprintf("標頭名稱「%s」不能用，要像 X-Debug 這樣", h.Name))
		}
		if strings.ContainsAny(h.Value, "\r\n") {
			report(at+"value", "標頭內容不能換行")
		}
		if h.Value == mask.Secret && !paused {
			report(at+"value", fmt.Sprintf("「%s」的內容不會匯出，要重新填", h.Name))
		}
		if !slices.Contains([]string{"set", "add", "remove"}, h.Op) {
			report(at+"op", "標頭的動作要選設定、新增或移除")
		}
	}
}

func validateSettings(s Settings, report func(field, msg string)) {
	if len(s.Protocols) == 0 {
		report("protocols", "至少要選一種通訊協定")
	}
	checkDuration(report, "readHeaderTimeout", s.ReadHeaderTimeout)
	checkDuration(report, "readBodyTimeout", s.ReadBodyTimeout)
	checkDuration(report, "writeTimeout", s.WriteTimeout)
	checkDuration(report, "idleTimeout", s.IdleTimeout)
	checkDuration(report, "gracePeriod", s.GracePeriod)
	checkSize(report, "maxHeaderSize", s.MaxHeaderSize)

	if s.CAName == "" || len([]rune(s.CAName)) > 60 || strings.ContainsAny(s.CAName, "\n\r") {
		report("caName", "憑證名稱要填 1 到 60 個字")
	}
	leaf, leafOK := requireDuration(report, "certLifetime", s.CertLifetime)
	middle, middleOK := requireDuration(report, "intermediateLifetime", s.IntermediateLifetime)
	if leafOK && middleOK && leaf >= middle {
		report("certLifetime", "網站憑證的有效時間要比中繼憑證短")
	}

	if !slices.Contains(LogLevels, s.LogLevel) {
		report("logLevel", "記錄等級要選 DEBUG、INFO、WARN 或 ERROR")
	}
	if m := sizeRE.FindStringSubmatch(s.LogMaxSize); m == nil || strings.Trim(m[1], "0.") == "" {
		report("logMaxSize", "大小要像 5MB 這樣，而且不能是 0")
	}
	if s.LogKeep < 1 || s.LogKeep > 100 {
		report("logKeep", "保留份數要在 1 到 100 之間")
	}
	if s.HistoryKeep < 1 || s.HistoryKeep > 1000 {
		report("historyKeep", "保留筆數要在 1 到 1000 之間")
	}
	if s.UpdateCheckHours < 0 || s.UpdateCheckHours > 24*30 {
		report("updateCheckHours", "間隔要在 0 到 720 小時之間，0 代表不檢查")
	}
	if s.HostAddress != "" {
		if _, err := netip.ParseAddr(s.HostAddress); err != nil && !hostRE.MatchString(strings.ToLower(s.HostAddress)) {
			report("hostAddress", "位址要像 192.168.127.254 或 host.docker.internal 這樣")
		}
	}
}

func checkDuration(report func(field, msg string), field, value string) {
	if value != "" && !durationRE.MatchString(value) {
		report(field, "時間要像 30s、5m、1h 這樣")
	}
}

func requireDuration(report func(field, msg string), field, value string) (time.Duration, bool) {
	d, err := ParseDuration(value)
	if err != nil || d <= 0 {
		report(field, "時間要像 12h、7d 這樣，而且不能是 0")
		return 0, false
	}
	return d, true
}

func checkSize(report func(field, msg string), field, value string) {
	if value != "" && !sizeRE.MatchString(value) {
		report(field, "大小要像 10MB、512KB 這樣")
	}
}

// ParseSize 把 5MB 這種寫法換成幾個 byte。跟 Caddy 一樣，MB 是 1000 的倍數，MiB 是 1024 的倍數。
func ParseSize(s string) (int64, error) {
	m := sizeRE.FindStringSubmatch(tidySize(s))
	if m == nil {
		return 0, fmt.Errorf("大小格式不對：%q", s)
	}
	n, err := strconv.ParseFloat(m[1], 64)
	unit := map[string]float64{"": 1, "B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30}[m[2]]
	return int64(n * unit), err
}

// ParseDuration 比標準函式庫多認得 d（天），跟 Caddy 的寫法一致。
func ParseDuration(s string) (time.Duration, error) {
	if !durationRE.MatchString(s) {
		return 0, fmt.Errorf("時間格式不對：%q", s)
	}
	hours := dayPartRE.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseFloat(strings.TrimSuffix(m, "d"), 64)
		return strconv.FormatFloat(n*24, 'f', -1, 64) + "h"
	})
	return time.ParseDuration(hours)
}
