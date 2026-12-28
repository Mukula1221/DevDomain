package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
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
	pathRE   = regexp.MustCompile(`^/[A-Za-z0-9\-._~!$&'()+,;=:@%/]+$`)
	headerRE = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
)

var (
	Balances  = []string{"first", "round_robin", "random", "least_conn", "ip_hash", "cookie"}
	LogLevels = []string{"DEBUG", "INFO", "WARN", "ERROR"}
	protocols = []string{"h1", "h2", "h3"}
)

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
	case TypeProject:
		if a.Project == "" || a.Server == "" {
			report("project", "還沒選專案")
		}
	case TypeFiles:
		switch inSites := strings.Trim(path.Clean("/"+a.Folder), "/"); {
		case onNetwork(a.Folder):
			report("folder", "只能選這台電腦上的資料夾，不能選別台電腦分享的")
		case strings.ContainsAny(a.Folder, "\n\x00"), !a.OnComputer() && (inSites != a.Folder || strings.Contains(a.Folder, ":")):
			report("folder", `要寫完整的位置，例如 C:\work\docs 或 /home/me/docs`)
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
