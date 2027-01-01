// Package moving 是從別的伺服器軟體搬過來時共用的：看出來哪些網域、哪些沒有加進來、網域要叫什麼。
package moving

import (
	"cmp"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/lang"
)

// MaxStatements 是一份檔案最多幾條指令。真的設定檔不會這麼多，不限制的話，亂寫的檔案會跑很久或把記憶體用完。
const MaxStatements = 3000

// ErrTooBig 是超過了。
var ErrTooBig = lang.T("檔案過大，上限為 {most} 條指令", MaxStatements)

// 從哪一種設定檔來的。
const (
	FromNginx = "nginx"
	FromCaddy = "caddy"
)

// Plan 是從一份設定檔看出來的，還沒有加進來。
type Plan struct {
	From   string   `json:"from"`
	Sites  []Found  `json:"sites"`
	Left   []Left   `json:"left"`   // 不屬於哪一個網域，沒有加進來的
	Unused []string `json:"unused"` // 在這裡用不到的指令，例如 worker_processes
}

// Found 是一個網域。
type Found struct {
	Site  config.Site `json:"site"`
	Names []string    `json:"names"` // 檔案裡寫的名稱
	Line  int         `json:"line"`
	Left  []Left      `json:"left"`

	Taken    []string `json:"taken"`    // 已經有的網域
	Waits    bool     `json:"waits"`    // 加進來之後先暫停，資料夾或密碼要使用者看過
	Problems []string `json:"problems"` // 有的話不能加進來

	Wrong config.Problems `json:"-"` // Problems 的原文，換語言用
}

// Left 是沒有加進來，或跟原本不完全一樣的一行。
type Left struct {
	Line int    `json:"line"`
	Text string `json:"text"` // 原文
	Why  string `json:"why"`

	why *lang.Text // Why 的原文，換語言用
}

func Leave(line int, text string, why *lang.Text) Left { return Left{Line: line, Text: text, why: why} }

// Said 是換成某一種語言的。
func (p Plan) Said(c lang.Code) Plan {
	say := func(in []Left) []Left {
		out := []Left{}
		for _, l := range in {
			l.Why = l.why.In(c)
			out = append(out, l)
		}
		slices.SortStableFunc(out, func(a, b Left) int { return a.Line - b.Line })
		return out
	}
	p.Left, p.Sites, p.Unused = say(p.Left), slices.Clone(p.Sites), append([]string{}, p.Unused...)
	for i := range p.Sites {
		f := &p.Sites[i]
		f.Left, f.Problems = say(f.Left), []string{}
		for _, x := range f.Wrong.Said(c) {
			if !slices.Contains(f.Problems, x.Message) {
				f.Problems = append(f.Problems, x.Message)
			}
		}
	}
	return p
}

// Namer 替每個網域想一個 .localhost 的名稱。
type Namer struct {
	fallback string
	used     map[string]bool
	taken    func(domain string) bool
	Now      map[string]string // 原本的名稱 → 建議的
}

// NewNamer 的 file 是檔名，檔案裡沒有寫名稱時用。taken 是現在已經有的網域。
func NewNamer(file string, taken func(domain string) bool) *Namer {
	base := strings.ToLower(path.Base(strings.ReplaceAll(file, `\`, "/")))
	base = strings.TrimSuffix(strings.TrimSuffix(base, ".conf"), ".caddyfile")
	if _, err := config.NormalizeDomain(base); err != nil || slices.Contains([]string{"nginx", "default", "caddyfile", "localhost"}, base) || strings.Contains(base, ".") {
		base = "site"
	}
	return &Namer{fallback: base, used: map[string]bool{config.ReservedDomain: true}, taken: taken, Now: map[string]string{}}
}

// OnlyWWW 是不是只在有 www 和沒有 www 之間轉。這種在這裡會是同一個名稱，不用另外新增。host 是轉到哪裡。
func OnlyWWW(names []string, s config.Site) (host string, ok bool) {
	u, err := url.Parse(s.RedirectTo)
	if s.Type != config.TypeRedirect || !s.KeepPath || len(s.Rules) > 0 || err != nil || len(names) == 0 {
		return "", false
	}
	bare := func(name string) string { return strings.TrimPrefix(strings.ToLower(name), "www.") }
	return u.Hostname(), !slices.ContainsFunc(names, func(n string) bool { return bare(n) != bare(u.Hostname()) || strings.EqualFold(n, u.Hostname()) })
}

// secondLevel 是 com.tw、co.uk 這種，國家前面還有一段。
var secondLevel = []string{"com", "co", "org", "net", "gov", "edu", "ac", "idv"}

// Names 是這些名稱在這裡要叫什麼，不會跟同一份檔案裡的別人一樣。一個都沒有的話，用檔名想一個。
func (n *Namer) Names(names []string) []string {
	out := []string{}
	add := func(d string) {
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	for _, name := range names {
		rest, wild := strings.CutPrefix(name, "*.")
		d, seen := n.Now[rest]
		if !seen || !slices.Contains(out, d) {
			if d = n.pick(rest, out); d == "" {
				continue
			}
			n.Now[rest] = d
		}
		if wild {
			d = "*." + d
		}
		add(d)
	}
	if len(out) == 0 {
		for i := 1; ; i++ {
			d := n.fallback + map[bool]string{true: "", false: "-" + strconv.Itoa(i)}[i == 1] + ".localhost"
			if !n.used[d] && !n.taken(d) {
				add(d)
				break
			}
		}
	}
	for _, d := range out {
		n.used[strings.TrimPrefix(d, "*.")] = true
	}
	return out
}

// pick 從短的開始試。mine 是同一個網域已經取好的，一樣沒有關係，例如 example.com 和 www.example.com。
func (n *Namer) pick(name string, mine []string) string {
	if _, err := netip.ParseAddr(strings.Trim(name, "[]")); err == nil || name == "localhost" {
		return ""
	}
	full, err := config.NormalizeDomain(name)
	if err != nil || !strings.Contains(full, ".") { // 只有一個 * 的是全部都收，沒有名稱
		return ""
	}
	choices := []string{full}
	if !strings.HasSuffix(full, ".localhost") {
		labels := strings.Split(full, ".")
		end := len(labels) - 1
		if end > 1 && len(labels[end]) == 2 && slices.Contains(secondLevel, labels[end-1]) {
			end--
		}
		own := labels[:end]
		short := own[0]
		if short == "www" && len(own) > 1 {
			short = own[1]
		}
		choices = []string{short + ".localhost", strings.Join(own, ".") + ".localhost", full + ".localhost"}
	}
	for _, d := range choices {
		if !n.used[d] || slices.Contains(mine, d) {
			return d
		}
	}
	for i := 2; ; i++ { // 同一個名稱寫了兩次，例如兩個 port 各一個
		if d := strings.TrimSuffix(choices[0], ".localhost") + "-" + strconv.Itoa(i) + ".localhost"; !n.used[d] {
			return d
		}
	}
}

// ContainerName 是目標像不像 container 的名稱，例如 app:3000。這種要在同一個 container 網路才連得到。
func ContainerName(target string) (name string, ok bool) {
	t, err := config.ParseTarget(target)
	if err != nil || t.Local || strings.Contains(t.Host, ".") {
		return "", false
	}
	_, bad := netip.ParseAddr(t.Host)
	return t.Host, bad != nil
}

var insideRE = regexp.MustCompile(`\{(env|file)\.`)

// ReadsInside 是有沒有用到 Caddy 的 {env.…} 或 {file.…}。執行時會換成 container 裡的內容，例如 devdomain-host 的 token，
// 檔案可能是別人給的，不能讓它把這些送出去。
func ReadsInside(text string) bool { return insideRE.MatchString(text) }

// Short 把原文變成一行，太長的截掉。
func Short(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 160 {
		text = string(r[:160]) + "…"
	}
	return text
}

// NewRule 是一條還沒決定要做什麼的規則。
func NewRule(p string) config.Rule {
	return config.Rule{Path: cmp.Or(strings.TrimSuffix(p, "/"), "/"), When: []config.Condition{}, Action: config.NewAction()}
}

// Point 把轉址的目的地也換成新的名稱，不然會轉到真的網站。
func (p *Plan) Point(names *Namer) {
	for i := range p.Sites {
		for _, a := range p.Sites[i].Site.Actions() {
			u, err := url.Parse(a.RedirectTo)
			if err != nil || a.Type != config.TypeRedirect {
				continue
			}
			if to, ok := names.Now[strings.ToLower(u.Hostname())]; ok {
				u.Scheme, u.Host = "https", to
				a.RedirectTo = u.String()
			}
		}
	}
}
