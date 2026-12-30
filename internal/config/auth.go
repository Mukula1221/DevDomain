package config

import (
	"net/url"
	"slices"
	"strings"

	"devdomain/lang"
)

// ReturnTo 寫在「沒登入時轉去」裡，會換成使用者原本要看的網址。
const ReturnTo = "{url}"

// AuthService 是打開之前要先問的登入服務：連到哪裡，和問哪個路徑。
func (o Options) AuthService() (Action, string, error) {
	u, err := url.Parse(o.AuthURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || unsafeURL(o.AuthURL) {
		return Action{}, "", lang.T("請填寫完整網址，例如 http://localhost:9091/api/authz/forward-auth")
	}
	t, err := ParseTarget(u.Scheme + "://" + u.Host)
	if err != nil {
		return Action{}, "", err
	}
	ask := u.EscapedPath()
	if ask == "" {
		ask = "/"
	}
	if u.RawQuery != "" {
		ask += "?" + u.RawQuery
	}
	return Action{Type: TypeProxy, Scheme: u.Scheme, Targets: []string{t.String()}}, ask, nil
}

// unsafeURL 是有空白、控制字元，或 Caddy 會當成變數的大括號。變數可以讀到環境變數裡的 token。
func unsafeURL(text string) bool {
	return strings.ContainsAny(text, "{}\"`\\") || strings.ContainsFunc(text, func(r rune) bool { return r <= ' ' || r == 0x7f })
}

// AuthNames 是登入服務回答的哪個標頭，要用什麼名稱帶給目標。
func (o Options) AuthNames() (from, to []string) {
	for _, h := range o.AuthHeaders {
		a, b, renamed := strings.Cut(h, ">")
		if !renamed {
			b = a
		}
		from, to = append(from, a), append(to, b)
	}
	return from, to
}

func (o *Options) normalizeAuth() {
	o.AuthURL, o.AuthSignIn = strings.TrimSpace(o.AuthURL), strings.TrimSpace(o.AuthSignIn)
	o.AuthSkip = tidyPatterns(o.AuthSkip)
	headers := []string{}
	for _, h := range o.AuthHeaders {
		if h = strings.ReplaceAll(h, " ", ""); h != "" && !slices.Contains(headers, h) {
			headers = append(headers, h)
		}
	}
	o.AuthHeaders = headers
}

func validateAuth(o Options, ports Ports, report func(field string, msg *lang.Text)) {
	if o.AuthURL != "" {
		if a, _, err := o.AuthService(); err != nil {
			report("authURL", lang.Wrap(err))
		} else if t, _ := ParseTarget(a.Targets[0]); t.Local && (t.Port == ports.HTTP || t.Port == ports.HTTPS) {
			report("authURL", lang.T("{what}是 DevDomain 使用的 port，會造成循環", t))
		}
	}
	from, to := o.AuthNames()
	for _, name := range slices.Concat(from, to) {
		if lower := strings.ToLower(name); !headerRE.MatchString(name) || lower == "host" || strings.HasPrefix(lower, "x-devdomain-") {
			report("authHeaders", lang.T("標頭名稱「{name}」格式錯誤，格式例如 X-Debug", name))
			break
		}
	}
	if i := slices.IndexFunc(o.AuthSkip, func(p string) bool { return !patternRE.MatchString(p) || strings.Contains(p, "?") || unsafeURL(p) }); i >= 0 {
		report("authSkip", lang.T("路徑「{path}」格式錯誤，格式例如 /api", o.AuthSkip[i]))
	}
	if x := strings.ReplaceAll(o.AuthSignIn, ReturnTo, ""); x != "" {
		if u, err := url.Parse(x); err != nil || unsafeURL(x) || !(strings.HasPrefix(x, "/") && !strings.HasPrefix(x, "//") || (u.Host != "" && (u.Scheme == "http" || u.Scheme == "https"))) {
			report("authSignIn", lang.T("網址格式錯誤，格式例如 https://shop.localhost"))
		}
	}
}
