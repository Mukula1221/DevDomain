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
)

// param 是一個可以用「參數=值」修改的欄位，名稱跟匯出檔裡的一樣。
type param struct {
	name  string
	value reflect.Value
}

// 這些欄位由程式自己管理，或有專用的指令。
var hidden = []string{"id", "rev", "paused", "rules", "passwordHash", "project", "server"}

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
				out = append(out, param{name, v.Field(i)})
			}
		}
	}
	walk(reflect.ValueOf(v).Elem())
	return out
}

// choices 是只能從幾個值裡面選的參數。
var choices = map[string][]string{
	"type":         {config.TypeProxy, config.TypeFiles, config.TypeRedirect, config.TypeRespond},
	"scheme":       {"http", "https", "h2c"},
	"https":        {config.HTTPSRedirect, config.HTTPSBoth, config.HTTPSOff},
	"minTLS":       {"", "tls1.2", "tls1.3"},
	"hostHeader":   {config.HostAuto, config.HostKeep, config.HostTarget, config.HostCustom},
	"verifyTarget": {config.VerifyAuto, config.VerifyOn, config.VerifyOff},
	"balance":      config.Balances,
	"logLevel":     config.LogLevels,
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
	default:
		return fmt.Sprint(v)
	}
}

func (p param) set(raw string) error {
	switch p.value.Interface().(type) {
	case string:
		if allowed, ok := choices[p.name]; ok && !slices.Contains(allowed, raw) {
			return fmt.Errorf("%s 只能填 %s", p.name, strings.Trim(strings.Join(allowed, "、"), "、"))
		}
		p.value.SetString(raw)
	case bool:
		switch strings.ToLower(raw) {
		case "true", "on", "yes", "1":
			p.value.SetBool(true)
		case "false", "off", "no", "0":
			p.value.SetBool(false)
		default:
			return fmt.Errorf("%s 只能填 on 或 off", p.name)
		}
	case int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("%s 要填數字", p.name)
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
	default:
		return fmt.Errorf("%s 不能用指令修改", p.name)
	}
	return nil
}

// parseHeaders 讀「X-A: 1; +X-B: 2; -X-C」。直接給 JSON 也可以，內容有分號時才需要。
func parseHeaders(raw string) ([]config.HeaderRule, error) {
	out := []config.HeaderRule{}
	if strings.HasPrefix(strings.TrimSpace(raw), "[") {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, fmt.Errorf("標頭的 JSON 讀不懂：%w", err)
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
			return nil, fmt.Errorf("標頭「%s」要寫成 X-Name: 內容", part)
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
			return fmt.Errorf("「%s」要寫成 參數=值", a)
		}
		i := slices.IndexFunc(ps, func(p param) bool { return strings.EqualFold(p.name, name) })
		if i < 0 {
			names := make([]string, len(ps))
			for i, p := range ps {
				names[i] = p.name
			}
			return fmt.Errorf("沒有「%s」這個參數。可以用的有：\n  %s", name, strings.Join(names, "、"))
		}
		if raw == "-" {
			text, err := readStdin()
			if err != nil {
				return errors.Join(errors.New("讀不到 stdin"), err)
			}
			raw = strings.TrimRight(text, "\r\n")
		}
		if err := ps[i].set(raw); err != nil {
			return err
		}
	}
	return nil
}
