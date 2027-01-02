package config

import (
	"regexp"
	"strconv"
	"time"

	"devdomain/lang"
)

// Amount 是 30s、5MB 這種寫法，說出來是「30 秒」「5 MB」。畫面上數字和單位是分開填的，不能叫使用者填 30s。
type Amount string

var (
	amountRE = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)(ms|s|m|h|d|KB|MB|GB)$`)
	unitRE   = regexp.MustCompile(`^(ms|s|m|h|d|B|KB|MB|GB)$`)
)

// AmountOf 換成除得盡的最大單位，例如 90 秒是 90s，不是 1m30s。
func AmountOf(d time.Duration) Amount {
	for _, x := range []struct {
		name string
		size time.Duration
	}{{"d", 24 * time.Hour}, {"h", time.Hour}, {"m", time.Minute}, {"s", time.Second}} {
		if d >= x.size && d%x.size == 0 {
			return Amount(strconv.FormatInt(int64(d/x.size), 10) + x.name)
		}
	}
	return Amount(strconv.FormatInt(d.Milliseconds(), 10) + "ms")
}

// In 換成某一種語言。看不懂的照原樣。
func (a Amount) In(c lang.Code) string {
	m := amountRE.FindStringSubmatch(string(a))
	if m == nil {
		return string(a)
	}
	var n any = m[1]
	if whole, err := strconv.Atoi(m[1]); err == nil { // 英文的單複數要看是幾個
		n = whole
	}
	switch m[2] {
	case "ms":
		return lang.T("{n}毫秒｜時間長度", n).In(c)
	case "s":
		return lang.T("{n}秒｜時間長度", n).In(c)
	case "m":
		return lang.T("{n}分鐘｜時間長度", n).In(c)
	case "h":
		return lang.T("{n}小時｜時間長度", n).In(c)
	case "d":
		return lang.T("{n}天｜時間長度", n).In(c)
	}
	return m[1] + " " + m[2]
}

// between 是超出範圍時的說明。
func between(least, most string) *lang.Text {
	return lang.T("必須介於{min}到{max}", Amount(least), Amount(most))
}

// unfilled 是沒有填數字。畫面上把數字刪掉，會只剩單位。
func unfilled(value string) bool { return value == "" || unitRE.MatchString(value) }

func durationFormat() *lang.Text { return lang.T("時間格式例如 30s、5m、1h") }
func sizeFormat() *lang.Text     { return lang.T("大小格式例如 10MB、512KB") }

// DurationProblem 看時間有沒有在範圍裡，沒問題是 nil。
func DurationProblem(value, least, most string) *lang.Text {
	d, err := ParseDuration(value)
	if err != nil && !unfilled(value) {
		return durationFormat()
	}
	low, _ := ParseDuration(least)
	high, _ := ParseDuration(most)
	if err != nil || d < low || d > high {
		return between(least, most)
	}
	return nil
}

// SizeProblem 看大小有沒有在範圍裡，沒問題是 nil。
func SizeProblem(value, least, most string) *lang.Text {
	n, err := ParseSize(value)
	if err != nil && !unfilled(value) {
		return sizeFormat()
	}
	low, _ := ParseSize(least)
	high, _ := ParseSize(most)
	if err != nil || n < low || n > high {
		return between(least, most)
	}
	return nil
}

// reporter 記下哪一格有什麼問題。
type reporter = func(field string, msg *lang.Text)

// within 檢查時間有沒有在範圍裡。
func within(report reporter, field, value, least, most string) {
	if why := DurationProblem(value, least, most); why != nil {
		report(field, why)
	}
}

// inside 檢查大小有沒有在範圍裡。
func inside(report reporter, field, value, least, most string) {
	if why := SizeProblem(value, least, most); why != nil {
		report(field, why)
	}
}

// checkDuration 檢查可以留空的時間。
func checkDuration(report reporter, field, value string) {
	switch {
	case value == "" || durationRE.MatchString(value):
	case unfilled(value):
		report(field, lang.T("必須填寫數字"))
	default:
		report(field, durationFormat())
	}
}

// requireDuration 檢查一定要填的時間。
func requireDuration(report reporter, field, value string) (time.Duration, bool) {
	d, err := ParseDuration(value)
	switch {
	case err != nil && !unfilled(value):
		report(field, durationFormat())
	case err != nil || d <= 0:
		report(field, lang.T("必須大於 0"))
	default:
		return d, true
	}
	return 0, false
}

// checkSize 檢查可以留空的大小。
func checkSize(report reporter, field, value string) {
	switch {
	case value == "" || sizeRE.MatchString(value):
	case unfilled(value):
		report(field, lang.T("必須填寫數字"))
	default:
		report(field, sizeFormat())
	}
}

// requireSize 檢查一定要填的大小。
func requireSize(report reporter, field, value string) {
	n, err := ParseSize(value)
	switch {
	case err != nil && !unfilled(value):
		report(field, sizeFormat())
	case err != nil || n <= 0:
		report(field, lang.T("必須大於 0"))
	}
}
