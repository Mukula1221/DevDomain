package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

// parts 把檔案拆開，每一份都要是正確的 XML。
func unpack(t *testing.T, b []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		for d := xml.NewDecoder(bytes.NewReader(text)); ; {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s 不是正確的 XML：%v\n%s", f.Name, err, text)
			}
		}
		out[f.Name] = string(text)
	}
	return out
}

func TestWrite(t *testing.T) {
	var b bytes.Buffer
	x := New(&b, "連線/記錄", []Column{{"時間", 24, Moment}, {"網址", 40, Text}, {"狀態", 8, Whole}, {"回應時間 (ms)", 14, Tenth}, {"P95", 10, Tenth}})
	at := time.Date(2026, 12, 30, 8, 46, 24, 123_000_000, time.Local)
	slow := 12.5
	if err := x.Row(at, "=1+1 <b>&\x00 _x0041_", 502, 2004.1, &slow); err != nil {
		t.Fatal(err)
	}
	var none *float64
	if err := x.Row(at, "", int64(200), 0.0, none); err != nil {
		t.Fatal(err)
	}
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	all := unpack(t, b.Bytes())
	sheet := all["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="A1" s="5" t="inlineStr"><is><t xml:space="preserve">時間</t></is></c>`, `<c r="A2" s="3"><v>46386.365556979</v></c>`,
		`<c r="B2" s="0" t="inlineStr"><is><t xml:space="preserve">=1+1 &lt;b&gt;&amp;` + "\uFFFD" + ` _x005F_x0041_</t></is></c>`, `<c r="C2" s="1"><v>502</v></c>`, `<c r="D2" s="2"><v>2004.1</v></c><c r="E2" s="2"><v>12.5</v></c></row>`,
		`<c r="D3" s="2"><v>0</v></c></row>`, `<col min="2" max="2" width="40" customWidth="1"/>`, `<autoFilter ref="A1:E3"/>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("沒有 %s\n%s", want, sheet)
		}
	}
	if !strings.Contains(all["xl/workbook.xml"], `<sheet name="連線 記錄" sheetId="1" r:id="rId1"/>`) || !strings.Contains(all["xl/styles.xml"], `yyyy\-mm\-dd\ hh:mm:ss.000`) {
		t.Errorf("得到 %v", all)
	}
}

// 一張放不下時，接著放到下一張。
func TestManyRows(t *testing.T) {
	mostRows = 3
	defer func() { mostRows = 1_048_576 }()
	var b bytes.Buffer
	x := New(&b, "連線", []Column{{"狀態", 8, Whole}})
	for i := range 5 {
		if err := x.Row(i); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	all := unpack(t, b.Bytes())
	if last := all["xl/worksheets/sheet3.xml"]; !strings.Contains(last, `<row r="2"><c r="A2" s="1"><v>4</v></c></row></sheetData><autoFilter ref="A1:A2"/>`) {
		t.Errorf("第三張是 %s", last)
	}
	if book := all["xl/workbook.xml"]; !strings.Contains(book, `name="連線 3"`) || strings.Count(book, "<definedName ") != 3 {
		t.Errorf("得到 %s", book)
	}
}

func TestNames(t *testing.T) {
	for n, want := range map[int]string{1: "A", 26: "Z", 27: "AA", 52: "AZ", 703: "AAA"} {
		if got := letters(n); got != want {
			t.Errorf("第 %d 欄得到 %s", n, got)
		}
	}
	if got := cut(strings.Repeat("字", 40), 25); got != strings.Repeat("字", 25) {
		t.Errorf("得到 %s", got)
	}
	if got := cut("a😀b", 2); got != "a" {
		t.Errorf("得到 %s", got)
	}
}
