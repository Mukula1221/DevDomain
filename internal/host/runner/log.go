package runner

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// logFile 是一次啟動印出來的內容。超過上限時丟掉前面的。
type logFile struct {
	path string

	mu     sync.Mutex
	file   *os.File // 結束之後是 nil
	limit  int64
	size   int64
	gone   int64 // 前面丟掉了幾個 byte，讀到一半的人才接得下去
	header int64 // 開頭自己寫的那一行有多長
	clean  cleaner
}

// Chunk 是一段 log。From 跟要求的位置不一樣時，代表接不上，要整段換掉。
type Chunk struct {
	From int64  `json:"from"`
	Next int64  `json:"next"`
	Text string `json:"text"`
}

// Run 是一次啟動。
type Run struct {
	ID      string    `json:"id"`
	Copy    string    `json:"copy"`
	Started time.Time `json:"started"`
}

const (
	stampLayout = "20060102-150405.000"
	lineLayout  = "01/02 15:04:05"
)

// Runs 列出資料夾裡有哪幾次，新的在前面。
func Runs(folder string) []Run {
	entries, _ := os.ReadDir(folder) // 還沒啟動過時沒有這個資料夾
	out := []Run{}
	for _, e := range slices.Backward(entries) {
		id, ok := strings.CutSuffix(e.Name(), ".log")
		stamp, copy, named := strings.Cut(id, "_")
		if at, err := time.ParseInLocation(stampLayout, stamp, time.Local); ok && named && err == nil {
			out = append(out, Run{id, copy, at})
		}
	}
	return out
}

// create 開一個新的 log，順便刪掉太舊的。busy 是還在寫的，不能刪。
func create(folder, copy string, l Limits, busy func(path string) bool) (*logFile, error) {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	runs := Runs(folder)
	left := len(runs)
	for _, r := range slices.Backward(runs) {
		if path := filepath.Join(folder, r.ID+".log"); l.Runs > 0 && left >= l.Runs && (busy == nil || !busy(path)) {
			os.Remove(path) // 刪不掉就下次再刪
			left--
		}
	}
	for at := time.Now(); ; at = at.Add(time.Millisecond) { // 同一個時間點已經有檔案時，換下一個
		path := filepath.Join(folder, at.Format(stampLayout)+"_"+copy+".log")
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &logFile{path: path, file: file, limit: l.Size}, nil
	}
}

// Write 記下 server 印出來的內容。
func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return 0, os.ErrClosed
	}
	return len(p), l.append(l.clean.clean(p))
}

func (l *logFile) append(text []byte) error {
	if over := l.size + int64(len(text)) - l.limit; over > 0 {
		if err := l.shrink(int64(len(text))); err != nil {
			return err
		}
		if cut := int64(len(text)) - l.limit; cut > 0 { // 一次就送來超過上限的量
			l.gone += cut
			text = text[cut:]
		}
	}
	n, err := l.file.WriteAt(text, l.size)
	l.size += int64(n)
	return err
}

// shrink 只留後面一半，從完整的一行開始。每次多丟一點，才不用一直搬。
func (l *logFile) shrink(coming int64) error {
	tail := make([]byte, max(0, min(l.size, l.limit/2, l.limit-coming)))
	if _, err := l.file.ReadAt(tail, l.size-int64(len(tail))); err != nil && err != io.EOF {
		return err
	}
	tail = tail[wholeLine(tail):]
	if err := l.file.Truncate(0); err != nil {
		return err
	}
	l.gone, l.header = l.gone+l.size-int64(len(tail)), 0
	n, err := l.file.WriteAt(tail, 0)
	l.size = int64(n)
	return err
}

// wholeLine 是第一個完整的一行從哪裡開始。
func wholeLine(b []byte) int { return bytes.IndexByte(b, '\n') + 1 }

// print 寫一段不是 server 自己印的內容。控制碼要另外清，才不會跟 server 印到一半的混在一起。
func (l *logFile) print(text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return os.ErrClosed
	}
	return l.append((&cleaner{}).clean([]byte(text)))
}

// started 記下到這裡為止是 DevDomain 自己寫的，後面才是 server 印的。
func (l *logFile) started() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.header = l.gone + l.size
}

// note 加一行 DevDomain 自己的說明。
func (l *logFile) note(text string) error {
	if l == nil { // 不記 log 的
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.append([]byte("[" + time.Now().Format(lineLayout) + "] " + text + "\n"))
}

// finish 寫完最後一行就關掉檔案。
func (l *logFile) finish(last string) error {
	if l == nil {
		return nil
	}
	var err error
	if last != "" {
		err = l.note(last)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return err
	}
	err = errors.Join(err, l.file.Close())
	l.file = nil
	return err
}

// read 從 after 接著讀，最多 limit 個 byte。第一次讀（0）或接不上時，給最後一段。
func (l *logFile) read(after int64, limit int) Chunk {
	l.mu.Lock()
	defer l.mu.Unlock()
	file := l.file
	if file == nil {
		var err error
		if file, err = os.Open(l.path); err != nil {
			return Chunk{}
		}
		defer file.Close()
	}
	end := l.gone + l.size
	from, last := after, after <= 0 || after < l.gone || after > end
	if last {
		from = max(l.gone, end-int64(limit))
	}
	b := make([]byte, min(end-from, int64(limit)))
	n, _ := file.ReadAt(b, from-l.gone) // 讀到多少算多少
	b = b[:n]
	if last && from > l.gone {
		skip := wholeLine(b)
		b, from = b[skip:], from+int64(skip)
	}
	// 一個字可能分兩次寫進來，還沒寫完的留到下次
	for cut := 1; cut < utf8.UTFMax && cut <= len(b); cut++ {
		if c := b[len(b)-cut]; utf8.RuneStart(c) {
			if !utf8.FullRune(b[len(b)-cut:]) {
				b = b[:len(b)-cut]
			}
			break
		}
	}
	return Chunk{from, from + int64(len(b)), string(b)}
}

const maxLine = 300

// tail 是 server 自己印出來的最後幾行，不含空行。
func (l *logFile) tail(count int) []string {
	if l == nil {
		return nil
	}
	c := l.read(0, 8<<10)
	l.mu.Lock()
	header := l.header
	l.mu.Unlock()
	text := c.Text
	if c.From < header {
		text = text[min(int64(len(text)), header-c.From):]
	}
	out := []string{}
	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, " \t\n"); line != "" {
			if r := []rune(line); len(r) > maxLine {
				line = string(r[:maxLine]) + "…"
			}
			out = append(out, line)
		}
	}
	return out[max(0, len(out)-count):]
}

// cleaner 拿掉顏色和移動游標這些控制碼，換行統一成 \n。控制碼可能被切成兩次送來，所以要記住看到哪裡。
type cleaner struct{ state byte }

const (
	inText   = iota
	inReturn // 剛看到 \r，還不知道後面是不是 \n
	inEscape
	inCSI // 例如顏色，到字母為止
	inOSC // 例如視窗標題，到 BEL 或 ESC \ 為止
	inOSCEscape
	inCharset // 後面固定還有一個字
)

func (c *cleaner) clean(p []byte) []byte {
	out := make([]byte, 0, len(p)+1)
	for _, b := range p {
		switch c.state {
		case inEscape:
			switch {
			case b == '[':
				c.state = inCSI
			case b == ']':
				c.state = inOSC
			case b == '(' || b == ')':
				c.state = inCharset
			default:
				c.state = inText
			}
			continue
		case inCSI:
			if b >= 0x40 && b <= 0x7e {
				c.state = inText
			}
			continue
		case inOSC:
			if b == 0x07 {
				c.state = inText
			} else if b == 0x1b {
				c.state = inOSCEscape
			}
			continue
		case inOSCEscape, inCharset:
			c.state = inText
			continue
		case inReturn:
			c.state = inText
			out = append(out, '\n') // 進度條用 \r 蓋掉同一行，記下來就各自一行
			if b == '\n' {
				continue
			}
		}
		switch {
		case b == 0x1b:
			c.state = inEscape
		case b == '\r':
			c.state = inReturn
		case b >= ' ' || b == '\n' || b == '\t':
			out = append(out, b)
		}
	}
	return out
}
