package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/lang"
)

// param 是一個可以用「參數=值」修改的欄位，名稱跟匯出檔裡的一樣。
type param struct {
	name    string
	value   reflect.Value
	choices []string // 只能從這幾個裡面選，不限就是 nil
}

// 這些欄位由程式自己管理，或有專用的指令。
var hidden = []string{"id", "rev", "paused", "rules", "passwordHash", "project", "server", "cert"}

// params 列出 v（指到結構的指標）裡所有可以改的欄位。內層的結構攤平，指令才不用寫一長串。
func params(v any) []param {
	var out []param
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		t := v.Type()
		for i := range t.NumField() {
			f := t.Field(i)
			name := f.Tag.Get("json")
			switch {
			case slices.Contains(hidden, name):
			case f.Type.Kind() == reflect.Struct:
				walk(v.Field(i))
			default:
				out = append(out, param{name, v.Field(i), choices[name]})
			}
		}
	}
	walk(reflect.ValueOf(v).Elem())
	return out
}

// choices 是只能從幾個值裡面選的參數。
var choices = map[string][]string{
	"type":         {config.TypeProxy, config.TypeFiles, config.TypePHP, config.TypeRedirect, config.TypeRespond},
	"scheme":       {"http", "https", "h2c"},
	"https":        {config.HTTPSRedirect, config.HTTPSBoth, config.HTTPSOff},
	"minTLS":       {"", "tls1.2", "tls1.3"},
	"hostHeader":   {config.HostAuto, config.HostKeep, config.HostTarget, config.HostCustom},
	"verifyTarget": {config.VerifyAuto, config.VerifyOn, config.VerifyOff},
	"balance":      config.Balances,
	"limitBy":      config.Limits,
	"logLevel":     config.LogLevels,
	"alertTo":      config.AlertPlaces,

	"protocol":      config.Protocols,
	"tls":           config.TLSModes,
	"targetTLS":     config.TLSModes,
	"proxyProtocol": config.ProxyVersions,
}

// options 是可以填的值，空白的不用列。
func options(allowed []string) lang.Words {
	return lang.Join(slices.DeleteFunc(slices.Clone(allowed), func(v string) bool { return v == "" }))
}

func (p param) String() string {
	switch v := p.value.Interface().(type) {
	case []string:
		return strings.Join(v, ",")
	case []config.HeaderRule:
		var parts []string
		for _, h := range v {
			switch h.Op {
			case "remove":
				parts = append(parts, "-"+h.Name)
			case "add":
				parts = append(parts, "+"+h.Name+": "+h.Value)
			default:
				parts = append(parts, h.Name+": "+h.Value)
			}
		}
		return strings.Join(parts, "; ")
	case []config.Mock, []config.Replace, []config.ErrorPage:
		return listJSON(p.value)
	case map[string]config.Share:
		return sharesText(v)
	default:
		return fmt.Sprint(v)
	}
}

// listJSON 每一筆有好幾個欄位的清單，跟匯出檔一樣用 JSON 寫。
func listJSON(v reflect.Value) string {
	if v.Len() == 0 {
		return ""
	}
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false) // 內容常常是 HTML
	if err := e.Encode(v.Interface()); err != nil {
		panic(err) // 只有基本型別，不會發生
	}
	return strings.TrimSpace(b.String())
}

const listShown = 100

// Short 是列出來看的，很長的清單只印開頭。
func (p param) Short() string {
	text := p.String()
	if letters := []rune(text); strings.HasPrefix(text, "[{") && len(letters) > listShown {
		return string(letters[:listShown]) + "…"
	}
	return text
}

func (p param) set(raw string) error {
	switch p.value.Interface().(type) {
	case string:
		if p.choices != nil && !slices.Contains(p.choices, raw) {
			return lang.T("{name}僅接受{choices}", p.name, options(p.choices))
		}
		p.value.SetString(raw)
	case bool:
		switch strings.ToLower(raw) {
		case "true", "on", "yes", "1":
			p.value.SetBool(true)
		case "false", "off", "no", "0":
			p.value.SetBool(false)
		default:
			return lang.T("{name}僅接受 on 或 off", p.name)
		}
	case int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return lang.T("{name}必須是數字", p.name)
		}
		p.value.SetInt(int64(n))
	case []string:
		list := []string{}
		for part := range strings.SplitSeq(raw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				list = append(list, part)
			}
		}
		p.value.Set(reflect.ValueOf(list))
	case []config.HeaderRule:
		rules, err := parseHeaders(raw)
		if err != nil {
			return err
		}
		p.value.Set(reflect.ValueOf(rules))
	case []config.Mock, []config.Replace, []config.ErrorPage:
		list := reflect.New(p.value.Type())
		if strings.TrimSpace(raw) != "" {
			if err := json.Unmarshal([]byte(raw), list.Interface()); err != nil {
				return lang.T("{name}必須是 JSON 格式：{why}", p.name, err)
			}
		}
		p.value.Set(list.Elem())
	case map[string]config.Share:
		shares, err := parseShares(raw)
		if err != nil {
			return err
		}
		p.value.Set(reflect.ValueOf(shares))
	default:
		return lang.T("無法使用指令修改{name}", p.name)
	}
	return nil
}

// parseHeaders 讀「X-A: 1; +X-B: 2; -X-C」。直接給 JSON 也可以，內容有分號時才需要。
func parseHeaders(raw string) ([]config.HeaderRule, error) {
	out := []config.HeaderRule{}
	if strings.HasPrefix(strings.TrimSpace(raw), "[") {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, lang.T("無法解析標頭的 JSON：{why}", err)
		}
		return out, nil
	}
	for part := range strings.SplitSeq(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		rule := config.HeaderRule{Op: "set"}
		switch part[0] {
		case '-':
			out = append(out, config.HeaderRule{Op: "remove", Name: strings.TrimSpace(part[1:])})
			continue
		case '+':
			rule.Op, part = "add", part[1:]
		}
		name, value, ok := strings.Cut(part, ":")
		if !ok {
			return nil, lang.T("標頭「{part}」的格式應為 X-Name: 內容", part)
		}
		rule.Name, rule.Value = strings.TrimSpace(name), strings.TrimSpace(value)
		out = append(out, rule)
	}
	return out, nil
}

// assign 套用一串「參數=值」。readStdin 給 參數=- 使用，內容很長或有很多行時從 stdin 讀。
func assign(ps []param, args []string, readStdin func() (string, error)) error {
	for _, a := range args {
		name, raw, ok := strings.Cut(a, "=")
		if !ok {
			return lang.T("「{what}」的格式應為 參數=值", a)
		}
		i := slices.IndexFunc(ps, func(p param) bool { return strings.EqualFold(p.name, name) })
		if i < 0 {
			names := make([]string, len(ps))
			for i, p := range ps {
				names[i] = p.name
			}
			return lang.T("沒有「{name}」這個參數。可用的參數：\n  {names}", name, lang.Join(names))
		}
		if raw == "-" {
			text, err := readStdin()
			if err != nil {
				return errors.Join(lang.T("無法讀取 stdin"), err)
			}
			raw = strings.TrimRight(text, "\r\n")
		}
		if err := ps[i].set(raw); err != nil {
			return err
		}
	}
	return nil
}
