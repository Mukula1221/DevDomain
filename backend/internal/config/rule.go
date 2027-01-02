package config

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"devdomain/lang"
)

// 條件看請求的哪個地方。
const (
	KindMethod = "method"
	KindHeader = "header"
	KindQuery  = "query"
	KindCookie = "cookie"
)

// 條件怎麼比對。
const (
	OpIs      = "is"
	OpNot     = "not"
	OpHas     = "has"
	OpMatch   = "match" // 正規表示式
	OpExists  = "exists"
	OpMissing = "missing"
)

var (
	Kinds = []string{KindMethod, KindHeader, KindQuery, KindCookie}
	Ops   = []string{OpIs, OpNot, OpHas, OpMatch, OpExists, OpMissing}
)

// Condition 是路徑規則的一個條件。
type Condition struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"` // 標頭、網址參數或 cookie 的名稱。方法沒有名稱
	Op    string `json:"op"`
	Value string `json:"value"`
}

// Methods 是條件寫的方法，可以寫好幾個。
func (c Condition) Methods() []string { return strings.Fields(c.Value) }

var (
	methodRE = regexp.MustCompile(`^[A-Z]{1,20}$`)
	nameRE   = regexp.MustCompile(`^[^\s{}"'` + "`" + `=&;,\\]{1,100}$`) // 網址參數和 cookie 的名稱
)

// Key 分辨是不是同一條規則：路徑和條件都一樣。
func (r Rule) Key() string {
	b, err := json.Marshal([]any{r.Path, r.Exact, append([]Condition{}, r.When...)}) // nil 和空的要一樣
	if err != nil {
		panic(err) // 只有文字和布林值，不會發生
	}
	return string(b)
}

// Whole 是整個網域，不分路徑。
func (r Rule) Whole() bool { return r.Path == "/" && !r.Exact }

func (r *Rule) normalize() {
	r.Path = normalizePath(r.Path)
	r.Rewrite = strings.TrimSpace(r.Rewrite)
	if r.Rewrite != "" {
		r.Rewrite = normalizePath(r.Rewrite)
		r.StripPrefix = false
	}
	if r.When == nil {
		r.When = []Condition{}
	}
	for i := range r.When {
		c := &r.When[i]
		c.Name, c.Value = strings.TrimSpace(c.Name), strings.TrimSpace(c.Value)
		switch {
		case c.Kind == KindMethod:
			c.Name = ""
			c.Value = strings.ToUpper(strings.Join(strings.FieldsFunc(c.Value, func(r rune) bool { return r == ',' || r == ' ' }), " "))
			if c.Op != OpNot {
				c.Op = OpIs
			}
		case c.Op == OpExists || c.Op == OpMissing:
			c.Value = ""
		}
	}
	r.Action.normalize()
}

func validateWhen(list []Condition, report func(msg *lang.Text)) {
	for _, c := range list {
		if why := c.problem(); why != nil {
			report(why)
			return
		}
	}
}

func (c Condition) problem() *lang.Text {
	switch {
	case !slices.Contains(Kinds, c.Kind) || !slices.Contains(Ops, c.Op):
		return lang.T("「{what}」不是可以選的值", c.Kind+" "+c.Op)
	case c.Kind == KindMethod:
		if len(c.Methods()) == 0 || slices.ContainsFunc(c.Methods(), func(m string) bool { return !methodRE.MatchString(m) }) {
			return lang.T("方法格式例如 GET 或 GET POST")
		}
		return nil
	case c.Name == "":
		return lang.T("尚未填寫條件名稱")
	case c.Kind == KindHeader && !headerRE.MatchString(c.Name), c.Kind != KindHeader && !nameRE.MatchString(c.Name):
		return lang.T("條件名稱「{name}」格式錯誤", c.Name)
	case strings.ContainsAny(c.Value, "\r\n"):
		return lang.T("條件的內容不能換行")
	case c.Op == OpMatch:
		if _, err := regexp.Compile(c.Value); err != nil || c.Value == "" {
			return lang.T("「{what}」不是有效的正規表示式", c.Value)
		}
	case c.Op == OpHas && c.Value == "":
		return lang.T("尚未填寫條件內容")
	}
	return nil
}
