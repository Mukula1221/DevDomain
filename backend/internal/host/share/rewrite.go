package share

import (
	"bytes"
	"io"
	"regexp"
	"slices"
	"strings"
)

// 網址在內容裡有三種寫法：平常的、JSON 裡的 https:\/\/、網址參數裡的 https%3A%2F%2F。
// 主機要整個比對，localhost:3000 才不會認成 localhost:30001 的開頭。
var addressRE = regexp.MustCompile(`(?i)(?:(https?|wss?)(:|%3a))?(//|\\/\\/|%2f%2f)([a-z0-9.-]+|\[[0-9a-f:]+\])((?::|%3a)\d+)?`)

// swap 把內容裡的網址換成手機打得開的。
func swap(b []byte, to map[string]string) []byte {
	return replaceAll(addressRE, b, func(out []byte, m [][]byte) ([]byte, bool) {
		scheme, colon, slashes, host, port := m[1], m[2], m[3], strings.ToLower(string(m[4])), strings.ToLower(string(m[5]))
		dots := host[len(strings.TrimRight(host, ".")):]
		if port != "" {
			dots = ""
		}
		at, ok := to[strings.TrimSuffix(host, dots)+strings.Replace(port, "%3a", ":", 1)]
		if !ok {
			return out, false
		}
		if bytes.HasPrefix(slashes, []byte("%")) {
			at = strings.Replace(at, ":", "%3A", 1)
		}
		if len(scheme) > 0 {
			name := "http"
			if scheme[0]|0x20 == 'w' {
				name = "ws"
			}
			out = append(append(out, name...), colon...)
		}
		return append(append(append(out, slashes...), at...), dots...), true
	})
}

// replaceAll 換掉符合的地方。change 接在 out 後面寫，回傳 false 是照原樣。
func replaceAll(re *regexp.Regexp, b []byte, change func(out []byte, m [][]byte) ([]byte, bool)) []byte {
	var out []byte
	last := 0
	for _, at := range re.FindAllSubmatchIndex(b, -1) {
		m := make([][]byte, len(at)/2)
		for i := range m {
			if at[2*i] >= 0 {
				m[i] = b[at[2*i]:at[2*i+1]]
			}
		}
		next, ok := change(append(out, b[last:at[0]]...), m)
		if !ok {
			next = append(next, m[0]...)
		}
		out, last = next, at[1]
	}
	if out == nil {
		return b
	}
	return append(out, b[last:]...)
}

const (
	longestAddress = 320       // 最長的主機加上前後
	longestTag     = 256 << 10 // 沒有結尾的標籤等到這麼多就不等了
)

var (
	// 還沒寫完的開頭，例如 htt、https:/、https%3A%2
	beginRE = regexp.MustCompile(`(?i)(?:h|ht|htt|https?|ws?|wss)?(?::|%|%3|%3a)?(?:/|//|\\|\\/|\\/\\|\\/\\/|%|%2|%2f|%2f%|%2f%2|%2f%2f)?$`)
	hostRE  = regexp.MustCompile(`(?i)(?:(?:https?|wss?)(?::|%3a))?(?://|\\/\\/|%2f%2f)([a-z0-9.:%\[\]-]+)$`)
)

// unfinished 是最後面有幾個字可能是還沒寫完的網址，要等後面來了才能決定。
func unfinished(b []byte, to map[string]string) int {
	tail := b[max(0, len(b)-longestAddress):]
	if m := hostRE.FindSubmatchIndex(tail); m != nil {
		host := strings.ReplaceAll(strings.ToLower(string(tail[m[2]:m[3]])), "%3a", ":")
		host, _, _ = strings.Cut(host, "%")
		for from := range to {
			if strings.HasPrefix(from, host) || strings.HasPrefix(host, from) {
				return len(tail) - m[0]
			}
		}
		return 0
	}
	return len(tail) - beginRE.FindIndex(tail)[0]
}

var (
	// 裡面的程式也要看，Laravel 的頁面會直接在裡面 import 開發伺服器的檔案
	scriptRE = regexp.MustCompile(`(?is)(<script)\b([^>]*)(>.*?</script|>)`)
	loadRE   = regexp.MustCompile(`(?is)(<link|<img|<audio|<video)\b([^>]*)(>)`)
	startRE  = regexp.MustCompile(`(?is)<(?:[a-z]{0,6}|(?:script|link|img|audio|video)\b[^>]*)$`)
	moduleRE = regexp.MustCompile(`(?i)\b(?:type\s*=\s*["']?module\b|rel\s*=\s*["']?modulepreload\b)`)
	crossRE  = regexp.MustCompile(`(?i)\scrossorigin(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'>]+))?`)
	srcRE    = regexp.MustCompile(`(?i)\ssrc\s*=`)
)

const withCookie = ` crossorigin="use-credentials"`

// credentials 讓標籤抓別的網域時帶上 cookie。瀏覽器預設只有同一個 port 才會帶。
func credentials(b []byte, others []string) []byte {
	change := func(out []byte, m [][]byte) ([]byte, bool) {
		name, attrs, rest := m[1], m[2], m[3]
		module := moduleRE.Match(attrs)
		if !module && !crossRE.Match(attrs) {
			return out, false
		}
		look := attrs
		if module && !srcRE.Match(attrs) && bytes.EqualFold(name, []byte("<script")) {
			look = rest
		}
		if !slices.ContainsFunc(others, func(at string) bool { return bytes.Contains(look, []byte(at)) }) {
			return out, false
		}
		out = append(append(append(out, name...), withCookie...), crossRE.ReplaceAll(attrs, nil)...)
		return append(out, rest...), true
	}
	return replaceAll(loadRE, replaceAll(scriptRE, b, change), change)
}

// openTag 是最後面有幾個字是還沒寫完的標籤。
func openTag(b []byte) int {
	n := 0
	if at := startRE.FindIndex(b[max(0, len(b)-longestAddress*8):]); at != nil {
		n = min(len(b), longestAddress*8) - at[0]
	}
	// 內嵌的程式要等到結尾，才知道裡面有沒有用到別的網域
	lower := bytes.ToLower(b)
	if i := bytes.LastIndex(lower, []byte("<script")); i >= 0 && !bytes.Contains(lower[i:], []byte("</script")) {
		if end := bytes.IndexByte(b[i:], '>'); end >= 0 && moduleRE.Match(b[i:i+end]) && !srcRE.Match(b[i:i+end]) {
			n = max(n, len(b)-i)
		}
	}
	return n
}

// swapper 邊讀邊換，能送的馬上送，熱更新和串流才不會卡住。
type swapper struct {
	io.ReadCloser
	to     map[string]string
	others []string // 其他網域在手機上的位址。有寫的時候才處理標籤
	held   []byte   // 還不知道要不要換的
	ready  []byte
	err    error
}

func (s *swapper) Read(p []byte) (int, error) {
	for len(s.ready) == 0 {
		if s.err != nil {
			return 0, s.err
		}
		chunk := make([]byte, 32<<10)
		n, err := s.ReadCloser.Read(chunk)
		s.held, s.err = append(s.held, chunk[:n]...), err
		keep := 0
		if err == nil {
			keep = unfinished(s.held, s.to)
			if s.others != nil {
				if n := openTag(s.held); n < longestTag {
					keep = max(keep, n)
				}
			}
		}
		out := swap(s.held[:len(s.held)-keep], s.to)
		if s.others != nil {
			out = credentials(out, s.others)
		}
		s.ready, s.held = out, bytes.Clone(s.held[len(s.held)-keep:])
	}
	n := copy(p, s.ready)
	s.ready = s.ready[n:]
	return n, nil
}

// policy 換掉內容安全政策裡的網域。也有不寫 https:// 的。
func policy(v string, to map[string]string) string {
	var out []string
	for part := range strings.SplitSeq(string(swap([]byte(v), to)), ";") {
		words := strings.Fields(part)
		if len(words) == 0 || strings.EqualFold(words[0], "upgrade-insecure-requests") || strings.EqualFold(words[0], "block-all-mixed-content") {
			continue
		}
		for i, w := range words[1:] {
			if at, ok := to[strings.ToLower(w)]; ok {
				words[i+1] = at
			}
		}
		out = append(out, strings.Join(words, " "))
	}
	return strings.Join(out, "; ")
}

// 名稱是 __Host- 和 __Secure- 開頭的 cookie，瀏覽器只在 https 收，要換個名稱。
var renamed = [][2]string{{"__Host-", "dd-Host-"}, {"__Secure-", "dd-Secure-"}}

// cookieOut 改成 http 也存得進去的 cookie。
func cookieOut(v string) string {
	parts := strings.Split(v, ";")
	for _, r := range renamed {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(parts[0]), r[0]); ok {
			parts[0] = r[1] + rest
		}
	}
	out := parts[:1]
	for _, p := range parts[1:] {
		name, value, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch strings.ToLower(name) {
		case "secure", "domain", "partitioned":
			continue
		case "samesite":
			if strings.EqualFold(value, "none") { // 要跟 Secure 一起才有用
				p = " SameSite=Lax"
			}
		}
		out = append(out, p)
	}
	return strings.Join(out, ";")
}

// cookiesBack 換回網站認得的名稱，順便拿掉 DevDomain 自己的。
func cookiesBack(v string) string {
	var out []string
	for c := range strings.SplitSeq(v, ";") {
		if c = strings.TrimSpace(c); c == "" || strings.HasPrefix(c, cookiePrefix) {
			continue
		}
		for _, r := range renamed {
			if rest, ok := strings.CutPrefix(c, r[1]); ok {
				c = r[0] + rest
			}
		}
		out = append(out, c)
	}
	return strings.Join(out, "; ")
}
