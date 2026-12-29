package importing

import (
	"regexp"
	"strconv"
	"strings"

	"devdomain/internal/caddy/caddyfile"
	"devdomain/internal/moving"
	"devdomain/lang"
)

// statement 是一條指令。只看換行和大括號切開，參數是什麼意思由 Caddy 說。
type statement struct {
	line  int
	text  string // 第一行，不含結尾的 {
	block bool
	body  []statement
}

func (s statement) name() string {
	name, _, _ := strings.Cut(s.text, " ")
	return name
}

// args 是名稱後面的字，去掉引號。
func (s statement) args() []string {
	out := []string{}
	for i, m := range wordRE.FindAllString(s.text, -1) {
		if i > 0 {
			out = append(out, strings.Trim(m, "\"`"))
		}
	}
	return out
}

var wordRE = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"|`[^`]*`|\\S+")

// write 寫回 Caddyfile。
func (s statement) write(b *strings.Builder, indent string) {
	b.WriteString(indent + s.text)
	if s.block {
		b.WriteString(" {\n")
		for _, x := range s.body {
			x.write(b, indent+"\t")
		}
		b.WriteString(indent + "}")
	}
	b.WriteString("\n")
}

func (s statement) String() string {
	var b strings.Builder
	s.write(&b, "")
	return strings.TrimSuffix(b.String(), "\n")
}

// maxDepth 是大括號最多幾層。
const maxDepth = 50

// line 是一行。引號和 heredoc 裡有換行的，好幾行算一行。
type line struct {
	number int
	text   string
}

func lines(text string) (out []line) {
	all := strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n"), "\n")
	for i := 0; i < len(all); i++ {
		start, l := i, all[i]
		for {
			kept, open := scan(l)
			l = kept
			if open == "" || i+1 >= len(all) {
				break
			}
			i++
			if open == `\` {
				l = strings.TrimSuffix(l, `\`) + strings.TrimSpace(all[i])
				continue
			}
			l += "\n" + all[i]
		}
		if t := strings.TrimSpace(l); t != "" {
			out = append(out, line{start + 1, t})
		}
	}
	return out
}

var heredocRE = regexp.MustCompile(`(?:^|\s)<<([A-Za-z0-9_-]+)$`)

// scan 拿掉註解，看這一行有沒有還沒結束的引號、heredoc 或換行符號。
func scan(l string) (kept, open string) {
	quote, start := byte(0), true
	first, _, more := strings.Cut(l, "\n")
	if m := heredocRE.FindStringSubmatch(first); m != nil {
		rows := strings.Split(l, "\n")
		if !more || !strings.HasPrefix(strings.TrimSpace(rows[len(rows)-1]), m[1]) {
			return l, m[1]
		}
		return l, ""
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		switch {
		case quote == '"' && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case start && (c == '"' || c == '`'):
			quote = c
		case start && c == '#':
			return strings.TrimRight(l[:i], " \t"), ""
		case c == '\\' && i == len(l)-1:
			return l, `\`
		}
		start = c == ' ' || c == '\t' || c == '\n'
	}
	if quote != 0 {
		return l, string(quote)
	}
	return l, ""
}

// tree 照大括號排成一層一層的。
func tree(all []line) ([]statement, error) {
	at, depth := 0, 0
	var read func(opened int) ([]statement, error)
	read = func(opened int) ([]statement, error) {
		if depth++; depth > maxDepth {
			return nil, lang.T("第{line}行看不懂", opened)
		}
		defer func() { depth-- }()
		out := []statement{}
		for at < len(all) {
			l := all[at]
			at++
			change := 0
			if !strings.Contains(l.text, "\n") {
				change = caddyfile.BraceChange(l.text)
			}
			if change < 0 {
				if opened == 0 {
					return nil, lang.T("第{line}行多了一個 }", l.number)
				}
				return out, nil
			}
			s := statement{line: l.number, text: l.text}
			if change > 0 {
				s.text, s.block = strings.TrimSpace(strings.TrimSuffix(l.text, "{")), true
				body, err := read(l.number)
				if err != nil {
					return nil, err
				}
				s.body = body
			}
			out = append(out, s)
		}
		if opened > 0 {
			return nil, lang.T("第{line}行的 { 沒有結束", opened)
		}
		return out, nil
	}
	return read(0)
}

var envRE = regexp.MustCompile(`\{\$([^}:]+)(?::([^}]*))?\}`)

// fillEnv 換掉 {$名稱:預設值}。使用者電腦上的環境變數這裡看不到，只能用預設值。
func fillEnv(text string) (string, []moving.Left) {
	left := []moving.Left{}
	rows := strings.Split(text, "\n")
	for i, row := range rows {
		rows[i] = envRE.ReplaceAllStringFunc(row, func(v string) string {
			m := envRE.FindStringSubmatch(v)
			if !strings.Contains(v, ":") {
				left = append(left, moving.Leave(i+1, moving.Short(row), lang.T("看不到環境變數 {name} 的內容，先當成空白", m[1])))
			}
			return m[2]
		})
	}
	return strings.Join(rows, "\n"), left
}

type expander struct {
	snippets map[string][]statement
	missing  func(statement)
	count    int
}

// expand 把 import 換成片段的內容。沒有這個片段的是別的檔案，不讀。
func (e *expander) expand(body []statement, depth int) (out []statement) {
	for _, s := range body {
		if e.count++; e.count > moving.MaxStatements { // 片段互相引用幾次，就會變成很多
			return out
		}
		if s.name() != "import" {
			s.body = e.expand(s.body, depth)
			out = append(out, s)
			continue
		}
		args := s.args()
		if len(args) == 0 {
			continue
		}
		inside, ok := e.snippets[args[0]]
		if !ok || depth > 10 {
			e.missing(s)
			continue
		}
		out = append(out, e.expand(replaceArgs(inside, args[1:]), depth+1)...)
	}
	return out
}

func replaceArgs(body []statement, args []string) (out []statement) {
	pairs := []string{"{args[:]}", strings.Join(args, " "), "{args.*}", strings.Join(args, " ")}
	for i, a := range args {
		n := strconv.Itoa(i)
		pairs = append(pairs, "{args["+n+"]}", a, "{args."+n+"}", a)
	}
	r := strings.NewReplacer(pairs...)
	for _, s := range body {
		s.text, s.body = r.Replace(s.text), replaceArgs(s.body, args)
		out = append(out, s)
	}
	return out
}
