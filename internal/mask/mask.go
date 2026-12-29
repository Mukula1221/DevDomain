// Package mask 遮掉文字裡的密碼、token 和個資。AI 工具看到的內容會送到外面的主機，不能照原樣給。
//
// 有固定格式，或名稱看得出來的才抓得到。沒有格式的姓名、地址、公司名稱抓不到。
package mask

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"devdomain/lang"
)

// Secret 是密碼和 token 遮掉之後的樣子。
const Secret = "<已遮蔽:密鑰>"

var english = strings.NewReplacer(Secret, "<redacted:secret>", "<已遮蔽:帳號密碼>", "<redacted:credentials>", "<已遮蔽:email>", "<redacted:email>",
	"<已遮蔽:手機>", "<redacted:phone>", "<已遮蔽:身分證>", "<redacted:id-number>", "<已遮蔽:信用卡>", "<redacted:card>")

// TextIn 跟 Text 一樣，標記用對方的語言寫。
func TextIn(c lang.Code, s string) string {
	if s = Text(s); lang.Short(c) == lang.English {
		s = english.Replace(s)
	}
	return s
}

// 這種名稱後面的值是密鑰。前面可以有別的字，例如 DB_PASSWORD、spring.datasource.password。
const (
	// pass 要自己是一段才算，例如 DB_PASS、smtpPass。bypass、compass 不是密碼
	passwords = `password|passwd|pwd|passphrase|secret|密碼|(?:\b|[_.:-])pass|(?-i:[a-z\d]Pass)`
	keys      = `token|credential|session[-_]?id|(?:api|access|account|private|secret|encryption|signing|subscription)[-_]?key`
	// 太短或太常見，只有單獨是網址參數或標頭的一段時才算，例如 ?sig=、X-Auth
	short = `o?auth|sig|signature|session|sid|csrf|xsrf|jwt|otp|ticket|assertion|samlresponse`

	// 引號前面有反斜線的，是 JSON 當成文字再印一次。\{2,} 是裡面又包了一層
	quoted = `"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\\"(?:[^"\\]|\\[^"\\]|\\{2,}.)*\\"|\\{2,}"[^"]*"`
	// 用引號包起來的，或到空白、標點和中文為止
	anyValue = quoted + `|[^` + stops + `]+`
	// 指令參數後面的值。- 開頭的是下一個參數
	nextValue = quoted + `|[^-` + stops + `][^` + stops + `]*`
	stops     = `\s"',;&(){}\[\]<>\p{Han}\x{3000}-\x{303F}\x{FF00}-\x{FFEF}`
)

var (
	privateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\z)`)
	inAddress  = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^\s/:@"'<>]*:[^\s/@"'<>]+@`)
	wellKnown  = regexp.MustCompile(`\b(?:e(?:yJ|w0K)[\w-]{8,}\.[\w-]{8,}(?:\.[\w-]*)?|sk-[\w-]{16,}|gh[pousr]_\w{20,}|github_pat_\w{20,}|glpat-[\w-]{16,}|npm_\w{30,}|xox[abeprs]-[\w-]{10,}|AKIA[0-9A-Z]{16}|AIza[\w-]{30,})`)
	header     = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization\\*["']?\s*[:=]\s*)(\\*["']?)((?:(?:basic|bearer|negotiate|ntlm|token|apikey)\s+[^\s"',;\\]+)|(?:digest|aws4-hmac-sha256)\s[^\r\n]*|[^\s"',;\\]+)`)
	cookie     = regexp.MustCompile(`(?i)\b((?:set-)?cookie\\*["']?\s*:\s*\\*["']?)([^\r\n"'\\]+)`)
	bearer     = regexp.MustCompile(`(?i)\b(bearer\s+)([\w.~+/=-]{16,})`)
	named      = regexp.MustCompile(`(?i)([\w.:-]*(?:(` + passwords + `)|` + keys + `))(\\*["']?)(\s*[:=：＝]\s*)(` + anyValue + `)`)
	option     = regexp.MustCompile(`(?i)((?:^|[^\w/.-])--?[\w-]*(?:(` + passwords + `)|` + keys + `)[ \t]+)(` + nextValue + `)`) // --password abc，不是 /reset-password abc
	inQuery    = regexp.MustCompile(`(?i)([?&](?:code|key|` + short + `)=)[^&\s"'#<>]+`)
	email      = regexp.MustCompile(`\b([\w.%+-]+)@((?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,})\b`)
	phone      = regexp.MustCompile(`(?:\+886[ -]?9|\b09)\d{2}[ -]?\d{3}[ -]?\d{3}\b`)
	identity   = regexp.MustCompile(`\b[A-Z][1289]\d{8}\b`)
	card       = regexp.MustCompile(`\b(?:\d{4}[ -]?){3}\d{4}\b|\b3[47]\d{2}[ -]?\d{6}[ -]?\d{5}\b`)

	secretName = regexp.MustCompile(`(?i)(?:` + passwords + `|` + keys + `|authorization|cookie|[-_]key|(?:^|[-_])(?:` + short + `))$`)

	inCommand = regexp.MustCompile(`(?i)((?:password|passwd|pwd|secret|token|api[-_]?key|(?:\b|[_-])pass\b)[^\s=:]*(?:[=:]\s*|\s+))\S+`)
	version   = regexp.MustCompile(`^\d+(?:\.\d|x\.)`) // vite@7.0.1、icon@2x.png
)

// 後面接這些字的是說明，不是真的值，例如「password: must be at least 8 characters」。
var words = []string{
	"null", "nil", "none", "undefined", "true", "false", "empty", "required", "missing", "invalid", "expired", "incorrect", "wrong", "string", "bearer", "basic",
	"the", "a", "an", "this", "your", "is", "was", "are", "must", "should", "can", "cannot", "may", "not", "no", "too", "does", "has", "field", "for", "to", "at", "or",
}

// look 是先看一眼得到的：全部換成小寫的內容，和有幾個數字。
type look struct {
	low    string
	digits int
}

func glance(s string) (l look) {
	l.low = strings.ReplaceAll(strings.ToLower(s), "\u017f", "s") // 規則不分大小寫，這個字也算 s
	for i := range len(s) {
		if s[i] >= '0' && s[i] <= '9' {
			l.digits++
		}
	}
	return l
}

func (l look) has(words ...string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(l.low, w) })
}

// names 是 passwords 和 keys 裡每一種寫法都會有的字。
var names = []string{"pass", "pwd", "secret", "密碼", "token", "credential", "session", "key"}

// steps 是依序要遮的。may 先看有沒有可能，沒有就跳過。用規則找很慢，匯出幾萬筆記錄時差很多。
var steps = []struct {
	may  func(look) bool
	hide func(string) string
}{
	{
		func(l look) bool { return l.has("-----begin ") },
		func(s string) string { return privateKey.ReplaceAllString(s, Secret) },
	},
	{
		func(l look) bool { return l.has("://") && l.has("@") },
		func(s string) string { return inAddress.ReplaceAllString(s, "$1<已遮蔽:帳號密碼>@") },
	},
	{
		func(l look) bool {
			return l.has("eyj", "ew0k", "sk-", "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-", "npm_", "xox", "akia", "aiza")
		},
		func(s string) string { return wellKnown.ReplaceAllString(s, Secret) },
	},
	{
		func(l look) bool { return l.has("authorization") },
		func(s string) string {
			return each(header, s, func(m []string) string {
				if !strings.Contains(m[3], " ") && isWord(m[3]) { // 有空格的是「Basic 加上密碼」
					return m[0]
				}
				return m[1] + m[2] + Secret
			})
		},
	},
	{
		func(l look) bool { return l.has("cookie") },
		func(s string) string { return cookie.ReplaceAllString(s, "$1"+Secret) },
	},
	{
		func(l look) bool { return l.has("bearer") },
		func(s string) string {
			return each(bearer, s, func(m []string) string {
				if !hasDigit(m[2]) {
					return m[0]
				}
				return m[1] + Secret
			})
		},
	},
	{
		func(l look) bool { return l.has(":", "=", "：", "＝") && l.has(names...) },
		func(s string) string {
			return each(named, s, func(m []string) string {
				value := hide(m[5], m[2] != "")
				if value == Secret && strings.HasSuffix(m[3], `"`) { // JSON 的數字，換成文字要加引號
					value = m[3] + value + m[3]
				}
				return m[1] + m[3] + m[4] + value
			})
		},
	},
	{
		func(l look) bool { return l.has("-") && l.has(names...) },
		func(s string) string {
			return each(option, s, func(m []string) string { return m[1] + hide(m[3], m[2] != "") })
		},
	},
	{
		func(l look) bool { return l.has("?", "&") && l.has("=") },
		func(s string) string { return inQuery.ReplaceAllString(s, "$1"+Secret) },
	},
	{
		func(l look) bool { return l.has("@") },
		func(s string) string {
			return each(email, s, func(m []string) string {
				if m[1] == "git" || version.MatchString(m[2]) {
					return m[0]
				}
				return "<已遮蔽:email>"
			})
		},
	},
	{
		func(l look) bool { return l.has("09", "+886") },
		func(s string) string { return phone.ReplaceAllString(s, "<已遮蔽:手機>") },
	},
	{
		func(l look) bool { return l.digits >= 9 },
		func(s string) string {
			return each(identity, s, func(m []string) string {
				if !validIdentity(m[0]) {
					return m[0]
				}
				return "<已遮蔽:身分證>"
			})
		},
	},
	{
		func(l look) bool { return l.digits >= 15 },
		func(s string) string {
			return each(card, s, func(m []string) string {
				if !validCard(m[0]) {
					return m[0]
				}
				return "<已遮蔽:信用卡>"
			})
		},
	},
}

// Text 遮掉 log 和網址裡的機敏資料。
func Text(s string) string {
	l := glance(s)
	for _, step := range steps {
		if !step.may(l) {
			continue
		}
		if next := step.hide(s); next != s {
			s, l = next, glance(next)
		}
	}
	return s
}

// SecretHeader 是不是登入用的標頭，例如 Authorization、X-Api-Key。名稱看不出來時，看內容像不像 token。
func SecretHeader(name, value string) bool {
	return secretName.MatchString(name) || wellKnown.MatchString(value) || bearer.MatchString(value)
}

// Command 遮掉指令裡的密碼。指令的參數可以用空格隔開，例如 --password abc，一般的文字不能這樣看。
func Command(s string) string { return inCommand.ReplaceAllString(s, "$1***") }

// each 每找到一個，就用 change 決定要換成什麼。
func each(re *regexp.Regexp, s string, change func(m []string) string) string {
	found := re.FindAllStringSubmatchIndex(s, -1)
	if len(found) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, at := range found {
		m := make([]string, len(at)/2)
		for i := range m {
			if at[2*i] >= 0 {
				m[i] = s[at[2*i]:at[2*i+1]]
			}
		}
		b.WriteString(s[last:at[0]])
		b.WriteString(change(m))
		last = at[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// hide 換掉一個值，引號留著。看起來不是密碼的照原樣。
func hide(value string, password bool) string {
	text, quote := value, ""
	if i := strings.IndexAny(value, `"'`); i >= 0 {
		quote = value[:i+1] // 包含前面的反斜線
		text = strings.TrimSuffix(value[i+1:], quote)
	}
	if !isSecret(text, password) {
		return value
	}
	return quote + Secret + quote
}

// isSecret 是不是真的值。password 後面的幾乎都是，token 後面常常是說明，例如「Unexpected token: }」。
func isSecret(value string, password bool) bool {
	if strings.Trim(value, "*?.… ") == "" || isWord(value) {
		return false
	}
	if len(value) < 4 && strings.Trim(value, "0123456789") == "" { // 測試結果的「pass: 12, fail: 1」
		return false
	}
	return password || hasDigit(value) || len(value) >= 20
}

func isWord(value string) bool {
	first, _, _ := strings.Cut(strings.TrimSpace(value), " ")
	return slices.Contains(words, strings.ToLower(strings.TrimRight(first, ".,!"))) || strings.ContainsFunc(first, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

// validIdentity 檢查身分證字號的檢查碼，不然會把一般的編號也遮掉。
func validIdentity(s string) bool {
	const letters = "ABCDEFGHJKLMNPQRSTUVXYWZIO" // 照規定的順序，A 是 10
	n := strings.IndexByte(letters, s[0]) + 10
	sum := n/10 + n%10*9
	for i, weight := range []int{8, 7, 6, 5, 4, 3, 2, 1, 1} {
		sum += int(s[i+1]-'0') * weight
	}
	return sum%10 == 0
}

// validCard 檢查開頭和檢查碼。log 裡有很多 16 位數的編號和時間。
func validCard(s string) bool {
	digits := strings.NewReplacer(" ", "", "-", "").Replace(s)
	if start, _ := strconv.Atoi(digits[:2]); (start < 22 || start > 27) && (start < 34 || start > 65) {
		return false
	}
	sum := 0
	for i := range len(digits) {
		n := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return sum%10 == 0
}
