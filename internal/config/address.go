package config

import (
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/lang"
)

var (
	labelRE  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	digitsRE = regexp.MustCompile(`^[0-9]+$`)
	hostRE   = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
	driveRE  = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

// isAbsolute 是電腦上的完整位置，不是 sites 裡面的。
func isAbsolute(folder string) bool {
	return strings.HasPrefix(folder, "/") || driveRE.MatchString(folder)
}

// onNetwork 是別台電腦分享的資料夾，打開時 Windows 會把登入資訊送過去。
func onNetwork(folder string) bool {
	return strings.HasPrefix(folder, `\\`) || strings.HasPrefix(folder, "//")
}

// normalizeFolder 整理資料夾的位置。檔案總管的「複製路徑」會加引號。
func normalizeFolder(raw string) string {
	s := strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), `"`))
	switch {
	case onNetwork(s): // 留著原本的寫法，Validate 才說得出原因
		return s
	case driveRE.MatchString(s):
		s = strings.ReplaceAll(s, "/", `\`)
		return s[:3] + strings.Trim(s[3:], `\`)
	case strings.HasPrefix(s, "/"):
		return "/" + strings.Trim(s, "/")
	}
	return strings.Trim(strings.ReplaceAll(s, `\`, "/"), "/")
}

// NormalizeDomain 把貼進來的網址或名稱整理成網域。沒寫結尾就補上 .localhost。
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
		return "", lang.T("尚未填寫網域")
	}
	for _, r := range s {
		if r > 127 {
			return "", lang.T("「{what}」格式錯誤。網域僅能使用英文、數字和 -", s)
		}
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return "", lang.T("「{what}」是 IP，請填寫網域，例如 shop.localhost", s)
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
			return "", lang.T("「{what}」格式錯誤。網域僅能使用英文、數字和 -", s)
		}
	}
	if len(s) > 253 {
		return "", lang.T("網域過長，最多 253 個字")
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

// Through 是要先請 devdomain-host 連的 port：只有一個目標、在這台電腦上、用 http。
// server 只開在 ::1 時，container 自己連不到。
func (a Action) Through() (port int, ok bool) {
	active := a.Active()
	if a.Type != TypeProxy || a.Scheme != "http" || len(active) != 1 {
		return 0, false
	}
	t, err := ParseTarget(active[0])
	return t.Port, err == nil && t.Local
}

func (t Target) String() string {
	return net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
}

// Public 是外部的正式網域。container 名稱和 IP 不算。
func (t Target) Public() bool {
	_, err := netip.ParseAddr(t.Host)
	return err != nil && strings.Contains(t.Host, ".")
}

var schemes = map[string]string{"http": "http", "https": "https", "h2c": "h2c", "ws": "http", "wss": "https"}

func ParseTarget(raw string) (Target, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return Target{}, lang.T("尚未填寫目標，例如 localhost:5173")
	}
	var t Target
	if scheme, rest, ok := strings.Cut(s, "://"); ok {
		mapped, known := schemes[scheme]
		if !known {
			return Target{}, lang.T("目標不支援{scheme}://，請使用 http 或 https", scheme)
		}
		t.Scheme, s = mapped, rest
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		if extra := s[i:]; extra != "/" {
			return Target{}, lang.T("目標不能包含路徑（{extra}）。如需依路徑設定，請新增路徑規則", extra)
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
		return Target{}, lang.T("目標「{what}」格式錯誤，格式例如 localhost:5173", strings.TrimSpace(raw))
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
		return Target{}, lang.T("目標必須包含 port，例如{host}:5173", host)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return Target{}, lang.T("port {port}超出範圍，必須介於 1 到 65535", port)
	}
	t.Port = n
	return t, nil
}
