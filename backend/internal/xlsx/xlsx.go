// Package xlsx 寫 Excel 的檔案。只寫匯出用得到的：一張表格，標題列固定在上面，每一欄有自己的寬度和格式。
//
// 格式照 ECMA-376：https://ecma-international.org/publications-and-standards/standards/ecma-376/
package xlsx

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Excel 的上限。https://support.microsoft.com/en-us/office/excel-specifications-and-limits-1672b34d-7043-467e-8e27-269d656771c3
const mostText = 32_767

var mostRows = 1_048_576 // 測試時改小

// Kind 是一欄放什麼。
type Kind int

// 順序跟 styles 裡的 cellXfs 一樣。
const (
	Text   Kind = iota
	Whole       // 整數
	Tenth       // 到小數第一位
	Moment      // 到毫秒的時間
	Minute      // 到分鐘的時間
	header
)

// Column 是一欄。Width 是大約幾個英文字寬。
type Column struct {
	Title string
	Width int
	Kind  Kind
}

// Writer 一列一列寫，資料再多也不會全部放進記憶體。
type Writer struct {
	zip     *zip.Writer
	name    string
	columns []Column
	sheet   *bufio.Writer
	rows    int   // 現在這一張有幾列，包含標題
	done    []int // 寫完的每一張各有幾列
	err     error
}

// New 的 name 是工作表的名稱。
func New(w io.Writer, name string, columns []Column) *Writer {
	x := &Writer{zip: zip.NewWriter(w), name: sheetName(name), columns: columns}
	x.open()
	return x
}

// sheetName 工作表的名稱不能有這些字，最多 31 個字。留一點給後面的編號。
func sheetName(name string) string {
	name = strings.Map(func(c rune) rune {
		if strings.ContainsRune(`[]:*?/\'`, c) {
			return ' '
		}
		return c
	}, name)
	return cut(name, 25)
}

// cut 留下前面 most 個字。Excel 用 UTF-16 算長度。
func cut(s string, most int) string {
	if len(s) <= most {
		return s
	}
	n := 0
	for i, c := range s {
		if n += utf16.RuneLen(c); n > most {
			return s[:i]
		}
	}
	return s
}

func (x *Writer) create(name string) *bufio.Writer {
	f, err := x.zip.Create(name)
	if err != nil {
		x.err = err
		f = io.Discard
	}
	return bufio.NewWriter(f)
}

const head = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

const mainNS = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`

// open 開一張新的工作表，先寫欄寬和標題。
func (x *Writer) open() {
	x.sheet, x.rows = x.create(fmt.Sprintf("xl/worksheets/sheet%d.xml", len(x.done)+1)), 0
	x.sheet.WriteString(head + `<worksheet ` + mainNS + `><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>`)
	titles := make([]any, len(x.columns))
	for i, c := range x.columns {
		fmt.Fprintf(x.sheet, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, c.Width)
		titles[i] = c.Title
	}
	x.sheet.WriteString(`</cols><sheetData>`)
	x.row(titles, true)
}

func (x *Writer) shut() {
	fmt.Fprintf(x.sheet, `</sheetData><autoFilter ref="A1:%s%d"/></worksheet>`, letters(len(x.columns)), x.rows)
	if err := x.sheet.Flush(); err != nil && x.err == nil {
		x.err = err
	}
	x.done = append(x.done, x.rows)
}

// Row 寫一列。放得進去的有 string、int、int64、float64、*float64 和 time.Time，nil 和空字串是空的一格。
func (x *Writer) Row(cells ...any) error {
	if x.rows == mostRows {
		x.shut()
		x.open()
	}
	x.row(cells, false)
	return x.err
}

func (x *Writer) row(cells []any, title bool) {
	x.rows++
	fmt.Fprintf(x.sheet, `<row r="%d">`, x.rows)
	for i, cell := range cells {
		style := x.columns[i].Kind
		if title {
			style = header
		}
		at := fmt.Sprintf(`<c r="%s%d" s="%d"`, letters(i+1), x.rows, style)
		switch v := cell.(type) {
		case string:
			if v != "" {
				x.sheet.WriteString(at + ` t="inlineStr"><is><t xml:space="preserve">`)
				xml.EscapeText(x.sheet, []byte(plain(cut(v, mostText)))) // 寫不進去的話，Flush 會說
				x.sheet.WriteString(`</t></is></c>`)
			}
		case int:
			x.number(at, strconv.Itoa(v))
		case int64:
			x.number(at, strconv.FormatInt(v, 10))
		case float64:
			x.number(at, strconv.FormatFloat(v, 'f', -1, 64))
		case *float64:
			if v != nil {
				x.number(at, strconv.FormatFloat(*v, 'f', -1, 64))
			}
		case time.Time:
			x.number(at, strconv.FormatFloat(serial(v), 'f', 9, 64))
		}
	}
	if _, err := x.sheet.WriteString(`</row>`); err != nil && x.err == nil {
		x.err = err
	}
}

func (x *Writer) number(at, value string) { x.sheet.WriteString(at + `><v>` + value + `</v></c>`) }

// plain 避開 Excel 自己的跳脫寫法。內容剛好有 _x0041_ 的話，不處理會變成 A。
func plain(s string) string { return strings.ReplaceAll(s, "_x", "_x005F_x") }

// serial 是 Excel 存日期的方式：從 1899-12-30 開始過了幾天。Excel 沒有時區，寫這台電腦看到的時間。
func serial(t time.Time) float64 {
	t = t.Local()
	wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
	return wall.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Seconds() / (24 * 60 * 60)
}

// letters 是第幾欄的代號，1 是 A，27 是 AA。
func letters(n int) (out string) {
	for ; n > 0; n = (n - 1) / 26 {
		out = string(rune('A'+(n-1)%26)) + out
	}
	return out
}

const styles = head + `<styleSheet ` + mainNS + `>` +
	`<numFmts count="3"><numFmt numFmtId="164" formatCode="yyyy\-mm\-dd\ hh:mm:ss.000"/><numFmt numFmtId="165" formatCode="yyyy\-mm\-dd\ hh:mm"/><numFmt numFmtId="166" formatCode="0.0"/></numFmts>` +
	`<fonts count="2"><font><sz val="11"/><name val="Calibri"/><family val="2"/></font><font><b/><sz val="11"/><name val="Calibri"/><family val="2"/></font></fonts>` +
	`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFEFEFEF"/><bgColor indexed="64"/></patternFill></fill></fills>` +
	`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="6">` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
	`<xf numFmtId="1" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="166" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="165" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/>` +
	`</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`

const relations = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
const kinds = `http://schemas.openxmlformats.org/officeDocument/2006/relationships`
const parts = `application/vnd.openxmlformats-officedocument.spreadsheetml.`

// Close 寫完最後的部分。沒有呼叫的話，檔案打不開。
func (x *Writer) Close() error {
	x.shut()
	var types, sheets, links, names strings.Builder
	for i, rows := range x.done {
		n, name := i+1, x.name
		if i > 0 {
			name += " " + strconv.Itoa(n)
		}
		var safe strings.Builder
		xml.EscapeText(&safe, []byte(name)) // strings.Builder 不會失敗
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="%sworksheet+xml"/>`, n, parts)
		fmt.Fprintf(&sheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, safe.String(), n, n)
		fmt.Fprintf(&links, `<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, n, kinds, n)
		fmt.Fprintf(&names, `<definedName name="_xlnm._FilterDatabase" localSheetId="%d" hidden="1">'%s'!$A$1:$%s$%d</definedName>`, i, safe.String(), letters(len(x.columns)), rows)
	}
	for _, f := range [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="` + parts + `sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="` + parts + `styles+xml"/>` + types.String() + `</Types>`},
		{"_rels/.rels", relations + `<Relationship Id="rId1" Type="` + kinds + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook ` + mainNS + ` xmlns:r="` + kinds + `"><sheets>` + sheets.String() + `</sheets><definedNames>` + names.String() + `</definedNames></workbook>`},
		{"xl/_rels/workbook.xml.rels", relations + links.String() + fmt.Sprintf(`<Relationship Id="rId%d" Type="%s/styles" Target="styles.xml"/></Relationships>`, len(x.done)+1, kinds)},
		{"xl/styles.xml", strings.TrimPrefix(styles, head)},
	} {
		b := x.create(f[0])
		b.WriteString(head + f[1])
		if err := b.Flush(); err != nil && x.err == nil {
			x.err = err
		}
	}
	if err := x.zip.Close(); err != nil && x.err == nil {
		x.err = err
	}
	return x.err
}
