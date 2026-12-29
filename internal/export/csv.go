package export

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/accesslog"
	"devdomain/internal/events"
	"devdomain/internal/stats"
	"devdomain/lang"
)

// bom 讓 Excel 知道是 UTF-8，不然中文會變成亂碼。
const bom = "\ufeff"

// day 是 Excel 認得出是日期的寫法，時間用這台電腦的時區。
const day = "2006-01-02 15:04:05.000"

// sheet 照 RFC 4180 寫：一列一行，用 CRLF 換行，有逗號、引號和換行的用引號包起來。
//
// https://www.rfc-editor.org/rfc/rfc4180
type sheet struct {
	w   io.Writer
	csv *csv.Writer
}

func newSheet(w io.Writer) sheet {
	c := csv.NewWriter(w)
	c.UseCRLF = true
	return sheet{w, c}
}

func (e sheet) head(names ...string) error {
	if _, err := io.WriteString(e.w, bom); err != nil {
		return err
	}
	return e.csv.Write(names)
}

// text 是別人給的內容。= 這種開頭的，Excel 會當成公式執行，前面加一個 ' 就不會。
//
// https://community.owasp.org/attacks/CSV_Injection
func text(s string) string {
	if first, _ := firstRune(s); strings.ContainsRune("=+-@\t\r\n＝＋－＠", first) {
		return "'" + s
	}
	return s
}

func firstRune(s string) (rune, bool) {
	for _, c := range s {
		return c, true
	}
	return -1, false
}

func number(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

// tenth 是毫秒，到小數第一位。
func tenth(ms float64) string { return strconv.FormatFloat(ms, 'f', 1, 64) }

func (e sheet) begin() error {
	return e.head("time", "host", "method", "url", "status", "duration_ms", "wait_ms", "sent_bytes", "received_bytes", "target", "branch", "answered_by", "protocol", "tls", "client_ip", "user", "user_agent", "referer", "content_type", "page", "error", "id")
}

func (e sheet) add(r accesslog.Request) error {
	return e.csv.Write([]string{
		r.Time.Local().Format(day), text(r.Host), text(r.Method), text(r.URL()), strconv.Itoa(r.Status), tenth(r.Millis), tenth(r.Wait), strconv.FormatInt(r.Size, 10), strconv.FormatInt(r.Received, 10),
		text(r.Target), text(r.Branch), r.By, r.Proto, r.TLS, r.IP, text(r.User), text(r.Agent), text(r.Referer), text(r.Type), r.Page, text(r.Error), r.UUID,
	})
}

func (e sheet) end() error {
	e.csv.Flush()
	return e.csv.Error()
}

// Table 是 CSV，統計只有這一種。
var Table = csvFile

// WriteStats 把統計寫成 CSV，每一段時間的每個網域一列。
func WriteStats(w io.Writer, rows []stats.Cell) error {
	return buffered(w, func(b io.Writer) error { return writeStats(b, rows) })
}

func writeStats(w io.Writer, rows []stats.Cell) error {
	e := newSheet(w)
	if err := e.head("time", "host", "requests", "2xx", "3xx", "4xx", "5xx", "aborted", "sent_bytes", "received_bytes", "p50_ms", "p95_ms", "p99_ms"); err != nil {
		return err
	}
	ms := func(n *float64) string {
		if n == nil {
			return ""
		}
		return tenth(*n)
	}
	for _, r := range rows {
		line := []string{r.At.Local().Format("2006-01-02 15:04"), text(r.Host), strconv.FormatInt(r.Count, 10)}
		for _, n := range r.Codes {
			line = append(line, strconv.FormatInt(n, 10))
		}
		if err := e.csv.Write(append(line, strconv.FormatInt(r.Out, 10), strconv.FormatInt(r.In, 10), ms(r.P50), ms(r.P95), ms(r.P99))); err != nil {
			return err
		}
	}
	return e.end()
}

// note 是一件事或一則訊息，三種格式共用。
type note struct {
	at       time.Time
	kind     string // syslog 的 MSGID
	severity int    // syslog 的嚴重程度，越小越嚴重
	app      string
	text     string
	line     []string // CSV 的一列
	json     any
}

func eventNote(e events.Entry, c lang.Code) note {
	problem := ""
	severity := 6
	if e.Bad {
		problem, severity = "yes", 3
	}
	by := events.Who(e.By).In(c)
	said := e.Text
	if by != "" {
		said = lang.T("{what}（{why}）", said, by).In(c)
	}
	return note{at: e.At, kind: e.Kind, severity: severity, app: "devdomain", text: said, json: e, line: []string{e.At.Local().Format(day), e.Kind, text(e.Text), text(by), problem, e.Project, e.Site}}
}

func messageNote(m accesslog.Message) note {
	severity, ok := map[string]int{"DEBUG": 7, "INFO": 6, "WARN": 4, "ERROR": 3}[m.Level]
	if !ok {
		severity = 2 // PANIC 和 FATAL
	}
	return note{at: m.Time, severity: severity, app: "caddy", text: m.Text, json: m, line: []string{m.Time.Local().Format(day), m.Level, text(m.Text)}}
}

// notes 把事件或訊息寫成某一種格式。
type notes struct {
	w      io.Writer
	format Format
	sheet  sheet
	lines  lines
}

func newNotes(w io.Writer, f Format) notes { return notes{w, f, newSheet(w), lines{newJSON(w)}} }

func (n notes) add(x note) error {
	switch n.format.Name {
	case "csv":
		return n.sheet.csv.Write(x.line)
	case "syslog":
		_, err := io.WriteString(n.w, x.syslog())
		return err
	}
	return n.lines.json.Encode(x.json)
}

// syslog 照 RFC 5424 寫一行：<PRI>1 時間 主機 程式 PROCID MSGID 結構化的欄位 訊息。
// 自訂的欄位要有跟 IANA 申請的公司編號，我們沒有，所以不寫。
//
// https://www.rfc-editor.org/rfc/rfc5424
func (x note) syslog() string {
	const local0 = 16
	oneLine := strings.Join(strings.FieldsFunc(x.text, func(c rune) bool { return c == '\n' || c == '\r' }), " ")
	return "<" + strconv.Itoa(local0*8+x.severity) + ">1 " + x.at.Format("2006-01-02T15:04:05.000000Z07:00") + " - " + x.app + " - " + orDash(x.kind) + " - " + bom + oneLine + "\n"
}

// write 寫完全部。each 會把一筆一筆交給它收到的函式。
func (n notes) write(names []string, each func(add func(note) error) error) error {
	if n.format.Name == "csv" {
		if err := n.sheet.head(names...); err != nil {
			return err
		}
	}
	if err := each(n.add); err != nil {
		return err
	}
	return n.sheet.end()
}

// WriteEvents 的 each 會把事件一件一件交出來。
func WriteEvents(w io.Writer, f Format, c lang.Code, each func(func(events.Entry) error) error) error {
	hide := newHider()
	return buffered(w, func(b io.Writer) error {
		return newNotes(b, f).write([]string{"time", "kind", "event", "by", "problem", "project", "site"}, func(add func(note) error) error {
			return each(func(e events.Entry) error {
				e.Text = hide.text(e.Text)
				return add(eventNote(e, c))
			})
		})
	})
}

// WriteMessages 是 Caddy 自己的訊息。
func WriteMessages(w io.Writer, f Format, path string, since time.Time) error {
	hide := newHider()
	return buffered(w, func(b io.Writer) error {
		return newNotes(b, f).write([]string{"time", "level", "message"}, func(add func(note) error) error {
			return accesslog.EachMessage(path, since, func(m accesslog.Message) error {
				m.Text = hide.text(m.Text)
				return add(messageNote(m))
			})
		})
	})
}
