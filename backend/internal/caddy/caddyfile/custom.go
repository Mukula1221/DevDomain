package caddyfile

import (
	"slices"
	"strings"
)

type sourceLine struct {
	number int // 使用者寫的第幾行，從 1 開始
	text   string
}

func split(block string) []sourceLine {
	if block == "" {
		return nil
	}
	var out []sourceLine
	for i, l := range strings.Split(block, "\n") {
		out = append(out, sourceLine{number: i + 1, text: strings.TrimRight(l, " \t\r")})
	}
	return out
}

// 這些指令只能直接寫在網域底下，不能放進 route。
var siteLevelDirectives = []string{"bind", "handle_errors", "log", "log_append", "log_skip"}

// partition 把自訂指令分成三堆：TLS 設定、其他只能放在網域底下的，還有要照順序放進 route 的。
func partition(lines []sourceLine) (tls, siteLevel, inRoute []sourceLine) {
	depth, dst := 0, &inRoute
	for _, l := range lines {
		if depth == 0 {
			name, _, _ := strings.Cut(strings.TrimSpace(l.text), " ")
			switch {
			case name == "tls":
				dst = &tls
			case slices.Contains(siteLevelDirectives, name):
				dst = &siteLevel
			default:
				dst = &inRoute
			}
		}
		*dst = append(*dst, l)
		depth = max(0, depth+BraceChange(l.text))
	}
	return tls, siteLevel, inRoute
}

// BraceChange 看這一行讓大括號多一層或少一層。Caddyfile 規定區塊的 { 要在行尾，} 要自己一行。
func BraceChange(line string) int {
	text := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(text, "#"):
		return 0
	case text == "}":
		return -1
	case text == "{" || strings.HasSuffix(text, " {"):
		return 1
	}
	return 0
}
