package config

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"devdomain/lang"
)

// NoteMax 是一段說明最多幾個字。網域、專案、群組和 container 的都一樣。
const NoteMax = 100

var lineBreaks = regexp.MustCompile(`\s*[\r\n]+\s*`)

// CleanNote 把說明變成一行，清單上才放得下。
func CleanNote(text string) string {
	return strings.TrimSpace(lineBreaks.ReplaceAllString(strings.TrimSpace(text), " "))
}

// NoteProblem 是說明哪裡不對，沒有問題是 nil。
func NoteProblem(text string) *lang.Text {
	if utf8.RuneCountInString(text) > NoteMax {
		return lang.T("說明最多{n}個字", NoteMax)
	}
	return nil
}
