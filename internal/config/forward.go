package config

import (
	"encoding/json"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/lang"
)

// 轉送的協定。
const (
	TCP = "tcp"
	UDP = "udp"
)

// 轉送要不要加密。
const (
	TLSOff      = "off"
	TLSOn       = "on"
	TLSPostgres = "postgres" // 先問一句，對方說好才開始加密
)

// 連上目標之後，先說真正的來源是誰。
const (
	ProxyOff = "off"
	ProxyV1  = "v1"
	ProxyV2  = "v2"
)

// 每筆轉送可以選的值。
var (
	Protocols       = []string{TCP, UDP}
	ForwardBalances = []string{"first", "round_robin", "random", "least_conn", "ip_hash"}
	TLSModes        = []string{TLSOff, TLSOn, TLSPostgres}
	ProxyVersions   = []string{ProxyOff, ProxyV1, ProxyV2}
)

// Forward 把這台電腦的一個 port 接到別的地方。
type Forward struct {
	ID       string         `json:"id"`
	Rev      int            `json:"rev"`
	Name     string         `json:"name"`
	Protocol string         `json:"protocol"`
	Port     int            `json:"port"`
	Targets  []string       `json:"targets"`
	Paused   bool           `json:"paused"`
	Options  ForwardOptions `json:"options"`
}

type ForwardOptions struct {
	Balance       string   `json:"balance"`
	RetryAfter    string   `json:"retryAfter"` // 連不到的目標多久之後再試
	DialTimeout   string   `json:"dialTimeout"`
	IdleTimeout   string   `json:"idleTimeout"` // 空白的話，TCP 不限，UDP 用 UDPIdle
	MaxConns      int      `json:"maxConns"`    // 0 是不限
	Delay         string   `json:"delay"`
	Allow         []string `json:"allow"`
	ProxyProtocol string   `json:"proxyProtocol"`

	TLS          string `json:"tls"` // 收進來的
	CertDomain   string `json:"certDomain"`
	TargetTLS    string `json:"targetTLS"` // 連到目標的
	VerifyTarget string `json:"verifyTarget"`

	SSH string `json:"ssh"` // 透過哪台主機，例如 me@bastion:2222
}

// UDPIdle 是 UDP 沒有填閒置時間時用的。UDP 不會說什麼時候結束，一定要有。
const UDPIdle = time.Minute

func NewForward() Forward {
	return Forward{
		Protocol: TCP, Targets: []string{},
		Options: ForwardOptions{
			Balance: ForwardBalances[0], RetryAfter: "10s", DialTimeout: "5s", MaxConns: 1000, Allow: []string{},
			ProxyProtocol: ProxyOff, TLS: TLSOff, TargetTLS: TLSOff, VerifyTarget: VerifyAuto,
		},
	}
}

func (f *Forward) UnmarshalJSON(b []byte) error {
	type plain Forward
	v := plain(NewForward())
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*f = Forward(v)
	return nil
}

// Address 是程式要連的位址。
func (f Forward) Address() string { return "localhost:" + strconv.Itoa(f.Port) }

// Title 是畫面和訊息裡稱呼這一筆的名字。
func (f Forward) Title() string {
	if f.Name != "" {
		return f.Name
	}
	return f.Address()
}

// Secure 是要不要準備憑證。
func (f Forward) Secure() bool { return f.Options.TLS != TLSOff }

// schemePorts 是貼上連線字串時，沒有寫 port 要用哪一個。
var schemePorts = map[string]string{
	"postgres": "5432", "postgresql": "5432", "mysql": "3306", "mariadb": "3306", "redis": "6379", "rediss": "6379", "mongodb": "27017",
	"amqp": "5672", "amqps": "5671", "mqtt": "1883", "mqtts": "8883", "nats": "4222", "ldap": "389", "ldaps": "636", "http": "80", "https": "443",
}

// ParseEndpoint 讀「主機:port」。貼上整串連線字串也可以，只留主機和 port，帳號密碼不會存下來。
func ParseEndpoint(raw string) (Target, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	scheme := ""
	if a, b, ok := strings.Cut(s, "://"); ok {
		scheme, s = a, b
	}
	s = s[strings.LastIndexByte(s, '@')+1:]
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if port := schemePorts[scheme]; port != "" && s != "" {
		if _, _, err := net.SplitHostPort(s); err != nil {
			s = net.JoinHostPort(strings.Trim(s, "[]"), port)
		}
	}
	if s == "" {
		return Target{}, lang.T("還沒填目標，例如 localhost:5432")
	}
	return ParseTarget(s)
}

// sshRE 名稱和主機都不能從 - 開始，不然會變成 ssh 的選項。
var sshRE = regexp.MustCompile(`^(?:([A-Za-z0-9_][A-Za-z0-9._+-]*)@)?([A-Za-z0-9][A-Za-z0-9._-]*)(?::([0-9]{1,5}))?$`)

// ParseSSH 讀「使用者@主機:port」。沒有寫的 user 是空白、port 是 0，照 ssh 自己的設定。
func ParseSSH(raw string) (user, host string, port int, err error) {
	m := sshRE.FindStringSubmatch(raw)
	if m != nil {
		port, _ = strconv.Atoi(m[3])
	}
	if m == nil || (m[3] != "" && (port < 1 || port > 65535)) {
		return "", "", 0, lang.T("「{what}」不對，要像 me@bastion.example.com 這樣", raw)
	}
	return m[1], m[2], port, nil
}

// parseAllow 讀來源的範圍。只寫一個位址也可以。
func parseAllow(raw string) (netip.Prefix, error) {
	if ip, err := netip.ParseAddr(raw); err == nil {
		return ip.Prefix(ip.BitLen())
	}
	p, err := netip.ParsePrefix(raw)
	return p.Masked(), err
}

func (f *Forward) normalize() {
	f.Name = strings.TrimSpace(f.Name)
	f.Protocol = strings.ToLower(strings.TrimSpace(f.Protocol))
	targets := []string{}
	for _, raw := range f.Targets {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		if t, err := ParseEndpoint(raw); err == nil {
			raw = t.String()
		}
		if !slices.Contains(targets, raw) {
			targets = append(targets, raw)
		}
	}
	f.Targets = targets

	o := &f.Options
	for _, d := range []*string{&o.RetryAfter, &o.DialTimeout, &o.IdleTimeout, &o.Delay} {
		*d = tidyDuration(*d)
	}
	for _, choice := range []struct {
		value    *string
		fallback string
	}{{&f.Protocol, TCP}, {&o.Balance, ForwardBalances[0]}, {&o.ProxyProtocol, ProxyOff}, {&o.TLS, TLSOff}, {&o.TargetTLS, TLSOff}, {&o.VerifyTarget, VerifyAuto}} {
		if *choice.value == "" {
			*choice.value = choice.fallback
		}
	}
	allow := []string{}
	for _, raw := range o.Allow {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		if p, err := parseAllow(raw); err == nil {
			raw = p.String()
		}
		if !slices.Contains(allow, raw) {
			allow = append(allow, raw)
		}
	}
	o.Allow = allow
	if d, err := NormalizeDomain(o.CertDomain); err == nil {
		o.CertDomain = d
	} else {
		o.CertDomain = strings.TrimSpace(o.CertDomain)
	}
	o.SSH = strings.TrimSpace(o.SSH)
}

// within 檢查時間有沒有在範圍裡。
func within(report func(field string, msg *lang.Text), field, value, least, most string) {
	d, err := ParseDuration(value)
	low, _ := ParseDuration(least)
	high, _ := ParseDuration(most)
	if err != nil || d < low || d > high {
		report(field, lang.T("要在{min}到{max}之間", least, most))
	}
}

func validateForward(f Forward, ports Ports, report func(field string, msg *lang.Text)) {
	if len([]rune(f.Name)) > 60 {
		report("name", lang.T("名稱最多 60 個字"))
	}
	if !slices.Contains(Protocols, f.Protocol) {
		report("protocol", lang.T("協定要選 TCP 或 UDP"))
	}
	switch {
	case f.Port < 1 || f.Port > 65535:
		report("port", lang.T("port 要在 1 到 65535 之間"))
	case slices.Contains([]int{ports.HTTP, ports.HTTPS, ports.UI}, f.Port):
		report("port", lang.T("{port}是 DevDomain 自己的 port，請換一個", f.Port))
	}
	if len(f.Targets) == 0 {
		report("targets", lang.T("還沒填目標，例如 localhost:5432"))
	}
	for _, raw := range f.Targets {
		if _, err := ParseEndpoint(raw); err != nil {
			report("targets", lang.Wrap(err))
			break
		}
	}
	validateForwardOptions(f, func(field string, msg *lang.Text) { report("options."+field, msg) })
}

func validateForwardOptions(f Forward, report func(field string, msg *lang.Text)) {
	o := f.Options
	for _, x := range []struct {
		field, value string
		allowed      []string
	}{{"balance", o.Balance, ForwardBalances}, {"proxyProtocol", o.ProxyProtocol, ProxyVersions}, {"tls", o.TLS, TLSModes}, {"targetTLS", o.TargetTLS, TLSModes}, {"verifyTarget", o.VerifyTarget, []string{VerifyAuto, VerifyOn, VerifyOff}}} {
		if !slices.Contains(x.allowed, x.value) {
			report(x.field, lang.T("「{what}」不是可以選的值", x.value))
		} else if f.Protocol == UDP && x.field != "balance" && x.field != "verifyTarget" && x.value != TLSOff { // ProxyOff 也是 off
			report(x.field, lang.T("UDP 不能用這一項，只有 TCP 可以"))
		}
	}
	within(report, "dialTimeout", o.DialTimeout, "100ms", "5m")
	within(report, "retryAfter", o.RetryAfter, "0s", "1h")
	if o.IdleTimeout != "" {
		within(report, "idleTimeout", o.IdleTimeout, "1s", "30d")
	}
	if o.Delay != "" {
		within(report, "delay", o.Delay, "0s", "1m")
	}
	if o.MaxConns < 0 || o.MaxConns > 100_000 {
		report("maxConns", lang.T("要在 0 到 100000 之間，0 是不限"))
	}
	for _, raw := range o.Allow {
		if _, err := parseAllow(raw); err != nil {
			report("allow", lang.T("「{what}」不對，要像 172.17.0.0/16 這樣", raw))
			break
		}
	}
	if o.CertDomain != "" && f.Secure() {
		if _, err := NormalizeDomain(o.CertDomain); err != nil {
			report("certDomain", lang.Wrap(err))
		}
	}
	if o.SSH == "" {
		return
	}
	if _, _, _, err := ParseSSH(o.SSH); err != nil {
		report("ssh", lang.Wrap(err))
	} else if f.Protocol == UDP {
		report("ssh", lang.T("UDP 不能用這一項，只有 TCP 可以"))
	}
}

// door 是一個 port。TCP 和 UDP 的 port 是分開的。
type door struct {
	protocol string
	port     int
}

// validateForwards 檢查每一筆，還有彼此會不會搶同一個 port。
func validateForwards(c Config, ports Ports, report func(id, field string, msg *lang.Text)) {
	open := map[door]Forward{}
	for _, f := range c.Forwards {
		at := func(field string, msg *lang.Text) { report(f.ID, field, msg) }
		validateForward(f, ports, at)
		if f.Paused {
			continue
		}
		d := door{f.Protocol, f.Port}
		if other, taken := open[d]; taken {
			at("port", lang.T("{what}已經用在「{other}」", f.Port, other.Title()))
			continue
		}
		if c.Settings.MailOn && d == (door{TCP, c.Settings.MailPort}) {
			at("port", lang.T("{port}正在用來收信", f.Port))
		}
		open[d] = f
	}
	for _, f := range c.Forwards {
		if !f.Paused && loops(f, open) {
			report(f.ID, "targets", lang.T("目標會繞回{address}自己", f.Address()))
		}
	}
	if c.Settings.MailOn && slices.Contains([]int{ports.HTTP, ports.HTTPS, ports.UI}, c.Settings.MailPort) {
		report("", "settings.mailPort", lang.T("{port}是 DevDomain 自己的 port，請換一個", c.Settings.MailPort))
	}
}

// loops 是順著目標一直走，會不會走回自己。
func loops(start Forward, open map[door]Forward) bool {
	seen := map[string]bool{}
	var visit func(f Forward) bool
	visit = func(f Forward) bool {
		if f.Options.SSH != "" { // localhost 是那台主機，不是這台電腦
			return false
		}
		for _, raw := range f.Targets {
			t, err := ParseEndpoint(raw)
			next, ours := open[door{f.Protocol, t.Port}]
			if err != nil || !t.Local || !ours || seen[next.ID] {
				continue
			}
			if next.ID == start.ID {
				return true
			}
			seen[next.ID] = true
			if visit(next) {
				return true
			}
		}
		return false
	}
	return visit(start)
}

// FindForward 用編號、名稱、port 或「port/協定」找是第幾筆。同一個 port 有好幾筆時要用名稱。
func (c Config) FindForward(key string) (int, error) {
	key = strings.TrimPrefix(strings.TrimSpace(key), "localhost:")
	for i, f := range c.Forwards {
		if f.ID == key || (f.Name != "" && strings.EqualFold(f.Name, key)) {
			return i, nil
		}
	}
	var found []int
	for i, f := range c.Forwards {
		if port := strconv.Itoa(f.Port); key == port || strings.EqualFold(key, port+"/"+f.Protocol) {
			found = append(found, i)
		}
	}
	names := make([]string, 0, len(c.Forwards))
	for i, f := range c.Forwards {
		if len(found) == 0 || slices.Contains(found, i) {
			names = append(names, f.Title())
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		return -1, lang.T("{what}有好幾筆，要寫名稱：{names}", key, lang.Join(names))
	case len(names) == 0:
		return -1, lang.T("還沒有任何 port 轉送")
	}
	return -1, lang.T("找不到「{what}」。目前有：{names}", key, lang.Join(names))
}

// KeepMail 收信的那幾個用 old 的，其他的不變。
func (s Settings) KeepMail(old Settings) Settings {
	s.MailOn, s.MailPort, s.MailKeep, s.MailMaxSize, s.MailTLS, s.MailNotify = old.MailOn, old.MailPort, old.MailKeep, old.MailMaxSize, old.MailTLS, old.MailNotify
	return s
}

// goesTo 是資料會送到哪裡、用什麼身分。
func (f Forward) goesTo() string {
	return strings.Join([]string{f.Protocol, strconv.Itoa(f.Port), strings.Join(f.Targets, " "), f.Options.SSH, f.Options.TLS, f.Options.TargetTLS, f.Options.VerifyTarget, f.Options.CertDomain}, "\n")
}

// Same 是不是同一筆：接到同一個地方，或同一個 port 而且名稱一樣。
func (f Forward) Same(x Forward) bool {
	return f.goesTo() == x.goesTo() || (f.Protocol == x.Protocol && f.Port == x.Port && f.Title() == x.Title())
}

// HoldForwards 讓匯入的轉送先暫停。檔案可能是別人給的，程式會把帳密送到檔案寫的主機。
// current 裡正開著一樣的就照舊。暫停中的不算，不然匯入兩次就會自己打開。回傳先暫停了哪些。
func (c *Config) HoldForwards(current Config) []string {
	held := []string{}
	Normalize(c)
	for i := range c.Forwards {
		f := &c.Forwards[i]
		if f.Paused || slices.ContainsFunc(current.Forwards, func(x Forward) bool { return !x.Paused && x.goesTo() == f.goesTo() }) {
			continue
		}
		f.Paused = true
		held = append(held, f.Title())
	}
	return held
}
