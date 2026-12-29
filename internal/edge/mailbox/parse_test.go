package mailbox

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

func crlf(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

// RFC 2047 第 8 節的例子。
func TestEncodedWords(t *testing.T) {
	for in, want := range map[string]string{
		"(=?ISO-8859-1?Q?a?=)":                              "(a)",
		"(=?ISO-8859-1?Q?a?= b)":                            "(a b)",
		"(=?ISO-8859-1?Q?a?= =?ISO-8859-1?Q?b?=)":           "(ab)",
		"(=?ISO-8859-1?Q?a?=  =?ISO-8859-1?Q?b?=)":          "(ab)",
		"(=?ISO-8859-1?Q?a_b?=)":                            "(a b)",
		"=?ISO-8859-1?Q?Andr=E9?= Pirard":                   "André Pirard",
		"=?US-ASCII*EN?Q?Keith_Moore?=":                     "Keith Moore",
		"=?UTF-8?B?5q2h6L+O5Yqg5YWl?= shop":                 "歡迎加入 shop",
		"=?utf-8?B?5q2h6A==?= =?utf-8?B?v47liqDlhaU=?=":     "歡迎加入", // 有些程式會把一個字切成兩半
		"=?ISO-8859-1?B?SWYgeW91IGNhbiByZWFkIHRoaXMgeW8=?=": "If you can read this yo",
		"plain text":               "plain text",
		"50% off =? not encoded ?": "50% off =? not encoded ?",
		"歡迎":                       "歡迎", // 沒有編碼就直接寫
	} {
		if got := decodeWords(in); got != want {
			t.Errorf("%q 得到 %q，要的是 %q", in, got, want)
		}
	}
	// 標準函式庫不認得的留著原樣，管理畫面交給瀏覽器解
	const big5 = "=?big5?B?xXeq77Vuq2mhag==?="
	if got := decodeWords("Re: " + big5); got != "Re: "+big5 {
		t.Errorf("得到 %q", got)
	}
}

// kinds 是每個附件的「編號 類型 名稱」。
func kinds(m Message) (out []string) {
	for _, p := range m.Parts {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%d %s %s", p.N, p.Type, p.Name)))
	}
	return out
}

func parsed(t *testing.T, raw string) Message {
	t.Helper()
	m, err := read(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// RFC 2049 附錄 A：巢狀的 multipart，有的部分沒有標頭，還有一封信包在裡面。
func TestComplexMultipart(t *testing.T) {
	m := parsed(t, crlf(`MIME-Version: 1.0
From: Nathaniel Borenstein <nsb@nsb.fv.com>
To: Ned Freed <ned@innosoft.com>
Date: Fri, 07 Oct 1994 16:15:05 -0700 (PDT)
Subject: A multipart example
Content-Type: multipart/mixed;
              boundary=unique-boundary-1

This is the preamble area of a multipart message.
Mail readers that understand multipart format
should ignore this preamble.

--unique-boundary-1

  ... Some text appears here ...

--unique-boundary-1
Content-type: text/plain; charset=US-ASCII

This could have been part of the previous part, but
illustrates explicit versus implicit typing of body
parts.

--unique-boundary-1
Content-Type: multipart/parallel; boundary=unique-boundary-2

--unique-boundary-2
Content-Type: audio/basic
Content-Transfer-Encoding: base64

SGVsbG8sIHdvcmxkIQ==

--unique-boundary-2
Content-Type: image/jpeg
Content-Transfer-Encoding: base64

/9j/4AAQ

--unique-boundary-2--

--unique-boundary-1
Content-type: text/enriched

This is <bold><italic>enriched.</italic></bold>

--unique-boundary-1
Content-Type: message/rfc822

From: (mailbox in US-ASCII)
Subject: inner
Content-Type: Text/plain; charset=ISO-8859-1
Content-Transfer-Encoding: Quoted-printable

  ... Additional text in ISO-8859-1 goes here ...

--unique-boundary-1--
`))
	if want := []string{"3 audio/basic", "4 image/jpeg", "5 text/enriched", "6 message/rfc822"}; !slices.Equal(kinds(m), want) {
		t.Errorf("得到 %q", kinds(m))
	}
	if !strings.Contains(m.Text.Text, "Some text appears here") || !strings.Contains(m.Text.Text, "explicit versus implicit") || strings.Contains(m.Text.Text, "preamble") {
		t.Errorf("得到 %q", m.Text.Text)
	}
	if m.Parts[0].Size != 13 || m.HTML {
		t.Errorf("得到 %+v", m.Parts[0])
	}
	if i := slices.IndexFunc(m.Headers, func(f Field) bool { return f.Name == "Content-Type" }); m.Headers[i].Value != "multipart/mixed; boundary=unique-boundary-1" {
		t.Errorf("折成兩行的標頭要接起來：%q", m.Headers[i].Value)
	}
}

const welcome = `From: =?UTF-8?B?6LO854mp57ay56uZ?= <no-reply@shop.test>
To: amy@shop.test
Subject: =?UTF-8?B?5q2h6L+O5Yqg5YWl?= shop
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="mixed"

--mixed
Content-Type: multipart/related; boundary="related"

--related
Content-Type: multipart/alternative; boundary="alt"

--alt
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: base64

6KuL6bue6YCZ6KOh6amX6K2J77yaaHR0cHM6Ly9zaG9wLmxvY2FsaG9zdC92ZXJpZnk/dG9rZW49
YWJjMTIzCg==
--alt
Content-Type: text/html; charset=utf-8
Content-Transfer-Encoding: quoted-printable

<html><head><title>x</title></head><body><p>=E8=AB=8B<a href=3D"https://shop=
.localhost/verify?token=3Dabc123">=E9=BB=9E=E9=80=99=E8=A3=A1</a></p><img src=
=3D"cid:logo@shop"><img src=3D"https://cdn.example.com/x.png"></body></html>
--alt--
--related
Content-Type: image/png; name="logo.png"
Content-Transfer-Encoding: base64
Content-ID: <logo@shop>
Content-Disposition: inline; filename="logo.png"

iVBORw0KGgo=
--related--
--mixed
Content-Type: application/pdf
Content-Transfer-Encoding: base64
Content-Disposition: attachment; filename*=UTF-8''%E7%99%BC%E7%A5%A8.pdf

JVBERi0xLjQK
--mixed
Content-Type: application/octet-stream; name="=?UTF-8?B?5aCx6KGoLnhsc3g=?="
Content-Disposition: attachment

data
--mixed--
`

func TestHTMLWithPicturesAndFiles(t *testing.T) {
	raw := crlf(welcome)
	m := parsed(t, raw)
	if !m.HTML || !m.Remote || !strings.Contains(m.Text.Text, "https://shop.localhost/verify?token=abc123") {
		t.Errorf("得到 %+v", m)
	}
	want := []string{"3 image/png logo.png", "4 application/pdf 發票.pdf", "5 application/octet-stream 報表.xlsx"}
	if !slices.Equal(kinds(m), want) {
		t.Errorf("得到 %q", kinds(m))
	}
	if !m.Parts[0].Inline || m.Parts[1].Inline || m.Parts[1].Size != 9 {
		t.Errorf("得到 %+v", m.Parts)
	}
	page, charset, err := html(strings.NewReader(raw))
	if err != nil || charset != "utf-8" {
		t.Fatal(charset, err)
	}
	if !strings.Contains(string(page), `<img src="data:image/png;base64,iVBORw0KGgo=">`) || !strings.Contains(string(page), `<a href="https://shop.localhost/verify?token=abc123">點這裡</a>`) {
		t.Errorf("得到 %s", page)
	}
	err = part(strings.NewReader(raw), 4, func(name, kind string, body io.Reader) error {
		if b, _ := io.ReadAll(body); string(b) != "%PDF-1.4\n" || name != "發票.pdf" || kind != "application/pdf" {
			t.Errorf("得到 %q %q %q", name, kind, b)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	if err := part(strings.NewReader(raw), 9, nil); !errors.Is(err, ErrNoPart) {
		t.Errorf("沒有這個附件要說，得到 %v", err)
	}
}

// 只有網頁格式的，純文字的地方用網頁轉成的，並說是轉出來的。
func TestTextFromHTML(t *testing.T) {
	m := parsed(t, "Content-Type: text/html\r\n\r\n<p>Hello <b>Amy</b></p>")
	if !m.HTML || !m.Converted || m.Text.Text != "Hello Amy" {
		t.Errorf("得到 %+v", m)
	}
	if m := parsed(t, crlf(welcome)); m.Converted {
		t.Error("有純文字的就用原本的")
	}
	if m := parsed(t, "Content-Type: text/html; charset=big5\r\n\r\n<p>\xc5\x77</p>"); !m.Converted || m.Text.Charset != "big5" || m.Text.Raw != nil {
		t.Errorf("解不開的只說是哪一種編碼：%+v", m.Text)
	}
}

// 內容裡用到的圖片不算附件，沒有用到的才算。寫 inline 還是 attachment 不準，Python 有檔名就寫 attachment。
func TestWhichPicturesAreAttachments(t *testing.T) {
	picture := func(cid, how string) string {
		return "--x\r\nContent-Type: image/png; name=\"" + cid + ".png\"\r\nContent-ID: <" + cid + ">\r\nContent-Disposition: " + how + "\r\n\r\nPNG\r\n"
	}
	raw := "Content-Type: multipart/related; boundary=x\r\n\r\n--x\r\nContent-Type: text/html\r\n\r\n<img src=cid:used><img src='cid:a%20b@shop'>\r\n" +
		picture("used", "attachment") + picture("a b@shop", "inline") + picture("unused", "inline") + "--x--\r\n"
	m := parsed(t, raw)
	if len(m.Parts) != 3 || !m.Parts[0].Inline || !m.Parts[1].Inline || m.Parts[2].Inline {
		t.Errorf("得到 %+v", m.Parts)
	}
	if l, err := summarize(strings.NewReader(raw)); err != nil || l.Files != 1 {
		t.Errorf("得到 %d %v", l.Files, err)
	}
}

func TestSummary(t *testing.T) {
	l, err := summarize(strings.NewReader(crlf(welcome)))
	if err != nil || l.From != "購物網站 <no-reply@shop.test>" || l.Subject != "歡迎加入 shop" || l.Files != 2 || !strings.HasPrefix(l.Preview, "請點這裡驗證：https://shop.localhost/verify") {
		t.Errorf("得到 %+v", l)
	}
	only, err := summarize(strings.NewReader("Subject: x\r\nContent-Type: text/html\r\n\r\n<style>p{color:red}</style><p>Hello&nbsp;<b>Amy</b></p><p>Your code is 123</p>"))
	if err != nil || only.Preview != "Hello Amy Your code is 123" {
		t.Errorf("只有網頁格式的，拿掉標籤：%q", only.Preview)
	}
}

// 標準函式庫不認得的文字編碼，內容照原樣交給瀏覽器，並說是哪一種。
func TestUnknownCharset(t *testing.T) {
	big5 := []byte{0xc5, 0x77, 0xaa, 0xef} // 歡迎
	m := parsed(t, "Subject: x\r\nContent-Type: text/plain; charset=Big5\r\nContent-Transfer-Encoding: base64\r\n\r\n"+base64.StdEncoding.EncodeToString(big5))
	if m.Text.Charset != "big5" || string(m.Text.Raw) != string(big5) || m.Text.Text != "" {
		t.Errorf("得到 %+v", m.Text)
	}
	raw := "Content-Type: text/html; charset=\"Big5\"\r\n\r\n<p>" + string(big5) + "</p>"
	if page, charset, err := html(strings.NewReader(raw)); err != nil || charset != "big5" || !strings.Contains(string(page), string(big5)) {
		t.Errorf("得到 %q %q %v", page, charset, err)
	}
	for charset, body := range map[string]string{"windows-1252": "\x93quoted\x94 \x80 5", "iso-8859-1": "\x93quoted\x94 \x80 5"} {
		if m := parsed(t, "Content-Type: text/plain; charset="+charset+"\r\n\r\n"+body); m.Text.Text != "“quoted” € 5" { // 很多程式寫 iso-8859-1，用的其實是 windows-1252
			t.Errorf("%s 得到 %q", charset, m.Text.Text)
		}
	}
	if m := parsed(t, "Content-Type: text/plain; charset=utf-8\r\n\r\nbad \xff byte"); m.Text.Text != "bad \ufffd byte" {
		t.Errorf("壞掉的字換成問號：%q", m.Text.Text)
	}
	// 編碼的名稱會寫進回應的標頭，不能夾帶別的東西
	if _, charset, _ := html(strings.NewReader("Content-Type: text/html; charset=\"x; y\"\r\n\r\nhi")); charset != "" {
		t.Errorf("得到 %q", charset)
	}
}

// 寫錯的、不完整的信，看得懂多少就顯示多少，不能整封打不開。
func TestBrokenMail(t *testing.T) {
	for name, x := range map[string]struct{ raw, text string }{
		"沒有標頭":            {"\r\njust text", "just text"},
		"標頭那一行沒有冒號":       {"Subject: a\r\nnot a header\r\n\r\nbody", "body"},
		"只有 LF":           {"Subject: a\n\nbody", "body"},
		"類型寫錯":            {"Content-Type: ;;;\r\n\r\nbody", "body"},
		"multipart 沒有結尾":  {"Content-Type: multipart/mixed; boundary=x\r\n\r\n--x\r\n\r\nfirst\r\n--x\r\nContent-Type: text/plain\r\n\r\nsecond", "first"},
		"multipart 沒寫分隔線": {"Content-Type: multipart/mixed\r\n\r\nbody", ""},
		"base64 有雜訊":      {"Content-Transfer-Encoding: base64\r\n\r\naGVs bG8*\r\n", "hello"},
		"base64 結尾少兩個 =":  {"Content-Transfer-Encoding: base64\r\n\r\naGVsbA", "hell"},
		"base64 少了字":      {"Content-Transfer-Encoding: base64\r\n\r\naGVsb", "hel"},
		"沒有這種傳輸編碼":        {"Content-Transfer-Encoding: x-foo\r\n\r\nbody", "body"},
	} {
		m := parsed(t, x.raw)
		if !strings.HasPrefix(m.Text.Text, x.text) {
			t.Errorf("%s：得到 %q", name, m.Text.Text)
		}
	}
	if m := parsed(t, ""); len(m.Headers) != 0 {
		t.Errorf("得到 %+v", m)
	}
}

type unplugged struct{}

func (unplugged) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: "1.eml", Err: errors.New("disk gone")}
}

// 檔案讀不到是真的出錯了，不能當成空白的信。
func TestUnreadableFile(t *testing.T) {
	for _, head := range []string{"Subject: x\r\n\r\nhello", "Content-Type: multipart/mixed; boundary=x\r\n\r\n--x\r\n\r\nhello", "Content-Transfer-Encoding: base64\r\n\r\naGVs"} {
		if _, err := read(io.MultiReader(strings.NewReader(head), unplugged{})); err == nil {
			t.Errorf("%q 要說讀不到", head)
		}
	}
}

// 一層包一層的信，不能把記憶體用光。
func TestDeepNesting(t *testing.T) {
	var b strings.Builder
	for i := range 500 {
		fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=b%d\r\n\r\n--b%d\r\n", i, i)
	}
	b.WriteString("\r\ninside")
	parsed(t, b.String())

	b.Reset()
	b.WriteString("Content-Type: multipart/mixed; boundary=x\r\n\r\n")
	for range 5000 {
		b.WriteString("--x\r\nContent-Type: image/png\r\n\r\n1\r\n")
	}
	if m := parsed(t, b.String()); len(m.Parts) > mostParts {
		t.Errorf("得到 %d 個", len(m.Parts))
	}
}

// 網頁格式的信改成純文字時，連結要留著，才看得出寄了什麼網址。
func TestPlainFromHTML(t *testing.T) {
	got := Plain(`<html><head><title>t</title><style>a{}</style></head><body><h1>Hi&nbsp;Amy</h1><p>Please <a href="https://shop.localhost/verify?a=1&amp;b=2">verify</a>.<br>Thanks</p><ul><li>one</li><li>two</li></ul><!-- hidden --><a href="https://x.test">https://x.test</a><script>alert(1)</script></body></html>`)
	want := "Hi Amy\nPlease verify (https://shop.localhost/verify?a=1&b=2).\nThanks\none\ntwo\nhttps://x.test"
	if got != want {
		t.Errorf("得到\n%s\n要的是\n%s", got, want)
	}
}
