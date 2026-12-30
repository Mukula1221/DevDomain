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
	"devdomain/internal/xlsx"
	"devdomain/lang"
)

// column 是表格的一欄。CSV 的名稱給程式讀，一直都是英文；Excel 的標題給人看，用使用者的語言。
type column struct {
	name  string
	title *lang.Text
	width int // Excel 的欄寬，大約幾個英文字
	kind  xlsx.Kind
}

var requestColumns = []column{
	{"time", lang.T("時間"), 24, xlsx.Moment}, {"host", lang.T("網域"), 26, xlsx.Text}, {"method", lang.T("方法"), 9, xlsx.Text}, {"url", lang.T("網址"), 60, xlsx.Text}, {"status", lang.T("狀態碼"), 9, xlsx.Whole},
	{"duration_ms", lang.T("回應時間（ms）"), 16, xlsx.Tenth}, {"wait_ms", lang.T("等待時間（ms）"), 16, xlsx.Tenth}, {"sent_bytes", lang.T("送出（byte）"), 14, xlsx.Whole}, {"received_bytes", lang.T("收到（byte）"), 14, xlsx.Whole},
	{"target", lang.T("目標"), 24, xlsx.Text}, {"branch", lang.T("分支"), 18, xlsx.Text}, {"answered_by", lang.T("回應來源"), 16, xlsx.Text}, {"protocol", lang.T("通訊協定"), 11, xlsx.Text}, {"tls", lang.Raw("TLS"), 9, xlsx.Text},
	{"client_ip", lang.T("來源 IP"), 16, xlsx.Text}, {"user", lang.T("帳號"), 14, xlsx.Text}, {"user_agent", lang.T("瀏覽器"), 40, xlsx.Text}, {"referer", lang.T("來源頁"), 40, xlsx.Text}, {"content_type", lang.T("內容類型"), 24, xlsx.Text},
	{"page", lang.T("提示頁"), 12, xlsx.Text}, {"error", lang.T("錯誤"), 40, xlsx.Text}, {"id", lang.T("編號"), 38, xlsx.Text},
}

var statColumns = []column{
	{"time", lang.T("時間"), 18, xlsx.Minute}, {"host", lang.T("網域"), 30, xlsx.Text}, {"requests", lang.T("請求數"), 10, xlsx.Whole}, {"2xx", lang.Raw("2xx"), 9, xlsx.Whole}, {"3xx", lang.Raw("3xx"), 9, xlsx.Whole}, {"4xx", lang.Raw("4xx"), 9, xlsx.Whole},
	{"5xx", lang.Raw("5xx"), 9, xlsx.Whole}, {"aborted", lang.T("中斷"), 9, xlsx.Whole}, {"sent_bytes", lang.T("送出（byte）"), 14, xlsx.Whole}, {"received_bytes", lang.T("收到（byte）"), 14, xlsx.Whole},
	{"p50_ms", lang.T("回應時間中位數（ms）"), 22, xlsx.Tenth}, {"p95_ms", lang.Raw("P95 (ms)"), 11, xlsx.Tenth}, {"p99_ms", lang.Raw("P99 (ms)"), 11, xlsx.Tenth},
}

var eventColumns = []column{
	{"time", lang.T("時間"), 24, xlsx.Moment}, {"kind", lang.T("種類"), 12, xlsx.Text}, {"event", lang.T("事件"), 60, xlsx.Text}, {"by", lang.T("操作者"), 16, xlsx.Text}, {"problem", lang.T("錯誤"), 9, xlsx.Text},
	{"project", lang.T("專案編號"), 16, xlsx.Text}, {"site", lang.T("網域編號"), 16, xlsx.Text},
}

var messageColumns = []column{{"time", lang.T("時間"), 24, xlsx.Moment}, {"level", lang.T("等級"), 10, xlsx.Text}, {"message", lang.T("內容｜Caddy 的訊息"), 100, xlsx.Text}}

// table 一列一列寫成表格。
type table interface {
	row(cells ...any) error
	end() error
}

// newTable 先寫標題列。name 是 Excel 工作表的名稱。
func newTable(w io.Writer, f Format, c lang.Code, name *lang.Text, columns []column) (table, error) {
	if f.Name == csvFile.Name {
		return newSheet(w, columns)
	}
	head := make([]xlsx.Column, len(columns))
	for i, x := range columns {
		head[i] = xlsx.Column{Title: x.title.In(c), Width: x.width, Kind: x.kind}
	}
	return excel{xlsx.New(w, name.In(c), head)}, nil
}

type excel struct{ *xlsx.Writer }

func (e excel) row(cells ...any) error { return e.Row(cells...) }
func (e excel) end() error             { return e.Close() }

// bom 讓 Excel 知道是 UTF-8，不然中文會變成亂碼。
const bom = "\ufeff"

// Excel 認得出是日期的寫法，時間用這台電腦的時區。
const day, minute = "2006-01-02 15:04:05.000", "2006-01-02 15:04"

// sheet 照 RFC 4180 寫 CSV：一列一行，用 CRLF 換行，有逗號、引號和換行的用引號包起來。
//
// https://www.rfc-editor.org/rfc/rfc4180
type sheet struct {
	csv     *csv.Writer
	columns []column
}

func newSheet(w io.Writer, columns []column) (sheet, error) {
	c := csv.NewWriter(w)
	c.UseCRLF = true
	names := make([]string, len(columns))
	for i, x := range columns {
		names[i] = x.name
	}
	if _, err := io.WriteString(w, bom); err != nil {
		return sheet{}, err
	}
	return sheet{c, columns}, c.Write(names)
}

func (e sheet) row(cells ...any) error {
	line := make([]string, len(cells))
	for i, cell := range cells {
		switch v := cell.(type) {
		case string:
			line[i] = text(v)
		case int:
			line[i] = strconv.Itoa(v)
		case int64:
			line[i] = strconv.FormatInt(v, 10)
		case float64:
			line[i] = tenth(v)
		case *float64:
			if v != nil {
				line[i] = tenth(*v)
			}
		case time.Time:
			if line[i] = v.Local().Format(day); e.columns[i].kind == xlsx.Minute {
				line[i] = v.Local().Format(minute)
			}
		}
	}
	return e.csv.Write(line)
}

func (e sheet) end() error {
	e.csv.Flush()
	return e.csv.Error()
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

// requests 把連線寫成表格。
type requests struct {
	w      io.Writer
	format Format
	lang   lang.Code
	table
}

func (e *requests) begin() (err error) {
	e.table, err = newTable(e.w, e.format, e.lang, lang.T("連線"), requestColumns)
	return err
}

func (e *requests) add(r accesslog.Request) error {
	return e.row(
		r.Time, r.Host, r.Method, r.URL(), r.Status, r.Millis, r.Wait, r.Size, r.Received, r.Target, r.Branch, r.By, r.Proto, r.TLS, r.IP, r.User, r.Agent, r.Referer, r.Type, r.Page, r.Error, r.UUID,
	)
}

// Tables 是統計可以匯出成哪幾種。
var Tables = []Format{excelFile, csvFile, jsonLines}

// WriteStats 寫統計，每一段時間的每個網域一列。
func WriteStats(w io.Writer, f Format, c lang.Code, rows []stats.Cell) error {
	return buffered(w, func(b io.Writer) error {
		if f.Name == jsonLines.Name {
			out := newJSON(b)
			for _, r := range rows {
				if err := out.Encode(r); err != nil {
					return err
				}
			}
			return nil
		}
		e, err := newTable(b, f, c, lang.T("統計"), statColumns)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := e.row(r.At, r.Host, r.Count, r.Codes[0], r.Codes[1], r.Codes[2], r.Codes[3], r.Codes[4], r.Out, r.In, r.P50, r.P95, r.P99); err != nil {
				return err
			}
		}
		return e.end()
	})
}

// note 是一件事或一則訊息，每種格式共用。
type note struct {
	at       time.Time
	kind     string // syslog 的 MSGID
	severity int    // syslog 的嚴重程度，越小越嚴重
	app      string
	text     string
	line     []any // 表格的一列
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
	return note{at: e.At, kind: e.Kind, severity: severity, app: "devdomain", text: said, json: e, line: []any{e.At, e.Kind, e.Text, by, problem, e.Project, e.Site}}
}

func messageNote(m accesslog.Message) note {
	severity, ok := map[string]int{"DEBUG": 7, "INFO": 6, "WARN": 4, "ERROR": 3}[m.Level]
	if !ok {
		severity = 2 // PANIC 和 FATAL
	}
	return note{at: m.Time, severity: severity, app: "caddy", text: m.Text, json: m, line: []any{m.Time, m.Level, m.Text}}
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

// writeNotes 把事件或訊息寫成某一種格式。each 會把一筆一筆交給它收到的函式。
func writeNotes(w io.Writer, f Format, c lang.Code, name *lang.Text, columns []column, each func(add func(note) error) error) error {
	return buffered(w, func(b io.Writer) error {
		switch f.Name {
		case syslog.Name:
			return each(func(x note) error {
				_, err := io.WriteString(b, x.syslog())
				return err
			})
		case jsonLines.Name:
			out := newJSON(b)
			return each(func(x note) error { return out.Encode(x.json) })
		}
		e, err := newTable(b, f, c, name, columns)
		if err != nil {
			return err
		}
		if err := each(func(x note) error { return e.row(x.line...) }); err != nil {
			return err
		}
		return e.end()
	})
}

// WriteEvents 的 each 會把事件一件一件交出來。
func WriteEvents(w io.Writer, f Format, c lang.Code, each func(func(events.Entry) error) error) error {
	hide := newHider()
	return writeNotes(w, f, c, lang.T("事件"), eventColumns, func(add func(note) error) error {
		return each(func(e events.Entry) error {
			e.Text = hide.text(e.Text)
			return add(eventNote(e, c))
		})
	})
}

// WriteMessages 是 Caddy 自己的訊息。
func WriteMessages(w io.Writer, f Format, c lang.Code, path string, filter accesslog.Filter, m *accesslog.Meter) error {
	hide := newHider()
	return writeNotes(w, f, c, lang.T("Caddy 訊息"), messageColumns, func(add func(note) error) error {
		return m.EachMessage(path, filter.Since, func(x accesslog.Message) error {
			if !filter.MatchMessage(x) {
				return nil
			}
			x.Text = hide.text(x.Text)
			return add(messageNote(x))
		})
	})
}
