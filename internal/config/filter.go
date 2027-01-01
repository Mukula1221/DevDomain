package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"devdomain/internal/mask"
	"devdomain/lang"
)

// 官方版 Caddy 沒有、由 internal/filter 做的功能要用的設定。
// 路徑都是同一種寫法：從頭比對，* 代表任何內容，沒有填就是全部。

// Mock 是一個假回應。符合的請求直接回這個內容，不用問伺服器。
type Mock struct {
	Off     bool     `json:"off"`
	Method  string   `json:"method"` // 空白是全部
	Path    string   `json:"path"`   // 寫了 ? 才會連後面的參數一起比
	Status  int      `json:"status"`
	Headers []Header `json:"headers"`
	Body    string   `json:"body"`
	Base64  bool     `json:"base64"` // 內容不是文字，用 base64 寫
	Delay   string   `json:"delay"`
}

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Replace 是把回應裡的一段文字換掉。
type Replace struct {
	Off   bool   `json:"off"`
	From  string `json:"from"`
	To    string `json:"to"`
	Regex bool   `json:"regex"`
}

// ErrorPage 是某些狀態碼時，換成使用者自己的網頁。
type ErrorPage struct {
	Off    bool   `json:"off"`
	Status string `json:"status"` // 404 或 5xx，好幾個用空白隔開
	Path   string `json:"path"`   // 用網站裡的這一頁，例如 /404.html。空白是用 Body
	Body   string `json:"body"`   // 直接寫的 HTML
}

// 限制次數時怎麼算。
const (
	LimitIP     = "ip"
	LimitHeader = "header"
	LimitAll    = "all"
)

var Limits = []string{LimitIP, LimitHeader, LimitAll}

var (
	patternRE = regexp.MustCompile(`^[/*][^\s]*$`)
	errorRE   = regexp.MustCompile(`^[45]([0-9][0-9]|xx)$`)
)

// ValidMethod 和 ValidHeader 是寫法對不對。
func ValidMethod(name string) bool { return methodRE.MatchString(name) }
func ValidHeader(name string) bool { return headerRE.MatchString(name) }

// Content 是假回應真正的內容。Validate 已經檢查過，解不開的走不到這裡。
func (m Mock) Content() []byte {
	if !m.Base64 {
		return []byte(m.Body)
	}
	b, err := base64.StdEncoding.DecodeString(m.Body)
	if err != nil {
		return nil
	}
	return b
}

// Filtered 是有用到這些功能，請求要經過中間層。
func (o Options) Filtered() bool {
	return o.Network || o.Limit || o.Cache || o.Mirror ||
		slices.ContainsFunc(o.Mocks, func(m Mock) bool { return !m.Off }) || slices.ContainsFunc(o.Replace, func(r Replace) bool { return !r.Off }) ||
		slices.ContainsFunc(o.ErrorPages, func(p ErrorPage) bool { return !p.Off })
}

func (o *Options) normalizeFilter() {
	o.normalizeAuth()
	for _, d := range []*string{&o.NetworkDelay, &o.NetworkJitter, &o.LimitPer, &o.CacheFor, &o.MirrorTimeout} {
		*d = tidyDuration(*d)
	}
	o.NetworkDownload, o.NetworkUpload = tidySize(o.NetworkDownload), tidySize(o.NetworkUpload)
	for _, list := range []*[]string{&o.NetworkPaths, &o.LimitPaths, &o.CachePaths, &o.MirrorPaths} {
		*list = tidyPatterns(*list)
	}
	if o.LimitBy == "" {
		o.LimitBy = LimitIP
	}
	o.LimitHeader = strings.TrimSpace(o.LimitHeader)
	o.MirrorTarget = strings.TrimSpace(o.MirrorTarget)
	if t, err := ParseTarget(o.MirrorTarget); err == nil {
		o.MirrorTarget = t.String()
		if t.Scheme != "" && t.Scheme != "http" {
			o.MirrorTarget = t.Scheme + "://" + o.MirrorTarget
		}
	}
	if o.Replace == nil {
		o.Replace = []Replace{}
	}
	if o.Mocks == nil {
		o.Mocks = []Mock{}
	}
	for i := range o.Mocks {
		o.Mocks[i].normalize()
	}
	if o.ErrorPages == nil {
		o.ErrorPages = []ErrorPage{}
	}
	for i := range o.ErrorPages {
		p := &o.ErrorPages[i]
		p.Status = tidyStatus(p.Status)
		if p.Path = strings.TrimSpace(p.Path); p.Path != "" && p.Path[0] != '/' {
			p.Path = "/" + p.Path
		}
		p.Body = strings.ReplaceAll(p.Body, "\r\n", "\n")
	}
}

func (m *Mock) normalize() {
	if m.Method = strings.ToUpper(strings.TrimSpace(m.Method)); m.Method == "*" {
		m.Method = ""
	}
	m.Path = tidyPattern(m.Path)
	m.Delay = tidyDuration(m.Delay)
	if m.Status == 0 {
		m.Status = 200
	}
	if m.Base64 {
		m.Body = strings.Join(strings.Fields(m.Body), "")
	} else {
		m.Body = strings.ReplaceAll(m.Body, "\r\n", "\n")
	}
	headers := []Header{}
	for _, h := range m.Headers {
		if h.Name = strings.TrimSpace(h.Name); h.Name != "" || h.Value != "" {
			headers = append(headers, h)
		}
	}
	m.Headers = headers
}

func tidyPattern(p string) string {
	if p = strings.TrimSpace(p); p != "" && p[0] != '/' && p[0] != '*' {
		p = "/" + p
	}
	return p
}

func tidyPatterns(in []string) []string {
	out := []string{}
	for _, p := range in {
		if p = tidyPattern(p); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func validateFilter(o Options, s Settings, ports Ports, paused bool, report func(field string, msg *lang.Text)) {
	validateMocks(o.Mocks, s, paused, report)
	validateErrorPages(o.ErrorPages, s, report)

	checkDuration(report, "networkDelay", o.NetworkDelay)
	checkDuration(report, "networkJitter", o.NetworkJitter)
	checkSpeed(report, "networkDownload", o.NetworkDownload)
	checkSpeed(report, "networkUpload", o.NetworkUpload)
	if o.NetworkFail < 0 || o.NetworkFail > 100 {
		report("networkFail", lang.T("比例必須介於 0 到 100"))
	}
	if o.NetworkFailStatus != 0 && (o.NetworkFailStatus < 400 || o.NetworkFailStatus > 599) {
		report("networkFailStatus", lang.T("狀態碼必須介於 400 到 599，0 代表中斷連線"))
	}

	if o.LimitCount < 1 || o.LimitCount > 100_000 {
		report("limitCount", lang.T("次數必須介於 1 到 100000"))
	}
	requireDuration(report, "limitPer", o.LimitPer)
	if !slices.Contains(Limits, o.LimitBy) {
		report("limitBy", lang.T("「{what}」不是可以選的值", o.LimitBy))
	}
	if (o.LimitBy == LimitHeader || o.LimitHeader != "") && !headerRE.MatchString(o.LimitHeader) {
		report("limitHeader", lang.T("標頭名稱「{name}」格式錯誤，格式例如 X-Debug", o.LimitHeader))
	}
	requireDuration(report, "cacheFor", o.CacheFor)

	if o.Mirror || o.MirrorTarget != "" {
		if t, err := ParseTarget(o.MirrorTarget); err != nil {
			report("mirrorTarget", lang.Wrap(err))
		} else if t.Local && (t.Port == ports.HTTP || t.Port == ports.HTTPS) {
			report("mirrorTarget", lang.T("{what}是 DevDomain 使用的 port，會造成循環", t))
		}
	}
	requireDuration(report, "mirrorTimeout", o.MirrorTimeout)

	for field, list := range map[string][]string{"networkPaths": o.NetworkPaths, "limitPaths": o.LimitPaths, "cachePaths": o.CachePaths, "mirrorPaths": o.MirrorPaths} {
		if i := slices.IndexFunc(list, func(p string) bool { return !patternRE.MatchString(p) }); i >= 0 {
			report(field, lang.T("路徑「{path}」格式錯誤，格式例如 /api", list[i]))
		}
	}
	for i, r := range o.Replace {
		at := fmt.Sprintf("replace[%d].from", i)
		if r.From == "" {
			report(at, lang.T("尚未填寫要尋找的文字"))
		} else if _, err := regexp.Compile(r.From); r.Regex && err != nil {
			report(at, lang.T("正規表示式錯誤：{why}", err))
		}
	}
}

func validateErrorPages(pages []ErrorPage, s Settings, report func(field string, msg *lang.Text)) {
	most, err := ParseSize(s.MockSize)
	for i, p := range pages {
		at := fmt.Sprintf("errorPages[%d].", i)
		if codes := strings.Fields(p.Status); len(codes) == 0 || slices.ContainsFunc(codes, func(c string) bool { return !errorRE.MatchString(c) }) {
			report(at+"status", lang.T("狀態碼格式例如 404 或 5xx，可填寫多個，僅限 4 和 5 開頭"))
		}
		switch {
		case p.Path != "":
			if u, bad := url.ParseRequestURI(p.Path); bad != nil || strings.HasPrefix(p.Path, "//") || u.Fragment != "" || strings.ContainsAny(p.Path, " \t\r\n") {
				report(at+"path", lang.T("路徑「{path}」格式錯誤，格式例如 /404.html", p.Path))
			}
		case strings.TrimSpace(p.Body) == "":
			report(at+"body", lang.T("尚未填寫顯示內容"))
		case err == nil && int64(len(p.Body)) > most: // err 在檢查整體設定時會說
			report(at+"body", lang.T("內容過大，上限為{size}", s.MockSize))
		}
	}
}

func validateMocks(mocks []Mock, s Settings, paused bool, report func(field string, msg *lang.Text)) {
	most, err := ParseSize(s.MockSize)
	for i, m := range mocks {
		at := fmt.Sprintf("mocks[%d].", i)
		if m.Path == "" {
			report(at+"path", lang.T("尚未填寫路徑，例如 /api"))
		} else if !patternRE.MatchString(m.Path) {
			report(at+"path", lang.T("路徑「{path}」格式錯誤，格式例如 /api", m.Path))
		}
		if m.Method != "" && !methodRE.MatchString(m.Method) {
			report(at+"method", lang.T("方法「{name}」格式錯誤，格式例如 GET", m.Method))
		}
		if m.Status < 200 || m.Status > 599 {
			report(at+"status", lang.T("狀態碼必須介於 200 到 599"))
		}
		checkDuration(report, at+"delay", m.Delay)
		headers := make([]HeaderRule, len(m.Headers))
		for j, h := range m.Headers {
			headers[j] = HeaderRule{Op: "set", Name: h.Name, Value: h.Value}
		}
		checkHeaders(report, at+"headers", headers, paused || m.Off)
		if _, bad := base64.StdEncoding.DecodeString(m.Body); m.Base64 && bad != nil {
			report(at+"body", lang.T("base64 格式錯誤"))
		} else if err == nil && int64(len(m.Content())) > most { // err 在檢查整體設定時會說
			report(at+"body", lang.T("內容過大，上限為{size}", s.MockSize))
		}
	}
}

// checkSpeed 每秒 0 就什麼都送不出去。
func checkSpeed(report func(field string, msg *lang.Text), field, value string) {
	if value == "" {
		return
	}
	if n, err := ParseSize(value); err != nil || n == 0 {
		report(field, lang.T("大小格式例如 5MB，且不能為 0"))
	}
}

func (s *Settings) normalizeFilter() {
	s.DownloadLifetime, s.CertWarn = tidyDuration(s.DownloadLifetime), tidyDuration(s.CertWarn)
	s.InspectHold, s.InspectSync, s.InspectWait = tidyDuration(s.InspectHold), tidyDuration(s.InspectSync), tidyDuration(s.InspectWait)
	s.InspectFor, s.ShareFor, s.LoginFor, s.ShareAddress = tidyDuration(s.InspectFor), tidyDuration(s.ShareFor), tidyDuration(s.LoginFor), strings.TrimSpace(s.ShareAddress)
	for _, size := range []*string{&s.InspectBody, &s.InspectFile, &s.InspectDisk, &s.CacheSize, &s.MockSize, &s.HoldSize, &s.DiskWarn} {
		*size = tidySize(*size)
	}
}

func validateFilterSettings(s Settings, report func(field string, msg *lang.Text)) {
	between := func(field, least, most string, ok bool) {
		if !ok {
			report(field, lang.T("必須介於{least}到{most}", least, most))
		}
	}
	inside := func(field, value, least, most string) {
		n, err := ParseSize(value)
		low, _ := ParseSize(least)
		high, _ := ParseSize(most)
		between(field, least, most, err == nil && n >= low && n <= high)
	}
	lasting := func(field, value, least, most string) {
		d, err := ParseDuration(value)
		low, _ := ParseDuration(least)
		high, _ := ParseDuration(most)
		between(field, least, most, err == nil && d >= low && d <= high)
	}
	if s.InspectFor != "" { // 空白是不限時間
		lasting("inspectFor", s.InspectFor, "1m", Longest)
	}
	inside("inspectBody", s.InspectBody, "1KB", "64MB")
	inside("inspectFile", s.InspectFile, "1MB", "100GB")
	if s.InspectDisk != "" { // 空白是不限
		least := "1MB"
		if n, err := ParseSize(s.InspectFile); err == nil && n > 1e6 {
			least = s.InspectFile
		}
		inside("inspectDisk", s.InspectDisk, least, "10000GB")
	}
	if s.InspectHold != "" { // 空白是不刪除
		lasting("inspectHold", s.InspectHold, "1m", Longest)
	}
	lasting("inspectSync", s.InspectSync, "100ms", "1m")
	lasting("inspectWait", s.InspectWait, "100ms", "30s")
	if s.DiskWarn != "0" { // 0 是不提醒
		inside("diskWarn", s.DiskWarn, "100MB", "1000GB")
	}
	inside("cacheSize", s.CacheSize, "1MB", "10GB")
	inside("mockSize", s.MockSize, "1KB", "2MB") // 整筆網域最多 4 MB
	inside("holdSize", s.HoldSize, "64KB", "256MB")
}

// hideMocks 拿掉假回應標頭裡的 token。
func (o *Options) hideMocks() {
	for i := range o.Mocks {
		for j := range o.Mocks[i].Headers {
			if h := &o.Mocks[i].Headers[j]; h.Value != "" && mask.SecretHeader(h.Name, h.Value) {
				h.Value = Removed
			}
		}
	}
}

// refillMocks 補回拿掉的 token。補不回來的先關掉那一個，不用整個網域都暫停。
func (o *Options) refillMocks(from Options) {
	for i := range o.Mocks {
		m := &o.Mocks[i]
		j := slices.IndexFunc(from.Mocks, func(x Mock) bool { return x.Method == m.Method && x.Path == m.Path })
		for k := range m.Headers {
			h := &m.Headers[k]
			if !isRemoved(h.Value) {
				continue
			}
			if j >= 0 {
				if at := slices.IndexFunc(from.Mocks[j].Headers, func(x Header) bool { return strings.EqualFold(x.Name, h.Name) }); at >= 0 {
					h.Value = from.Mocks[j].Headers[at].Value
					continue
				}
			}
			m.Off = true
		}
	}
}
