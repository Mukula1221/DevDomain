// Package term 是指令輸出用的表格和顏色。
package term

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"

	"devdomain/lang"
)

// width 算出文字在終端機裡佔幾格。中文字佔兩格，不這樣算表格會歪掉。
func width(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case r == 0x200d || (r >= 0x300 && r <= 0x36f) || (r >= 0xfe00 && r <= 0xfe0f):
		case r >= 0x1100 && r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3, r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe6f, r >= 0xff00 && r <= 0xff60, r >= 0xffe0 && r <= 0xffe6, r >= 0x1f300 && r <= 0x1faff, r >= 0x20000 && r <= 0x3fffd:
			n += 2
		default:
			n++
		}
	}
	return n
}

func pad(s string, to int) string { return s + strings.Repeat(" ", max(0, to-width(s))) }

// Headed 印出表格，第一列是欄位名稱，用 head 的顏色。
func Headed(w io.Writer, head string, rows [][]string) {
	paint := Painter(w)
	Table(w, rows, func(row, _ int, s string) string {
		if row == 0 {
			return paint(head, s)
		}
		return s
	})
}

// Colored 印出表格，每一列有自己的顏色，只塗在第一列和第 at 欄。
func Colored(w io.Writer, rows [][]string, colors []string, at int) {
	paint := Painter(w)
	Table(w, rows, func(row, col int, s string) string {
		if row == 0 || col == at {
			return paint(colors[row], s)
		}
		return s
	})
}

// Table 印出對齊的欄位。顏色碼不佔寬度，所以用另外的函式加上。
func Table(w io.Writer, rows [][]string, color func(row, col int, s string) string) {
	var widths []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], width(cell))
		}
	}
	for r, row := range rows {
		var b strings.Builder
		for i, cell := range row {
			text := cell
			if i < len(row)-1 {
				text = pad(cell, widths[i])
			}
			if color != nil {
				text = color(r, i, text)
			}
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(text)
		}
		io.WriteString(w, strings.TrimRight(b.String(), " ")+"\n")
	}
}

const (
	Green  = "32"
	Yellow = "33"
	Red    = "31"
	Gray   = "90"
	Bold   = "1"
)

// Painter 只在真的終端機上加顏色。輸出導到檔案或別的程式時，不能混進顏色碼。
func Painter(w io.Writer) func(code, s string) string {
	plain := func(_, s string) string { return s }
	f, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" {
		return plain
	}
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return plain
	}
	return func(code, s string) string { return "\x1b[" + code + "m" + s + "\x1b[0m" }
}

// Clean 拿掉控制字元，只留換行和 tab。別人寫的內容可能會改掉終端機的標題或顏色。
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

// Size 是人看的大小，跟網頁上寫的一樣。
func Size(n int64) string {
	size, units := float64(n), []string{"B", "KB", "MB", "GB"}
	for size >= 1000 && len(units) > 1 {
		size, units = size/1000, units[1:]
	}
	digits := 1
	if units[0] == "B" || size >= 10 {
		digits = 0
	}
	return strconv.FormatFloat(size, 'f', digits, 64) + " " + units[0]
}

// UsageError 是指令的寫法不對，說明之後還要印用法。沒有要另外說明的，Why 是 nil。
type UsageError struct{ Why *lang.Text }

// Usage 回報指令的寫法不對。
func Usage(why *lang.Text) error { return UsageError{why} }

func (e UsageError) Error() string         { return e.Why.String() }
func (e UsageError) In(c lang.Code) string { return e.Why.In(c) }

// Confirm 問使用者要不要繼續。沒有輸入就當成不要。
func Confirm(in io.Reader, out io.Writer, question string) bool {
	io.WriteString(out, question+" [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}
