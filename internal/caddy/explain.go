package caddy

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/caddy/caddyfile"
	"devdomain/internal/caddy/command"
	"devdomain/internal/config"
	"devdomain/lang"
)

var (
	// 位置有兩種寫法：「Caddyfile:5: 原因」和「原因, at Caddyfile:5」。從 stdin 讀的檔名是 -。
	positionRE     = regexp.MustCompile(`(?:, at )?(?:Caddyfile|-):([0-9]+)(?:: )?`)
	unrecognizedRE = regexp.MustCompile(`unrecognized (?:directive|global option|subdirective|servers option)[^:']*:? '?([^\s',]+)`)
	portBusyRE     = regexp.MustCompile(`listen (?:tcp|udp)[0-9]* \S*:([0-9]+): bind: (address already in use|permission denied)`)
	noiseRE        = regexp.MustCompile(`^(?:loading (?:new )?config: |adapting config using caddyfile(?: adapter)?: |parsing caddyfile tokens for '[^']*': | - are you sure your Caddyfile structure \(nesting and braces\) is correct\?| import chain: \[.*\]$)`)
)

// explain 把 Caddy 的錯誤換成看得懂的說法。能對到使用者寫的那一行時，會指出是哪個欄位。
func explain(err error, out caddyfile.Output) error {
	var bad *command.ConfigError
	if !errors.As(err, &bad) {
		return err
	}
	if m := portBusyRE.FindStringSubmatch(bad.Message); m != nil {
		if m[2] == "permission denied" {
			return lang.T("沒有權限使用 port {port}", m[1])
		}
		return lang.T("port {port}已經被別的程式佔用", m[1])
	}
	if p, ok := unbalanced(out); ok {
		return config.Problems{p}
	}

	raw, line := tidy(bad.Message)
	reason, unknown := lang.Raw(raw), ""
	if m := unrecognizedRE.FindStringSubmatch(raw); m != nil {
		unknown = m[1]
		reason = lang.T("Caddy 不認得「{name}」", unknown)
	}
	if from, ok := locate(out, line, unknown); ok {
		return config.Problems{config.NewProblem(from.Site, from.Field, lang.T("第{line}行：{reason}", from.Line, reason))}
	}
	return lang.T("Caddy 不接受這份設定：{reason}", reason)
}

// Reason 從 Caddy 印出來的訊息裡找出起不來的原因。找不到是 nil。
func Reason(printed string) error {
	if msg := command.LastError(printed); msg != "" {
		return explain(&command.ConfigError{Message: msg}, Output{})
	}
	return nil
}

func tidy(msg string) (reason string, line int) {
	for {
		loc := noiseRE.FindStringIndex(msg)
		if loc == nil {
			break
		}
		msg = msg[loc[1]:]
	}
	if m := positionRE.FindStringSubmatchIndex(msg); m != nil {
		line, _ = strconv.Atoi(msg[m[2]:m[3]])
		if m[0] == 0 {
			msg = msg[m[1]:]
		} else {
			msg = msg[:m[0]]
		}
	}
	msg, _, _ = strings.Cut(msg, " - are you sure")
	return strings.TrimSpace(msg), line
}

// locate 找出使用者寫的是哪一行。Caddy 有時會報到下一行，所以不認得的指令直接用名稱找。
func locate(out caddyfile.Output, line int, unknown string) (caddyfile.Origin, bool) {
	if unknown != "" {
		lines := strings.Split(out.Text, "\n")
		for _, n := range sortedLines(out) {
			if first, _, _ := strings.Cut(strings.TrimSpace(lines[n-1]), " "); first == unknown {
				return out.Origins[n], true
			}
		}
	}
	for n := line; n > 0 && n >= line-1; n-- {
		if from, ok := out.Origins[n]; ok {
			return from, true
		}
	}
	return caddyfile.Origin{}, false
}

func sortedLines(out caddyfile.Output) []int {
	ns := make([]int, 0, len(out.Origins))
	for n := range out.Origins {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	return ns
}

// unbalanced 找出大括號沒有成對的欄位。少一個 } 的時候，Caddy 報的位置會跑到很後面。
func unbalanced(out caddyfile.Output) (config.Problem, bool) {
	type key struct{ site, field string }
	lines := strings.Split(out.Text, "\n")
	depth := map[key]int{}
	var order []key
	for _, n := range sortedLines(out) {
		from := out.Origins[n]
		k := key{from.Site, from.Field}
		if _, seen := depth[k]; !seen {
			depth[k] = 0
			order = append(order, k)
		}
		depth[k] += caddyfile.BraceChange(lines[n-1])
		if depth[k] < 0 {
			return config.NewProblem(k.site, k.field, lang.T("第{line}行：多了一個 }", from.Line)), true
		}
	}
	for _, k := range order {
		if depth[k] > 0 {
			return config.NewProblem(k.site, k.field, lang.T("大括號沒有成對，少了結尾的 }")), true
		}
	}
	return config.Problem{}, false
}
