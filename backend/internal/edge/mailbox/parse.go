package mailbox

import (
	"bufio"
	"cmp"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	unescape "html"
)

// Field 是信的一個標頭。
type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Body 是文字內容。不認得的編碼 Text 是空白，Raw 是原本的內容，交給瀏覽器解。
type Body struct {
	Text    string `json:"text"`
	Charset string `json:"charset"` // 只有不認得的才寫
	Raw     []byte `json:"raw,omitempty"`
}

// Part 是附件，或信裡用到的圖片。
type Part struct {
	N      int    `json:"n"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	Inline bool   `json:"inline"` // 顯示在內容裡面的圖片
}

// Message 是解開的一封信。
type Message struct {
	Headers []Field `json:"headers"`
	Text    Body    `json:"text"`
	HTML    bool    `json:"html"`   // 有網頁格式的
	Remote  bool    `json:"remote"` // 網頁格式的內容裡有外面的圖片
	// Converted 是信裡沒有純文字的內容，Text 是從網頁格式轉出來的
	Converted bool   `json:"converted"`
	Parts     []Part `json:"parts"`
}

const (
	deepest    = 20 // multipart 最多包幾層
	mostParts  = 1000
	mostHeader = 1 << 20
	mostText   = 4 << 20  // 文字內容最多顯示這麼多
	mostHTML   = 40 << 20 // 圖片會放進網頁裡面，要大一點
)

// readHeader 讀到空白行為止。看不懂的行跳過，不會因為一行寫錯就整封打不開。
func readHeader(r *bufio.Reader) (fields []Field) {
	for size := 0; size < mostHeader; {
		line, err := r.ReadString('\n')
		size += len(line)
		text := strings.TrimRight(line, "\r\n")
		if text == "" {
			return fields
		}
		if (text[0] == ' ' || text[0] == '\t') && len(fields) > 0 { // 太長折到下一行的
			last := &fields[len(fields)-1]
			last.Value = strings.TrimSpace(last.Value + " " + strings.TrimSpace(text))
		} else if name, value, ok := strings.Cut(text, ":"); ok && name != "" && !strings.ContainsAny(name, " \t") {
			fields = append(fields, Field{name, strings.TrimSpace(value)})
		}
		if err != nil {
			return fields
		}
	}
	return fields
}

func headerOf(fields []Field) func(string) string {
	return func(name string) string {
		for _, f := range fields {
			if strings.EqualFold(f.Name, name) {
				return f.Value
			}
		}
		return ""
	}
}

// leaf 是信裡的一塊內容，不是用來裝別人的那一層。
type leaf struct {
	n        int
	kind     string // text/plain、image/png
	charset  string
	name     string
	cid      string
	attached bool // 說了是附件
	body     io.Reader
}

// text 是信的內容，不是附件。
func (l leaf) text(kind string) bool { return l.kind == kind && !l.attached && l.name == "" }

// errStop 是找到要的了，後面不用看。
var errStop = errors.New("stop")

type walker struct {
	count int
	visit func(leaf) error
}

// walk 依序走過每一塊內容。
func walk(r io.Reader, visit func(leaf) error) ([]Field, error) {
	in := bufio.NewReader(r)
	fields := readHeader(in)
	w := &walker{visit: visit}
	err := w.entity(headerOf(fields), in, "text/plain", 0)
	if errors.Is(err, errStop) {
		err = nil
	}
	return fields, err
}

func (w *walker) entity(get func(string) string, body io.Reader, usual string, depth int) error {
	kind, params, _ := mime.ParseMediaType(cmp.Or(get("Content-Type"), usual)) // 有一個參數寫錯時，類型還是讀得到
	kind = cmp.Or(kind, "text/plain")
	if strings.HasPrefix(kind, "multipart/") && params["boundary"] != "" && depth < deepest {
		usual := "text/plain"
		if kind == "multipart/digest" {
			usual = "message/rfc822"
		}
		for parts := multipart.NewReader(body, params["boundary"]); ; {
			p, err := parts.NextRawPart()
			if err != nil { // 沒有了，或信不完整。前面讀到的照樣顯示
				return unreadable(err)
			}
			if err := w.entity(p.Header.Get, p, usual, depth+1); err != nil {
				return err
			}
		}
	}
	if w.count++; w.count > mostParts {
		return errStop
	}
	how, more, _ := mime.ParseMediaType(get("Content-Disposition"))
	return w.visit(leaf{
		n: w.count, kind: kind, charset: strings.ToLower(params["charset"]), attached: how == "attachment",
		name: decodeWords(cmp.Or(more["filename"], params["name"])), cid: strings.Trim(get("Content-ID"), "<> "),
		body: decodeTransfer(get("Content-Transfer-Encoding"), body),
	})
}

func decodeTransfer(how string, body io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(how)) {
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, &onlyBase64{r: body})
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	}
	return forgiving{body}
}

// onlyBase64 拿掉不是 base64 的字，例如有些程式會多寫空白。結尾少寫的 = 也補上。
type onlyBase64 struct {
	r     io.Reader
	count int
	ended bool
}

func (o *onlyBase64) Read(p []byte) (int, error) {
	if o.ended {
		n := copy(p, "=="[:(4-o.count%4)%4%3]) // 餘 1 是少了字，補了也沒用
		o.count += n
		if o.count%4 != 0 && n > 0 {
			return n, nil
		}
		return n, io.EOF
	}
	n, err := o.r.Read(p)
	kept := 0
	for _, c := range p[:n] {
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=' {
			p[kept] = c
			kept++
		}
	}
	o.count += kept
	if errors.Is(err, io.EOF) {
		o.ended, err = true, nil
	}
	return kept, err
}

// forgiving 解到一半壞掉時，前面的照樣用。
type forgiving struct{ r io.Reader }

func (f forgiving) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if err != nil {
		err = cmp.Or(unreadable(err), io.EOF)
	}
	return n, err
}

// unreadable 是檔案讀不到，不是信的內容寫錯。寫錯的回傳 nil。
func unreadable(err error) error {
	if file, ok := errors.AsType[*fs.PathError](err); ok {
		return file
	}
	return nil
}

// windows1252 是 0x80 到 0x9F 這一段，其他的跟 ISO-8859-1 一樣。
var windows1252 = []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")

// decodeText 換成 UTF-8。標準函式庫不認得的編碼 ok 是 false。
func decodeText(charset string, b []byte) (text string, ok bool) {
	switch charset {
	case "", "us-ascii", "ascii", "utf-8", "utf8":
		if utf8.Valid(b) || strings.HasPrefix(charset, "utf") {
			return strings.ToValidUTF8(string(b), "\ufffd"), true
		}
	case "iso-8859-1", "latin1", "windows-1252", "cp1252": // 很多程式寫 iso-8859-1，用的其實是 windows-1252
	default:
		return "", false
	}
	out := make([]rune, len(b))
	for i, c := range b {
		if out[i] = rune(c); c >= 0x80 && c <= 0x9f {
			out[i] = windows1252[c-0x80]
		}
	}
	return string(out), true
}

// charsetRE 會寫進回應的標頭，不能有別的字。
var charsetRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._:+-]{0,40}$`)

func bodyOf(l leaf) (Body, error) {
	b, err := io.ReadAll(io.LimitReader(l.body, mostText))
	if text, ok := decodeText(l.charset, b); ok {
		return Body{Text: text}, err
	}
	return Body{Charset: l.charset, Raw: b}, err
}

// encodedWord 是標頭裡編碼過的字，例如 =?UTF-8?B?5q2h6L+O?=。
var encodedWord = regexp.MustCompile(`=\?([^?\s*]+)(?:\*[^?\s]*)?\?([bBqQ])\?([^?\s]*)\?=`)

// decodeWords 解開標頭裡編碼過的字（RFC 2047）。不認得的編碼照原樣留著。
func decodeWords(s string) string {
	found := encodedWord.FindAllStringSubmatchIndex(s, -1)
	if len(found) == 0 {
		return s
	}
	var out strings.Builder
	last := 0
	for i := 0; i < len(found); {
		at := found[i]
		if between := s[last:at[0]]; i == 0 || strings.TrimSpace(between) != "" { // 兩個編碼過的字中間的空白不算
			out.WriteString(between)
		}
		// 同一種編碼接在一起再解，有些程式會把一個字切成兩半
		charset, raw, end := strings.ToLower(s[at[2]:at[3]]), []byte{}, at[1]
		for ; i < len(found); i++ {
			next := found[i]
			if strings.ToLower(s[next[2]:next[3]]) != charset || (next[0] != at[0] && strings.TrimSpace(s[end:next[0]]) != "") {
				break
			}
			raw, end = append(raw, wordBytes(s[next[4]:next[5]], s[next[6]:next[7]])...), next[1]
		}
		if text, ok := decodeText(charset, raw); ok {
			out.WriteString(text)
		} else {
			out.WriteString(s[at[0]:end])
		}
		last = end
	}
	out.WriteString(s[last:])
	return out.String()
}

func wordBytes(how, text string) []byte {
	if strings.EqualFold(how, "b") {
		b, _ := io.ReadAll(decodeTransfer("base64", strings.NewReader(text)))
		return b
	}
	b, _ := io.ReadAll(decodeTransfer("quoted-printable", strings.NewReader(strings.ReplaceAll(text, "_", "=20"))))
	return b
}

// address 是「名稱 <位址>」，看不懂的照原樣。
func address(raw string) string {
	a, err := mail.ParseAddress(raw)
	if err != nil {
		return decodeWords(raw)
	}
	if a.Name == "" {
		return a.Address
	}
	return a.Name + " <" + a.Address + ">"
}

// remote 是會連到外面拿東西的寫法。
var remote = regexp.MustCompile(`(?i)(?:\b(?:src|srcset|background|poster)\s*=\s*["']?\s*|url\(\s*["']?\s*)(?:https?:)?//`)

func read(r io.Reader) (Message, error) {
	m := Message{Headers: []Field{}, Parts: []Part{}}
	var texts []Body
	var page Body
	var cids []string // 跟 m.Parts 一樣的順序
	var used map[string]bool
	fields, err := walk(r, func(l leaf) error {
		switch {
		case l.text("text/plain"):
			b, err := bodyOf(l)
			texts = append(texts, b)
			return err
		case l.text("text/html") && !m.HTML:
			b, err := io.ReadAll(io.LimitReader(l.body, mostHTML))
			m.HTML, m.Remote, used = true, remote.Match(b), picturesIn(b)
			if text, ok := decodeText(l.charset, b); ok {
				page.Text = text
			} else {
				page.Charset = l.charset
			}
			return err
		default:
			size, err := io.Copy(io.Discard, l.body)
			if err != nil {
				return err
			}
			m.Parts, cids = append(m.Parts, Part{N: l.n, Name: l.name, Type: l.kind, Size: size}), append(cids, l.cid)
		}
		return nil
	})
	for i, cid := range cids {
		m.Parts[i].Inline = used[cid]
	}
	for _, f := range fields {
		m.Headers = append(m.Headers, Field{f.Name, decodeWords(f.Value)})
	}
	for i, b := range texts {
		if i == 0 {
			m.Text = b
		} else if m.Text.Charset == "" && b.Charset == "" { // 郵件群組常常在後面多加一段
			m.Text.Text += "\n" + b.Text
		}
	}
	if len(texts) == 0 && m.HTML {
		m.Converted, m.Text = true, Body{Text: Plain(page.Text), Charset: page.Charset}
	}
	return m, err
}

var cidRE = regexp.MustCompile(`(?i)cid:([^"'\s>)]+)`)

// pictureID 是 cid: 後面寫的是哪一張圖片。
func pictureID(link []byte) string {
	id := string(link[len("cid:"):])
	if plain, err := url.PathUnescape(id); err == nil {
		return plain
	}
	return id
}

// picturesIn 是網頁格式的內容用到了信裡的哪些圖片。
func picturesIn(page []byte) map[string]bool {
	used := map[string]bool{}
	for _, link := range cidRE.FindAll(page, -1) {
		used[pictureID(link)] = true
	}
	return used
}

// html 是網頁格式的內容。信裡附的圖片直接放進去，不用另外連線。charset 是空白的話，看不出是哪一種編碼。
func html(r io.Reader) (page []byte, charset string, err error) {
	found, room := false, int64(mostHTML)
	pictures := map[string]string{}
	_, err = walk(r, func(l leaf) error {
		switch {
		case l.text("text/html") && !found:
			b, err := io.ReadAll(io.LimitReader(l.body, mostHTML))
			if err != nil {
				return err
			}
			found, page, charset = true, b, l.charset
			if text, ok := decodeText(l.charset, b); ok {
				page, charset = []byte(text), "utf-8"
			}
		case l.cid != "" && strings.HasPrefix(l.kind, "image/"):
			b, err := io.ReadAll(io.LimitReader(l.body, room+1))
			if err != nil {
				return err
			}
			if room -= int64(len(b)); room < 0 { // 太大的就不顯示，還是可以從附件下載
				room = 0
				return nil
			}
			pictures[l.cid] = "data:" + l.kind + ";base64," + base64.StdEncoding.EncodeToString(b)
		}
		return nil
	})
	if err == nil && !found {
		err = ErrNoPart
	}
	if err != nil {
		return nil, "", err
	}
	if !charsetRE.MatchString(charset) {
		charset = ""
	}
	page = cidRE.ReplaceAllFunc(page, func(b []byte) []byte {
		if data, ok := pictures[pictureID(b)]; ok {
			return []byte(data)
		}
		return b
	})
	return page, charset, nil
}

// part 把第 n 塊內容交給 use，邊讀邊給，不會整個放進記憶體。
func part(r io.Reader, n int, use func(name, kind string, body io.Reader) error) error {
	found := false
	_, err := walk(r, func(l leaf) error {
		if l.n != n {
			return nil
		}
		found = true
		return cmp.Or(use(l.name, l.kind, l.body), errStop)
	})
	if err == nil && !found {
		return ErrNoPart
	}
	return err
}

const previewLength = 160

// summarize 是清單上要的那幾項。
func summarize(r io.Reader) (l Letter, err error) {
	page := ""
	var files []string // 每個附件的 cid，沒有是空白
	fields, err := walk(r, func(x leaf) error {
		switch {
		case x.text("text/plain"):
			b, err := bodyOf(x)
			l.Preview = cmp.Or(l.Preview, short(b.Text))
			return err
		case x.text("text/html"):
			b, err := bodyOf(x)
			page = cmp.Or(page, b.Text)
			return err
		default:
			files = append(files, x.cid)
		}
		return nil
	})
	used := picturesIn([]byte(page))
	l.Files = len(slices.DeleteFunc(files, func(cid string) bool { return used[cid] }))
	if l.Preview == "" {
		l.Preview = short(Plain(page))
	}
	get := headerOf(fields)
	l.Subject, l.From, l.To = decodeWords(get("Subject")), address(get("From")), []string{}
	for _, name := range []string{"To", "Cc"} {
		list, _ := mail.ParseAddressList(get(name)) // 看不懂的就不列
		for _, a := range list {
			l.To = append(l.To, a.Address)
		}
	}
	return l, err
}

// words 是全部的文字內容，給搜尋用。
func words(r io.Reader) (string, error) {
	var out strings.Builder
	_, err := walk(r, func(l leaf) error {
		if !l.text("text/plain") && !l.text("text/html") {
			return nil
		}
		b, err := bodyOf(l)
		if l.kind == "text/html" {
			b.Text = Plain(b.Text)
		}
		out.WriteString(b.Text + "\n")
		return err
	})
	return out.String(), err
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if letters := []rune(s); len(letters) > previewLength {
		return string(letters[:previewLength])
	}
	return s
}

var (
	unseen   = regexp.MustCompile(`(?is)<!--.*?-->|<(style|script|head|title)\b.*?</(style|script|head|title)\s*>`)
	anchor   = regexp.MustCompile(`(?is)<a\b[^>]*?\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')[^>]*>(.*?)</a\s*>`)
	lineEnds = regexp.MustCompile(`(?i)<br\b[^>]*>|</(?:p|div|tr|li|h[1-6]|table|blockquote)\s*>`)
	anyTag   = regexp.MustCompile(`(?s)<[^>]*>`)
	spaces   = regexp.MustCompile(`[ \t\r\f\x{a0}]+`)
)

// Plain 把網頁格式的內容變成純文字，給看不到網頁的地方用。連結寫在後面。
func Plain(page string) string {
	page = unseen.ReplaceAllString(page, "")
	page = strings.ReplaceAll(page, "\n", " ")
	page = anchor.ReplaceAllStringFunc(page, func(a string) string {
		m := anchor.FindStringSubmatch(a)
		to, said := m[1]+m[2], strings.TrimSpace(anyTag.ReplaceAllString(m[3], ""))
		if to == said || strings.HasPrefix(to, "#") {
			return said
		}
		return strings.TrimSpace(said + " (" + to + ")")
	})
	page = anyTag.ReplaceAllString(lineEnds.ReplaceAllString(page, "\n"), "")
	lines := strings.Split(spaces.ReplaceAllString(unescape.UnescapeString(page), " "), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "" }), "\n")
}
