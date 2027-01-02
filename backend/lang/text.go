// Package lang 讓同一句話可以用不同的語言說。
//
// 程式裡直接寫繁體中文原文，翻譯放在這個資料夾，用原文當 key：app 是錯誤訊息和右下角的圖示，
// cli 是指令和給 AI 看的。管理畫面的在 frontend/lang，提示頁的在 backend/pages/lang。怎麼加一種語言寫在 CONTRIBUTING.md。
package lang

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// slot 是執行時才填的內容，例如 {name}。
var slot = regexp.MustCompile(`\{([a-z]+)\}`)

// Text 是一句可以換語言的話，也可以當成錯誤往上拋。
type Text struct {
	source string
	args   []any
	fixed  bool // 別的程式已經說好的，不用再翻
}

// T 是程式裡的一句話。args 照 {name} 在原文第一次出現的順序給，可以是錯誤或另一句 Text。
func T(source string, args ...any) *Text { return &Text{source: source, args: args} }

// Raw 是不用翻的內容，例如資料夾名稱，或別的程式已經翻好的。
func Raw(text string) *Text { return &Text{source: text, fixed: true} }

func (t *Text) Error() string  { return t.In(Source) }
func (t *Text) String() string { return t.In(Source) }

// Wrap 把錯誤變成 Text。本來就是的照原樣。
func Wrap(err error) *Text {
	if t, ok := err.(*Text); ok {
		return t
	}
	return T("{why}", err)
}

// Source 是原文，{name} 還沒填。
func (t *Text) Source() string { return t.source }

// Same 是不是同一句話，填的內容可以不一樣。
func (t *Text) Same(other *Text) bool { return t != nil && !t.fixed && t.source == other.source }

// Arg 是填在第幾個空格的內容，從 0 開始。
func (t *Text) Arg(i int) any { return t.args[i] }

// Unwrap 讓 errors.Is 和 errors.As 找得到裡面的原因。
func (t *Text) Unwrap() (causes []error) {
	for _, a := range t.args {
		if err, ok := a.(error); ok {
			causes = append(causes, err)
		}
	}
	return causes
}

// In 用某一種語言說出來。
func (t *Text) In(c Code) string {
	if t == nil {
		return ""
	}
	if t.fixed {
		return t.source
	}
	values, count := map[string]any{}, 0
	for _, m := range slot.FindAllStringSubmatch(t.source, -1) {
		if _, seen := values[m[1]]; !seen && len(values) < len(t.args) {
			values[m[1]] = t.args[len(values)]
		}
	}
	if n, ok := values["n"].(int); ok {
		count = n
	}
	template := translate(c, t.source, count)
	var b strings.Builder
	put := func(next string) {
		if next == "" {
			return
		}
		if spaced(c) && needsSpace(b.String(), next) {
			b.WriteByte(' ')
		}
		b.WriteString(next)
	}
	last := 0
	for _, at := range slot.FindAllStringSubmatchIndex(template, -1) {
		put(template[last:at[0]])
		if value, ok := values[template[at[2]:at[3]]]; ok {
			put(isolate(c, Say(c, value)))
		} else {
			put(template[at[0]:at[1]])
		}
		last = at[1]
	}
	put(template[last:])
	return b.String()
}

// isolate 阿拉伯文裡的網址和名稱是從左寫到右，包起來旁邊的標點才不會跑到另一邊。
func isolate(c Code, value string) string {
	if !Of(c).RightToLeft() || value == "" {
		return value
	}
	return "\u2068" + value + "\u2069"
}

// needsSpace 中文、日文跟英文、數字之間要空一格。
func needsSpace(before, next string) bool {
	if before == "" {
		return false
	}
	runes := []rune(before)
	a, b := runes[len(runes)-1], []rune(next)[0]
	return (isWide(a) && isWord(b)) || (isWord(a) && isWide(b))
}

func isWide(r rune) bool { return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) }
func isWord(r rune) bool { return r > ' ' && r <= '~' }

// Speaker 是自己知道怎麼用別種語言說的，例如好幾個欄位的錯誤。
type Speaker interface{ In(Code) string }

// Say 用某一種語言說出錯誤或要填進句子裡的內容。沒有翻譯的照原樣，例如作業系統給的原因。
func Say(c Code, what any) string {
	switch x := what.(type) {
	case nil:
		return ""
	case Speaker:
		return x.In(c)
	case interface{ Unwrap() []error }: // errors.Join 的，一行一個
		lines := []string{}
		for _, err := range x.Unwrap() {
			lines = append(lines, Say(c, err))
		}
		return strings.Join(lines, "\n")
	}
	return fmt.Sprint(what)
}

// Words 是並列的幾個東西。中文用頓號隔開，別的語言用自己的符號。
type Words []any

// Join 把一串東西變成 Words。
func Join[T any](items []T) Words {
	out := make(Words, len(items))
	for i, x := range items {
		out[i] = x
	}
	return out
}

func (w Words) In(c Code) string {
	out := make([]string, len(w))
	for i, x := range w {
		out[i] = Say(c, x)
	}
	return strings.Join(out, T("、").In(c))
}

func (w Words) String() string { return w.In(Source) }

// Sentences 把好幾句已經說好的接在一起。中文和日文直接接，別的語言中間要空一格。
func Sentences(c Code, parts ...string) string {
	between := " "
	if spaced(c) {
		between = ""
	}
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), between)
}

// Saved 是存進檔案的一句話：留著原文和內容，之後換語言也翻得出來。
type Saved struct{ *Text }

func (s Saved) MarshalJSON() ([]byte, error) {
	if s.Text == nil {
		return []byte("null"), nil
	}
	return json.Marshal(pack(s.Text))
}

func pack(t *Text) any {
	if t.fixed {
		return t.source
	}
	out := []any{t.source}
	for _, a := range t.args {
		switch x := a.(type) {
		case *Text:
			out = append(out, pack(x))
		case Words:
			out = append(out, x.String())
		case error:
			out = append(out, x.Error())
		default:
			out = append(out, x)
		}
	}
	return out
}

func (s *Saved) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	s.Text, _ = unpack(v).(*Text)
	return nil
}

func unpack(v any) any {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return v
	}
	source, ok := list[0].(string)
	if !ok {
		return v
	}
	args := make([]any, len(list)-1)
	for i, a := range list[1:] {
		args[i] = unpack(a)
		if n, isNumber := a.(float64); isNumber {
			args[i] = int(n)
		}
	}
	if now, ok := renamed()[source]; ok {
		source = now
	}
	return T(source, args...)
}
