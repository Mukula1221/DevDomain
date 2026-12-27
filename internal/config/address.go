package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	labelRE  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	digitsRE = regexp.MustCompile(`^[0-9]+$`)
	hostRE   = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
)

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

// Through 是要先請 devdomain-host 連的 port：只有一個目標、在這台電腦上、用 http。
// server 只開在 ::1 時，container 自己連不到。
func (a Action) Through() (port int, ok bool) {
	if a.Type != TypeProxy || a.Scheme != "http" || len(a.Targets) != 1 {
		return 0, false
	}
	t, err := ParseTarget(a.Targets[0])
	return t.Port, err == nil && t.Local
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
