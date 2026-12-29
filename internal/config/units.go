package config

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"devdomain/lang"
)

var (
	durationRE = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?(ms|s|m|h|d))+$`)
	dayPartRE  = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)d`)
	sizeRE     = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)(B|KB|MB|GB|KIB|MIB|GIB)?$`)
)

const minute = time.Minute

func tidyDuration(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

func tidySize(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

// ParseSize 把 5MB 這種寫法換成幾個 byte。跟 Caddy 一樣，MB 是 1000 的倍數，MiB 是 1024 的倍數。
func ParseSize(s string) (int64, error) {
	m := sizeRE.FindStringSubmatch(tidySize(s))
	if m == nil {
		return 0, lang.T("大小格式不對：「{what}」", s)
	}
	n, err := strconv.ParseFloat(m[1], 64)
	unit := map[string]float64{"": 1, "B": 1, "KB": 1e3, "MB": 1e6, "GB": 1e9, "KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30}[m[2]]
	return int64(n * unit), err
}

// ParseDuration 比標準函式庫多認得 d（天），跟 Caddy 的寫法一致。
func ParseDuration(s string) (time.Duration, error) {
	if !durationRE.MatchString(s) {
		return 0, lang.T("時間格式不對：「{what}」", s)
	}
	hours := dayPartRE.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseFloat(strings.TrimSuffix(m, "d"), 64)
		return strconv.FormatFloat(n*24, 'f', -1, 64) + "h"
	})
	return time.ParseDuration(hours)
}
