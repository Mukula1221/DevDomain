package export

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
)

// ncsa 是 Apache 和 nginx 的格式：
//
//	common     %h %l %u %t "%r" %>s %b
//	combined   後面多 "%{Referer}i" "%{User-Agent}i"
//	vcombined  combined 的最前面多 %v:%p
//
// https://httpd.apache.org/docs/2.4/mod/mod_log_config.html
type ncsa struct {
	w    io.Writer
	kind string
	zone *time.Location
}

func (ncsa) begin() error { return nil }
func (ncsa) end() error   { return nil }

func (e ncsa) add(r accesslog.Request) error {
	out := fmt.Sprintf("%s - %s [%s] \"%s %s %s\" %d %s", word(r.IP), word(r.User), r.Start().In(e.zone).Format("02/Jan/2006:15:04:05 -0700"),
		escape(r.Method), escape(r.URI), r.Proto, status(r), dash(r.Size))
	if e.kind != "common" {
		out += fmt.Sprintf(" \"%s\" \"%s\"", escape(orDash(r.Referer)), escape(orDash(r.Agent)))
	}
	if e.kind == "vcombined" {
		out = r.Host + ":" + strconv.Itoa(port(r)) + " " + out
	}
	_, err := io.WriteString(e.w, out+"\n")
	return err
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// dash 沒有內容時寫 -，跟 Apache 的 %b 一樣。
func dash(n int64) string {
	if n == 0 {
		return "-"
	}
	return strconv.FormatInt(n, 10)
}

// word 是沒有用引號包起來的，裡面不能有空格。
func word(s string) string { return strings.ReplaceAll(escape(orDash(s)), " ", "%20") }

// escape 跟 Apache 2.0.46 之後的寫法一樣：引號和反斜線前面加反斜線，看不見的和 ASCII 以外的寫成 \xhh。
func escape(s string) string {
	var b strings.Builder
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < ' ' || c > '~':
			fmt.Fprintf(&b, `\x%02x`, c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// w3c 是 IIS 的格式，欄位和順序跟 IIS 預設的一樣。不能多加：有些工具不看 #Fields，照預設的順序讀，
// 例如 GoAccess，後面多了欄位，花費會變成 0。
//
// https://www.w3.org/TR/WD-logfile.html
// https://learn.microsoft.com/en-us/windows/win32/http/w3c-logging
type w3c struct {
	w       io.Writer
	version string
	now     time.Time
}

const w3cFields = "date time s-ip cs-method cs-uri-stem cs-uri-query s-port cs-username c-ip cs(User-Agent) cs(Referer) sc-status sc-substatus sc-win32-status time-taken"

func (e w3c) begin() error {
	_, err := fmt.Fprintf(e.w, "#Software: DevDomain %s\n#Version: 1.0\n#Date: %s\n#Fields: %s\n", e.version, e.now.UTC().Format(time.DateTime), w3cFields)
	return err
}

func (w3c) end() error { return nil }

func (e w3c) add(r accesslog.Request) error {
	path, query := split(r.URI)
	fields := []string{
		r.Time.UTC().Format(time.DateOnly), r.Time.UTC().Format(time.TimeOnly), "", r.Method, path, query, strconv.Itoa(port(r)), r.User, r.IP, r.Agent, r.Referer,
		strconv.Itoa(status(r)), "0", "0", strconv.FormatInt(int64(r.Millis+0.5), 10),
	}
	for i, f := range fields {
		fields[i] = plus(orDash(f))
	}
	_, err := io.WriteString(e.w, strings.Join(fields, " ")+"\n")
	return err
}

// plus 欄位用空格隔開，內容裡的空格和看不見的字寫成 +，跟 IIS 一樣。
func plus(s string) string {
	return strings.Map(func(c rune) rune {
		if c <= ' ' || c == 0x7f {
			return '+'
		}
		return c
	}, s)
}
