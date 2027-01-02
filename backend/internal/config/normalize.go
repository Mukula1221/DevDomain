package config

import (
	"slices"
	"strings"
)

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
	if c.Forwards == nil {
		c.Forwards = []Forward{}
	}
	for i := range c.Forwards {
		c.Forwards[i].normalize()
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
		s.Rules[i].normalize()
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
	a.Shares = tidyShares(targets, a.Shares, ParseTarget)
	if scheme != "" {
		a.Scheme = scheme
	}
	if a.Scheme == "" {
		a.Scheme = "http"
	}

	a.Project, a.Server = strings.TrimSpace(a.Project), strings.TrimSpace(a.Server)
	a.Folder, a.PHPRoot = normalizeFolder(a.Folder), normalizeFolder(a.PHPRoot)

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
	for _, d := range []*string{&o.DialTimeout, &o.ResponseTimeout, &o.StreamCloseDelay, &o.WaitFor, &o.RetryAfter, &o.HealthEvery, &o.HealthTimeout} {
		*d = tidyDuration(*d)
	}
	if o.RetryAfter == "" {
		o.RetryAfter = DefaultOptions().RetryAfter
	}
	if o.DialTimeout == "" {
		o.DialTimeout = DefaultOptions().DialTimeout
	}
	o.BalanceKey = strings.TrimSpace(o.BalanceKey)
	o.FailStatus, o.HealthStatus = tidyStatus(o.FailStatus), tidyStatus(o.HealthStatus)
	if o.HealthPath = strings.TrimSpace(o.HealthPath); o.HealthPath != "" && !strings.HasPrefix(o.HealthPath, "/") {
		o.HealthPath = "/" + o.HealthPath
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
	o.normalizeFilter()
}

func (s *Settings) normalize() {
	for _, d := range []*string{&s.ReadHeaderTimeout, &s.ReadBodyTimeout, &s.WriteTimeout, &s.IdleTimeout, &s.GracePeriod, &s.CertLifetime, &s.IntermediateLifetime, &s.IssuedLifetime, &s.AlertGroup, &s.BenchTime, &s.BenchTimeout} {
		*d = tidyDuration(*d)
	}
	if s.AlertURL = strings.TrimSpace(s.AlertURL); s.AlertTo == "" { // 不用了，就不留著
		s.AlertURL = ""
	}
	if s.AlertOn == nil {
		s.AlertOn = []string{}
	}
	s.MaxHeaderSize = tidySize(s.MaxHeaderSize)
	s.LogMaxSize = tidySize(s.LogMaxSize)
	s.MailMaxSize = tidySize(s.MailMaxSize)
	s.EventMaxSize = tidySize(s.EventMaxSize)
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
	s.normalizeFilter()
}

// tidyStatus 整理好幾個狀態碼，用空白隔開。
func tidyStatus(s string) string {
	return strings.ToLower(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '、' }), " ")) // i18n-ignore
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
