package nginx

import (
	"strings"

	"devdomain/internal/moving"
	"devdomain/lang"
)

// directive 是一條指令。有大括號的，裡面的放在 block。
type directive struct {
	line    int
	name    string
	args    []string
	text    string // 原文，沒有包含大括號裡面的
	isBlock bool
	block   []directive
}

// parse 照 nginx 的語法切開：引號、跳脫字元、註解和大括號。指令是什麼意思這裡不管。
func parse(text string) ([]directive, error) {
	p := &parser{text: strings.TrimPrefix(text, "\ufeff"), line: 1}
	return p.list(0)
}

// maxDepth 是大括號最多幾層。真的設定檔不會超過十層，不限制的話，亂寫的檔案會把記憶體用完。
const maxDepth = 50

type parser struct {
	text  string
	at    int
	line  int
	depth int
	count int
}

func (p *parser) next() byte {
	c := p.text[p.at]
	p.at++
	if c == '\n' {
		p.line++
	}
	return c
}

func (p *parser) more() bool { return p.at < len(p.text) }

// skip 跳過空白和註解。
func (p *parser) skip() {
	for p.more() {
		switch p.text[p.at] {
		case ' ', '\t', '\r', '\n':
			p.next()
		case '#':
			for p.more() && p.text[p.at] != '\n' {
				p.next()
			}
		default:
			return
		}
	}
}

// list 讀到這一層結束。opened 是這一層的大括號在哪一行，0 是最外層。
func (p *parser) list(opened int) ([]directive, error) {
	out := []directive{}
	for {
		p.skip()
		if !p.more() {
			if opened > 0 {
				return nil, lang.T("第{line}行的 { 沒有結束", opened)
			}
			return out, nil
		}
		if p.text[p.at] == '}' {
			if p.next(); opened == 0 {
				return nil, lang.T("第{line}行多了一個 }", p.line)
			}
			return out, nil
		}
		d, err := p.directive()
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
}

func (p *parser) directive() (directive, error) {
	d, from := directive{line: p.line}, p.at
	if p.depth++; p.depth > maxDepth {
		return d, lang.T("無法辨識第{line}行", d.line)
	}
	defer func() { p.depth-- }()
	if p.count++; p.count > moving.MaxStatements {
		return d, moving.ErrTooBig
	}
	words := []string{}
	for {
		p.skip()
		if !p.more() || p.text[p.at] == '}' {
			return d, lang.T("第{line}行最後少了 ;", d.line)
		}
		c := p.text[p.at]
		if c != ';' && c != '{' {
			w, err := p.word()
			if err != nil {
				return d, err
			}
			words = append(words, w)
			continue
		}
		d.text = moving.Short(p.text[from:p.at])
		p.next()
		if len(words) == 0 {
			return d, lang.T("無法辨識第{line}行", d.line)
		}
		d.name, d.args = words[0], words[1:]
		if c == ';' {
			return d, nil
		}
		d.isBlock = true
		if strings.HasSuffix(d.name, "_by_lua_block") { // 裡面是 Lua，不是 nginx 的語法
			return d, p.lua(d.line)
		}
		var err error
		d.block, err = p.list(d.line)
		return d, err
	}
}

func (p *parser) lua(opened int) error {
	for depth := 1; depth > 0; {
		if !p.more() {
			return lang.T("第{line}行的 { 沒有結束", opened)
		}
		switch p.next() {
		case '{':
			depth++
		case '}':
			depth--
		}
	}
	return nil
}

// word 讀一個字。沒有引號的讀到空白、; 或 { 為止，${name} 的大括號算在裡面。
func (p *parser) word() (string, error) {
	var b strings.Builder
	opened, quote := p.line, byte(0)
	if c := p.text[p.at]; c == '"' || c == '\'' {
		quote = p.next()
	}
	for p.more() {
		switch c := p.text[p.at]; {
		case c == '\\' && p.at+1 < len(p.text):
			p.next()
			switch e := p.next(); e {
			case '"', '\'', '\\':
				b.WriteByte(e)
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'n':
				b.WriteByte('\n')
			default: // 正規表示式的 \. 和 \d 要留著
				b.WriteByte('\\')
				b.WriteByte(e)
			}
		case quote != 0 && c == quote:
			p.next()
			return b.String(), nil
		case quote == 0 && c == '$' && strings.HasPrefix(p.text[p.at:], "${"):
			for p.more() {
				e := p.next()
				b.WriteByte(e)
				if e == '}' {
					break
				}
			}
		case quote == 0 && strings.IndexByte(" \t\r\n;{", c) >= 0:
			return b.String(), nil
		default:
			b.WriteByte(p.next())
		}
	}
	if quote != 0 {
		return "", lang.T("第{line}行的引號沒有結束", opened)
	}
	return b.String(), nil
}

// scope 是一層設定，找不到的往外找。
type scope struct {
	list  []directive
	outer *scope
}

// own 是只看這一層的。
func (s *scope) own(name string) (out []directive) {
	for _, d := range s.list {
		if d.name == name {
			out = append(out, d)
		}
	}
	return out
}

// near 是往外找最近有寫的那一層。nginx 的 proxy_set_header 這種可以寫好幾條的也一樣：這一層有寫一條，外面的就全部不算。
func (s *scope) near(name string) []directive {
	for x := s; x != nil; x = x.outer {
		if got := x.own(name); len(got) > 0 {
			return got
		}
	}
	return nil
}

// one 是只能寫一條的，沒有寫是 nil。
func (s *scope) one(name string) *directive {
	if got := s.near(name); len(got) > 0 && len(got[len(got)-1].args) > 0 {
		return &got[len(got)-1]
	}
	return nil
}

// first 是第一個參數，沒有寫是空的。
func (s *scope) first(name string) string {
	if d := s.one(name); d != nil {
		return d.args[0]
	}
	return ""
}
