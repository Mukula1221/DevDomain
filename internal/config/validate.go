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

	"devdomain/lang"
)

// Problem 指出哪一筆網域的哪個欄位有問題。Site 空白代表是整體設定。
type Problem struct {
	Site    string `json:"site"`
	Field   string `json:"field"`
	Message string `json:"message"`

	text *lang.Text // Message 的原文，換語言用。從別的程式收到的沒有
}

func NewProblem(site, field string, text *lang.Text) Problem {
	return Problem{Site: site, Field: field, Message: text.String(), text: text}
}

type Problems []Problem

// Said 是換成某一種語言的。
func (p Problems) Said(c lang.Code) Problems {
	out := slices.Clone(p)
	for i, x := range out {
		if x.text != nil {
			out[i].Message = x.text.In(c)
		}
	}
	return out
}

func (p Problems) In(c lang.Code) string { return p.Said(c).Error() }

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
	statusRE = regexp.MustCompile(`^[1-5]([0-9][0-9]|xx)$`)
	failRE   = regexp.MustCompile(`^(429|5([0-9][0-9]|xx))$`) // 4xx 大多是請求自己的問題，換一個目標也一樣
	headerRE = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
)

var (
	Balances  = []string{"first", "round_robin", "random", "least_conn", "ip_hash", "cookie", "header", "query"}
	LogLevels = []string{"DEBUG", "INFO", "WARN", "ERROR"}
	protocols = []string{"h1", "h2", "h3"}
)

// Validate 檢查整份設定。呼叫前要先 Normalize。
func Validate(c Config, ports Ports) Problems {
	var ps Problems
	validateSettings(c.Settings, func(field string, msg *lang.Text) {
		ps = append(ps, NewProblem("", "settings."+field, msg))
	})
	owner := map[string]string{}
	for _, s := range c.Sites {
		report := func(field string, msg *lang.Text) {
			ps = append(ps, NewProblem(s.ID, field, msg))
		}
		if len(s.Domains) == 0 {
			report("domains", lang.T("還沒填網域"))
		}
		for _, d := range s.Domains {
			if _, err := NormalizeDomain(d); err != nil {
				report("domains", lang.Wrap(err))
				continue
			}
			if d == ReservedDomain {
				report("domains", lang.T("{domain}是 DevDomain 自己要用的，請換一個", d))
				continue
			}
			if other, taken := owner[d]; taken {
				report("domains", lang.T("{what}已經用在「{other}」", d, other))
				continue
			}
			owner[d] = s.Title()
		}
		if len([]rune(s.Name)) > 60 {
			report("name", lang.T("名稱最多 60 個字"))
		}
		validateAction(s.Action, ports, report)
		seen := map[string]bool{}
		for i, r := range s.Rules {
			prefix := fmt.Sprintf("rules[%d].", i)
			switch {
			case r.Whole() && len(r.When) == 0:
				report(prefix+"path", lang.T("還沒填路徑，例如 /api"))
			case r.Path != "/" && !pathRE.MatchString(r.Path):
				report(prefix+"path", lang.T("路徑「{path}」不能用，要像 /api 這樣", r.Path))
			case seen[r.Key()] && len(r.When) == 0:
				report(prefix+"path", lang.T("路徑{path}重複了", r.Path))
			case seen[r.Key()]:
				report(prefix+"path", lang.T("有兩條規則的路徑和條件一樣"))
			}
			if r.Rewrite != "" && r.Rewrite != "/" && !pathRE.MatchString(r.Rewrite) {
				report(prefix+"rewrite", lang.T("路徑「{path}」不能用，要像 /api 這樣", r.Rewrite))
			}
			seen[r.Key()] = true
			validateWhen(r.When, func(msg *lang.Text) { report(prefix+"when", msg) })
			validateAction(r.Action, ports, func(field string, msg *lang.Text) { report(prefix+field, msg) })
		}
		option := func(field string, msg *lang.Text) { report("options."+field, msg) }
		validateOptions(s.Options, s.Paused, option)
		validateAuth(s.Options, ports, option)
		validateFilter(s.Options, c.Settings, ports, s.Paused, option)
	}
	validateForwards(c, ports, func(id, field string, msg *lang.Text) { ps = append(ps, NewProblem(id, field, msg)) })
	return ps
}

func validateFolder(a Action, report func(field string, msg *lang.Text)) {
	switch inSites := strings.Trim(path.Clean("/"+a.Folder), "/"); {
	case onNetwork(a.Folder):
		report("folder", lang.T("只能選這台電腦上的資料夾，不能選別台電腦分享的"))
	case strings.ContainsAny(a.Folder, "\n\x00"), !a.OnComputer() && (inSites != a.Folder || strings.Contains(a.Folder, ":")):
		report("folder", lang.T(`要寫完整的位置，例如 C:\work\docs 或 /home/me/docs`))
	}
	if a.Type == TypePHP && a.PHPRoot != "" && (!isAbsolute(a.PHPRoot) || onNetwork(a.PHPRoot) || strings.ContainsAny(a.PHPRoot, "\n\x00{}")) {
		report("phpRoot", lang.T("要寫完整的位置，例如 /var/www/html"))
	}
	if a.Type == TypePHP && a.PHPRoot == "" && strings.ContainsAny(a.Folder, "{}") { // Caddy 會當成變數換掉
		report("folder", lang.T("PHP 網站的資料夾名稱不能有大括號"))
	}
}

func validateAction(a Action, ports Ports, report func(field string, msg *lang.Text)) {
	if a.HasFolder() {
		validateFolder(a, report)
	}
	switch a.Type {
	case TypeProxy, TypePHP:
		if len(a.Targets) == 0 {
			report("targets", lang.T("還沒填目標，例如 localhost:5173"))
			return
		}
		for _, raw := range a.Targets {
			t, err := ParseTarget(raw)
			if err != nil {
				report("targets", lang.Wrap(err))
				return
			}
			if t.Scheme != "" && a.Type == TypePHP {
				report("targets", lang.T("PHP-FPM 只要填 port 或位址，例如 9000，不用寫 http://"))
				return
			}
			if t.Scheme != "" && t.Scheme != a.Scheme {
				report("targets", lang.T("同一組目標要用同一種協定，不能混用 http 和 https"))
				return
			}
			if t.Local && (t.Port == ports.HTTP || t.Port == ports.HTTPS) {
				report("targets", lang.T("{what}是 DevDomain 自己的 port，會繞回自己", t))
				return
			}
		}
		if !slices.Contains([]string{"http", "https", "h2c"}, a.Scheme) {
			report("scheme", lang.T("協定要選 http 或 https"))
		}
		validateShares(a, report)
	case TypeProject:
		if a.Project == "" || a.Server == "" {
			report("project", lang.T("還沒選專案"))
		}
	case TypeFiles:
	case TypeRedirect:
		if a.RedirectTo == "" {
			report("redirectTo", lang.T("還沒填要轉去哪裡"))
		} else if u, err := url.Parse(a.RedirectTo); err != nil || strings.ContainsAny(a.RedirectTo, " \n") || (u.Host == "" && !strings.HasPrefix(a.RedirectTo, "/")) {
			report("redirectTo", lang.T("網址不對，要像 https://shop.localhost 這樣"))
		}
		if !slices.Contains([]int{301, 302, 307, 308}, a.RedirectCode) {
			report("redirectCode", lang.T("轉址代碼要選 301、302、307 或 308"))
		}
	case TypeRespond:
		if a.Status < 200 || a.Status > 599 {
			report("status", lang.T("狀態碼要在 200 到 599 之間"))
		}
		if strings.ContainsAny(a.ContentType, "\n\r") {
			report("contentType", lang.T("內容類型不能換行"))
		}
	default:
		report("type", lang.T("類型不對"))
	}
}

// paused 的還沒啟動，密碼和 token 可以先不填，例如剛從匯出檔匯入的。
func validateOptions(o Options, paused bool, report func(field string, msg *lang.Text)) {
	oneOf := func(field, value string, allowed ...string) {
		if !slices.Contains(allowed, value) {
			report(field, lang.T("「{what}」不是可以選的值", value))
		}
	}
	oneOf("https", o.HTTPS, HTTPSRedirect, HTTPSBoth, HTTPSOff)
	oneOf("minTLS", o.MinTLS, "", "tls1.2", "tls1.3")
	oneOf("hostHeader", o.HostHeader, HostAuto, HostKeep, HostTarget, HostCustom)
	oneOf("verifyTarget", o.VerifyTarget, VerifyAuto, VerifyOn, VerifyOff)
	oneOf("balance", o.Balance, Balances...)
	if o.HostHeader == HostCustom && (o.HostHeaderValue == "" || strings.ContainsAny(o.HostHeaderValue, " \n\t")) {
		report("hostHeaderValue", lang.T("還沒填要傳的 Host，例如 localhost:5173"))
	}
	checkDuration(report, "dialTimeout", o.DialTimeout)
	checkDuration(report, "responseTimeout", o.ResponseTimeout)
	checkDuration(report, "streamCloseDelay", o.StreamCloseDelay)
	validateFailure(o, report)
	checkSize(report, "maxBody", o.MaxBody)
	if o.CORS {
		for _, v := range o.CORSOrigins {
			u, err := url.Parse(v)
			if err != nil || u.Host == "" || u.Path != "" || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(v, " \n") {
				report("corsOrigins", lang.T("「{what}」不對，要像 https://shop.localhost 這樣", v))
				break
			}
		}
	}
	checkHeaders(report, "requestHeaders", o.RequestHeaders, paused)
	checkHeaders(report, "responseHeaders", o.ResponseHeaders, paused)
	if o.Username != "" {
		if strings.ContainsAny(o.Username, " :\n\t") {
			report("username", lang.T("帳號不能有空白或冒號"))
		}
		if o.PasswordHash == "" && !paused {
			report("password", lang.T("還沒設定密碼"))
		}
	}
}

// validateFailure 檢查固定連到哪個目標，和目標壞掉時怎麼辦。
func validateFailure(o Options, report func(field string, msg *lang.Text)) {
	switch {
	case o.Balance == "header" && o.BalanceKey == "":
		report("balanceKey", lang.T("還沒填要看哪個標頭，例如 X-User"))
	case o.Balance == "header" && !headerRE.MatchString(o.BalanceKey):
		report("balanceKey", lang.T("標頭名稱「{name}」不能用，要像 X-Debug 這樣", o.BalanceKey))
	case o.Balance == "query" && o.BalanceKey == "":
		report("balanceKey", lang.T("還沒填要看哪個網址參數，例如 user"))
	case o.BalanceKey != "" && !nameRE.MatchString(o.BalanceKey):
		report("balanceKey", lang.T("「{what}」不能用。只能用英文、數字、- 和 _", o.BalanceKey))
	}
	checkDuration(report, "waitFor", o.WaitFor)
	requireDuration(report, "retryAfter", o.RetryAfter)
	if o.MaxFails < 1 || o.MaxFails > 100 {
		report("maxFails", lang.T("次數要在 1 到 100 之間"))
	}
	if slices.ContainsFunc(strings.Fields(o.FailStatus), func(s string) bool { return !failRE.MatchString(s) }) {
		report("failStatus", lang.T("狀態碼要像 503 或 5xx 這樣，可以寫好幾個，只能是 5 開頭的和 429"))
	}
	if o.HealthPath == "" {
		return
	}
	if strings.ContainsAny(o.HealthPath, " \t\r\n{}\"") {
		report("healthPath", lang.T("路徑「{path}」不能用，要像 /api 這樣", o.HealthPath))
	}
	requireDuration(report, "healthEvery", o.HealthEvery)
	requireDuration(report, "healthTimeout", o.HealthTimeout)
	if !statusRE.MatchString(o.HealthStatus) {
		report("healthStatus", lang.T("狀態碼要像 200 或 2xx 這樣"))
	}
}

func checkHeaders(report func(field string, msg *lang.Text), field string, headers []HeaderRule, paused bool) {
	for i, h := range headers {
		at := fmt.Sprintf("%s[%d].", field, i)
		if !headerRE.MatchString(h.Name) {
			report(at+"name", lang.T("標頭名稱「{name}」不能用，要像 X-Debug 這樣", h.Name))
		}
		if strings.ContainsAny(h.Value, "\r\n") {
			report(at+"value", lang.T("標頭內容不能換行"))
		}
		if isRemoved(h.Value) && !paused {
			report(at+"value", lang.T("「{name}」的內容不會匯出，要重新填", h.Name))
		}
		if !slices.Contains([]string{"set", "add", "remove"}, h.Op) {
			report(at+"op", lang.T("標頭的動作要選設定、新增或移除"))
		}
	}
}

func validateSettings(s Settings, report func(field string, msg *lang.Text)) {
	if len(s.Protocols) == 0 {
		report("protocols", lang.T("至少要選一種通訊協定"))
	}
	checkDuration(report, "readHeaderTimeout", s.ReadHeaderTimeout)
	checkDuration(report, "readBodyTimeout", s.ReadBodyTimeout)
	checkDuration(report, "writeTimeout", s.WriteTimeout)
	checkDuration(report, "idleTimeout", s.IdleTimeout)
	checkDuration(report, "gracePeriod", s.GracePeriod)
	checkSize(report, "maxHeaderSize", s.MaxHeaderSize)

	if s.CAName == "" || len([]rune(s.CAName)) > 60 || strings.ContainsAny(s.CAName, "\n\r") {
		report("caName", lang.T("憑證名稱要填 1 到 60 個字"))
	}
	leaf, leafOK := requireDuration(report, "certLifetime", s.CertLifetime)
	middle, middleOK := requireDuration(report, "intermediateLifetime", s.IntermediateLifetime)
	if leafOK && middleOK && leaf >= middle {
		report("certLifetime", lang.T("網站憑證的有效時間要比中繼憑證短"))
	}

	if !slices.Contains(LogLevels, s.LogLevel) {
		report("logLevel", lang.T("記錄等級要選 DEBUG、INFO、WARN 或 ERROR"))
	}
	if m := sizeRE.FindStringSubmatch(s.LogMaxSize); m == nil || strings.Trim(m[1], "0.") == "" {
		report("logMaxSize", lang.T("大小要像 5MB 這樣，而且不能是 0"))
	}
	if s.LogKeep < 1 || s.LogKeep > 100 {
		report("logKeep", lang.T("保留份數要在 1 到 100 之間"))
	}
	if s.HistoryKeep < 1 || s.HistoryKeep > 1000 {
		report("historyKeep", lang.T("保留筆數要在 1 到 1000 之間"))
	}
	if s.StatsDays < 1 || s.StatsDays > 90 {
		report("statsDays", lang.T("保留天數要在 1 到 90 之間"))
	}
	if s.StatsPaths < 10 || s.StatsPaths > 500 {
		report("statsPaths", lang.T("路徑要在 10 到 500 個之間"))
	}
	if n, err := ParseSize(s.EventMaxSize); err != nil || n < 10e3 || n > 100e6 {
		report("eventMaxSize", lang.T("大小要在 10KB 到 100MB 之間，例如 1MB"))
	}
	if s.EventKeep < 1 || s.EventKeep > 100 {
		report("eventKeep", lang.T("保留份數要在 1 到 100 之間"))
	}
	if s.UpdateCheckHours < 0 || s.UpdateCheckHours > 24*30 {
		report("updateCheckHours", lang.T("間隔要在 0 到 720 小時之間，0 代表不檢查"))
	}
	validateAlerts(s, report)
	if s.BenchClients < 1 || s.BenchClients > 500 {
		report("benchClients", lang.T("人數要在 1 到 500 之間"))
	}
	if d, err := ParseDuration(s.BenchTime); err != nil || d < time.Second || d > 30*time.Minute {
		report("benchTime", lang.T("要在 1s 到 30m 之間，例如 1m"))
	}
	if d, err := ParseDuration(s.BenchTimeout); err != nil || d < time.Second || d > 5*time.Minute {
		report("benchTimeout", lang.T("要在 1s 到 5m 之間，例如 10s"))
	}
	if s.BenchKeep < 1 || s.BenchKeep > 100 {
		report("benchKeep", lang.T("保留次數要在 1 到 100 之間"))
	}
	if s.HostAddress != "" {
		if _, err := netip.ParseAddr(s.HostAddress); err != nil && !hostRE.MatchString(strings.ToLower(s.HostAddress)) {
			report("hostAddress", lang.T("位址要像 192.168.127.254 或 host.docker.internal 這樣"))
		}
	}

	within(report, "shareFor", s.ShareFor, "1m", "24h")
	within(report, "loginFor", s.LoginFor, "10m", "365d")
	within(report, "downloadLifetime", s.DownloadLifetime, "1h", "825d") // 再長的話，macOS 和 iOS 不收
	within(report, "certWarn", s.CertWarn, "0s", "90d")
	if s.ShareAddress != "" && !ShareAddress(s.ShareAddress) {
		report("shareAddress", lang.T("要填這台電腦的 IPv4 位址，例如 192.168.1.5"))
	}
	if s.ForwardRecent < 0 || s.ForwardRecent > 1000 {
		report("forwardRecent", lang.T("保留筆數要在 0 到 1000 之間"))
	}
	within(report, "issuedLifetime", s.IssuedLifetime, "1h", "825d") // 再長的話，macOS 和 iOS 不收
	if s.MailPort < 1 || s.MailPort > 65535 {
		report("mailPort", lang.T("port 要在 1 到 65535 之間"))
	}
	if s.MailKeep < 1 || s.MailKeep > 5000 {
		report("mailKeep", lang.T("保留封數要在 1 到 5000 之間"))
	}
	if n, err := ParseSize(s.MailMaxSize); err != nil || n < 1000 || n > 200_000_000 {
		report("mailMaxSize", lang.T("要在{min}到{max}之間", "1KB", "200MB"))
	}
	validateFilterSettings(s, report)
}

// ShareAddress 看能不能只開在這個位址。0.0.0.0 會連 VPN 和公司網路那邊一起開，不行。
func ShareAddress(text string) bool {
	ip, err := netip.ParseAddr(text)
	return err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast()
}

func checkDuration(report func(field string, msg *lang.Text), field, value string) {
	if value != "" && !durationRE.MatchString(value) {
		report(field, lang.T("時間要像 30s、5m、1h 這樣"))
	}
}

func requireDuration(report func(field string, msg *lang.Text), field, value string) (time.Duration, bool) {
	d, err := ParseDuration(value)
	if err != nil || d <= 0 {
		report(field, lang.T("時間要像 12h、7d 這樣，而且不能是 0"))
		return 0, false
	}
	return d, true
}

func checkSize(report func(field string, msg *lang.Text), field, value string) {
	if value != "" && !sizeRE.MatchString(value) {
		report(field, lang.T("大小要像 10MB、512KB 這樣"))
	}
}
