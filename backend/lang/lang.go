package lang

import (
	"cmp"
	"embed"
	"encoding/json"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Code 是語言的代碼。空白當成原文。
type Code string

const (
	Source  Code = "zh-TW" // 程式裡寫的
	English Code = "en"

	hokkien Code = "nan-TW"
)

//go:embed languages.json renamed.json app cli
var files embed.FS

// Language 是一種支援的語言。
type Language struct {
	Code Code   `json:"code"`
	Name string `json:"name"` // 用它自己的寫法
	Tag  string `json:"tag"`  // 寫在網頁的 lang 屬性
}

// known 用語言代碼的第一段找，例如 pt-PT 和 pt-BR 都是 pt。
var known = func() (all map[string]Language) {
	b, err := files.ReadFile("languages.json")
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err != nil {
		panic(err) // 編譯時就包進來了，內容不對的話測試會先發現
	}
	return all
}()

// Of 是某個代碼的語言。沒有支援的是空的。
func Of(c Code) Language {
	if l := known[base(string(c))]; l.Code == c {
		return l
	}
	return Language{}
}

// Valid 是不是支援的語言。
func Valid(c Code) bool { return Of(c).Code != "" }

// ReadChoice 讀使用者選的語言。沒有選過，或內容看不懂時是空白。
func ReadChoice(file string) Code {
	b, _ := os.ReadFile(file) // 沒有選過就沒有這個檔
	if c := Code(strings.TrimSpace(string(b))); Valid(c) {
		return c
	}
	return ""
}

// RightToLeft 是不是從右寫到左。
func (l Language) RightToLeft() bool { return l.Code == "ar" }

func base(tag string) string {
	first, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
	first, _, _ = strings.Cut(first, "_") // 環境變數寫成 zh_TW.UTF-8
	first, _, _ = strings.Cut(first, ".")
	return first
}

// Pick 選第一個有支援的語言。都沒有就用英文。
func Pick(wanted ...string) Code {
	for _, tag := range wanted {
		if l, ok := known[base(tag)]; ok {
			return l.Code
		}
	}
	return English
}

// FromHeader 照瀏覽器的 Accept-Language 選。沒有送這個標頭時是空白。
func FromHeader(accept string) Code {
	type choice struct {
		tag  string
		rank float64
	}
	var all []choice
	for part := range strings.SplitSeq(accept, ",") {
		tag, more, _ := strings.Cut(strings.TrimSpace(part), ";")
		if tag == "" || tag == "*" { // * 是都可以，等於沒有說
			continue
		}
		rank := 1.0
		if q, ok := strings.CutPrefix(strings.TrimSpace(more), "q="); ok {
			rank, _ = strconv.ParseFloat(q, 64) // 看不懂的排最後
		}
		all = append(all, choice{tag, rank})
	}
	if len(all) == 0 {
		return ""
	}
	slices.SortStableFunc(all, func(a, b choice) int { return cmp.Compare(b.rank, a.rank) })
	tags := make([]string, len(all))
	for i, x := range all {
		tags[i] = x.tag
	}
	return Pick(tags...)
}

// FromEnv 是環境變數 DEVDOMAIN_LANG 指定的語言，沒有指定是空白。
func FromEnv() Code {
	if v := os.Getenv("DEVDOMAIN_LANG"); v != "" {
		return Pick(v)
	}
	return ""
}

// Console 是指令和記錄要用的語言：先看環境變數，再看系統的。
func Console() Code { return Short(cmp.Or(FromEnv(), System(), English)) }

// Short 給只有中文和英文的地方用，例如指令和給 AI 看的說明。
func Short(c Code) Code {
	if c == "" || c == Source || c == hokkien {
		return Source
	}
	return English
}

// forms 是一句翻譯。有數量的句子，單數和複數各有一種說法。
type forms struct {
	one  string
	each map[string]string
}

func (f *forms) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '{' {
		return json.Unmarshal(b, &f.each)
	}
	return json.Unmarshal(b, &f.one)
}

func (f forms) say(c Code, n int) string {
	if f.each == nil {
		return f.one
	}
	return cmp.Or(f.each[plural(c, n)], f.each["other"])
}

var (
	loading sync.Mutex
	loaded  = map[Code]map[string]forms{}
)

// renamed 是 0.26.0 改過說法、而且會存進事件和變更紀錄的句子，舊的對到新的。以前存的還是舊的原文，不換就找不到翻譯。
var renamed = sync.OnceValue(func() map[string]string {
	all := map[string]string{}
	b, err := files.ReadFile("renamed.json")
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err != nil {
		panic(err) // 編譯時就包進來了，內容不對的話測試會先發現
	}
	return all
})

// words 是某種語言的全部翻譯，第一次用到才讀。
func words(c Code) map[string]forms {
	loading.Lock()
	defer loading.Unlock()
	if all, ok := loaded[c]; ok {
		return all
	}
	all := map[string]forms{}
	for _, folder := range []string{"cli", "app"} { // 兩邊都有的用 app 的
		b, err := files.ReadFile(folder + "/" + string(c) + ".json")
		if err != nil {
			continue // cli 只有英文
		}
		if err := json.Unmarshal(b, &all); err != nil {
			panic(err) // 編譯時就包進來了，內容不對的話測試會先發現
		}
	}
	loaded[c] = all
	return all
}

// translate 找出一句話的翻譯，{name} 還沒填。沒有翻譯的用英文，再沒有就用原文。
func translate(c Code, source string, n int) string {
	if c != "" && c != Source {
		for _, one := range []Code{c, English} {
			if f, ok := words(one)[source]; ok {
				return f.say(one, n)
			}
		}
	}
	text, _, _ := strings.Cut(source, "｜") // 後面是給翻譯的人看的說明
	return text
}

// spaced 是這種語言的字和英文、數字之間要不要空一格。
func spaced(c Code) bool { return c == "" || c == Source || c == hokkien || c == "ja" }

// plural 是數量要用哪一種說法，照 Unicode CLDR 的規則。只處理整數。
func plural(c Code, n int) string {
	last, tens := n%10, n%100
	few := last >= 2 && last <= 4 && (tens < 12 || tens > 14)
	switch c {
	case "fr", "pt-BR", "hi":
		if n == 0 || n == 1 {
			return "one"
		}
	case "en", "de", "es", "it", "tr":
		if n == 1 {
			return "one"
		}
	case "ru":
		switch {
		case last == 1 && tens != 11:
			return "one"
		case few:
			return "few"
		}
		return "many"
	case "pl":
		switch {
		case n == 1:
			return "one"
		case few:
			return "few"
		}
		return "many"
	case "ar":
		switch {
		case n == 0:
			return "zero"
		case n == 1:
			return "one"
		case n == 2:
			return "two"
		case tens >= 3 && tens <= 10:
			return "few"
		case tens >= 11:
			return "many"
		}
	}
	return "other"
}

// Files 是翻譯檔，測試用。
func Files() fs.FS { return files }
