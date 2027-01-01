package accesslog

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/lang"
)

// Mark 是讀到哪裡。只看內容，不看是哪個檔案，換檔、壓縮之後才找得回來。
type Mark struct {
	Offset int64   `json:"offset"`
	Last   float64 `json:"last"` // 最後一筆的時間，確認那個位置還是同樣的內容
}

// 換下來的舊檔，例如 access-2026-12-29T14-51-29.549-size.log.gz。後面的原因舊版的 Caddy 沒有
var rolledName = regexp.MustCompile(`^-(\d{4}-\d\d-\d\dT\d\d-\d\d-\d\d\.\d{3})(?:-\w+)?\.log(?:\.gz)?$`)

// files 是全部的記錄檔，舊的在前面，最後一個是還在寫的。since 之前就換下來的不用看。
func files(path string, since time.Time) ([]string, error) {
	base := strings.TrimSuffix(filepath.Base(path), ".log")
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, e := range entries { // 照名稱排好了，也就是照時間
		rest, ok := strings.CutPrefix(e.Name(), base)
		m := rolledName.FindStringSubmatch(rest)
		if !ok || m == nil {
			continue
		}
		if at, err := time.Parse("2006-01-02T15-04-05.000", m[1]); err == nil && at.Before(since) {
			continue
		}
		// 壓縮到一半時兩個都在，壓好的那個還不能讀
		if old := filepath.Join(filepath.Dir(path), e.Name()); len(out) == 0 || strings.TrimSuffix(old, ".gz") != out[len(out)-1] {
			out = append(out, old)
		}
	}
	return append(out, path), nil
}

// open 打開記錄檔，壓縮過的會解開。剛列出來就壓縮好的，改開壓好的那個。
func open(path string, m *Meter) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) && !strings.HasSuffix(path, ".gz") {
		if f, again := os.Open(path + ".gz"); again == nil {
			return unzip(metered{f, m})
		}
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(path, ".gz") {
		return metered{f, m}, nil
	}
	return unzip(metered{f, m})
}

// Meter 記下讀了多少，匯出要很久時畫面才有進度。nil 是不用記。
type Meter struct{ done, total atomic.Int64 }

// At 是讀了幾個 byte、一共有幾個。
func (m *Meter) At() (done, total int64) { return min(m.done.Load(), m.total.Load()), m.total.Load() }

func (m *Meter) expect(list []string) {
	if m == nil {
		return
	}
	for _, file := range list {
		if info, err := os.Stat(file); err == nil {
			m.total.Add(info.Size())
		}
	}
}

// metered 是一邊讀一邊記。壓縮過的記壓縮後的大小，跟檔案的大小才對得起來。
type metered struct {
	*os.File
	meter *Meter
}

func (f metered) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	if f.meter != nil {
		f.meter.done.Add(int64(n))
	}
	return n, err
}

type zipped struct {
	*gzip.Reader
	file io.Closer
}

func (z zipped) Close() error { return z.file.Close() }

func unzip(f io.ReadCloser) (io.ReadCloser, error) {
	z, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return zipped{z, f}, nil
}

// lines 一行一行讀，還沒寫完的最後一行不算。回傳讀了幾個 byte。
func lines(r io.Reader, each func(line []byte) error) (done int64, err error) {
	b := bufio.NewReaderSize(r, 64<<10)
	var long []byte // 網址很長時，一次讀不完一行
	for {
		part, err := b.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = append(long, part...)
			continue
		}
		if errors.Is(err, io.EOF) {
			return done, nil
		}
		if err != nil {
			return done, err
		}
		if len(long) > 0 {
			part, long = append(long, part...), nil
		}
		done += int64(len(part))
		if err := each(part); err != nil {
			return done, err
		}
	}
}

// told 是說過壞掉的檔案。畫面每秒讀一次，不能每次都說。
var told sync.Map

// spoiled 看是不是壓縮過的舊檔壞掉，例如電腦突然斷電。壞掉的讀到哪裡算哪裡，不然其他的也看不到。
func spoiled(path string, err error) bool {
	var other *fs.PathError // 沒有權限這種，不是內容壞掉
	if err == nil || errors.As(err, &other) {
		return false
	}
	name := filepath.Base(strings.TrimSuffix(path, ".gz"))
	if _, again := told.LoadOrStore(path, true); !again {
		log.Print(lang.T("記錄檔 {file} 已損毀，略過無法讀取的部分：{why}", name, err).In(lang.Console()))
	}
	return true
}

// read 從 offset 開始，把一個檔案一行一行交給 each。壞掉的舊檔不算錯誤。
func read(path string, offset int64, m *Meter, each func(line []byte) error) (done int64, err error) {
	f, err := open(path, m)
	if err != nil {
		if spoiled(path, err) {
			err = nil
		}
		return 0, err
	}
	defer f.Close()
	if _, err = io.CopyN(io.Discard, f, offset); err == nil {
		var stop error
		done, err = lines(f, func(line []byte) error {
			stop = each(line)
			return stop
		})
		if stop != nil {
			return done, stop
		}
	}
	if spoiled(path, err) {
		err = nil
	}
	return done, err
}

func timeOf(line []byte) float64 {
	if empty(line) {
		return 0
	}
	var e struct{ TS float64 }
	if json.Unmarshal(line, &e) != nil {
		return 0
	}
	return e.TS
}

var errEnough = errors.New("enough")

// holds 是 path 的這個位置前面，是不是上次讀到的那一筆。
func holds(path string, m Mark) bool {
	f, err := open(path, nil)
	if err != nil {
		return false
	}
	defer f.Close()
	var from int64
	if plain, ok := f.(metered); ok { // 沒有壓縮的直接看那附近就好
		from = max(0, m.Offset-64<<10)
		if _, err := plain.Seek(from, io.SeekStart); err != nil {
			return false
		}
	}
	var last float64
	at := from
	lines(f, func(line []byte) error { // 讀到壞掉的地方就當作不是
		if at += int64(len(line)); at > m.Offset {
			return errEnough
		}
		if ts := timeOf(line); ts != 0 {
			last = ts
		}
		if at == m.Offset {
			return errEnough
		}
		return nil
	})
	return at == m.Offset && last == m.Last
}

// first 是檔案裡第一筆的時間。沒有是 0。
func first(path string) (ts float64) {
	f, err := open(path, nil)
	if err != nil {
		return 0
	}
	defer f.Close()
	lines(f, func(line []byte) error { // 讀不到就是沒有
		if ts = timeOf(line); ts != 0 {
			return errEnough
		}
		return nil
	})
	return ts
}

// Oldest 是最舊的一筆是什麼時候，沒有任何一筆是零。
func Oldest(path string) time.Time {
	list, err := files(path, time.Time{})
	if err != nil {
		return time.Time{}
	}
	for _, x := range list {
		if ts := first(x); ts != 0 {
			return seconds(ts)
		}
	}
	return time.Time{}
}

// find 是要從第幾個檔案的哪裡接著讀。after 是只要這個時間之後的，0 是全部。
func find(list []string, m Mark) (index int, offset int64, after float64) {
	if m == (Mark{}) {
		return 0, 0, 0
	}
	now := len(list) - 1
	for i := now; i >= 0; i-- {
		if i < now && rolledAt(list[now], list[i]).Add(time.Second).Before(seconds(m.Last)) { // 那一筆之前就換下來的不可能有，不用解壓縮來看
			break
		}
		if holds(list[i], m) {
			return i, m.Offset, 0
		}
	}
	// 清空過，或舊檔已經刪掉了。從之後才寫的第一個檔案開始
	if i := slices.IndexFunc(list, func(path string) bool { return first(path) > m.Last }); i >= 0 {
		return i, 0, m.Last
	}
	return len(list) - 1, 0, m.Last
}

// String 是放在網址上的寫法。還沒讀過是空白。
func (m Mark) String() string {
	if m == (Mark{}) {
		return ""
	}
	return strconv.FormatInt(m.Offset, 10) + "-" + strconv.FormatFloat(m.Last, 'f', -1, 64)
}

// parseMark 看不懂的當作還沒讀過，從頭開始。
func parseMark(text string) Mark {
	offset, last, _ := strings.Cut(text, "-")
	m := Mark{}
	var a, b error
	m.Offset, a = strconv.ParseInt(offset, 10, 64)
	m.Last, b = strconv.ParseFloat(last, 64)
	if a != nil || b != nil || m.Offset < 0 {
		return Mark{}
	}
	return m
}

// Follow 接著上次的位置，把新的一筆一筆交給 each，包含已經換下來的舊檔。空的 Mark 是從最舊的開始。
// 回傳讀到哪裡，給下一次用。有檔案打不開時會跳過，回傳錯誤，位置還是可以用。
func Follow(path string, here Here, from Mark, each func(Request)) (Mark, error) {
	return follow(path, from, func(line []byte, after float64) float64 {
		r, ts, ok := here.read(line)
		if ok && ts > after {
			each(r)
		}
		return ts
	})
}

// follow 把新的一行一行交給 each。時間不比 after 晚的已經讀過了，each 自己跳過。each 回傳那一行的時間，沒有是 0。
func follow(path string, from Mark, each func(line []byte, after float64) float64) (Mark, error) {
	list, err := files(path, time.Time{})
	if err != nil {
		return from, err
	}
	index, offset, after := find(list, from)
	mark, failed := from, error(nil)
	for _, file := range list[index:] {
		done, err := read(file, offset, nil, func(line []byte) error {
			if empty(line) {
				return nil
			}
			if ts := each(line, after); ts != 0 {
				mark.Last = ts
			}
			return nil
		})
		if errors.Is(err, fs.ErrNotExist) { // 剛好在換檔，下次就會有
			continue
		}
		failed = errors.Join(failed, err)
		if offset+done > 0 { // 剛換的新檔還是空的，先記著舊檔的結尾
			mark.Offset = offset + done
		}
		offset = 0
	}
	return mark, failed
}

// Each 把 since 之後的一筆一筆交給 each，包含已經換下來的舊檔。each 回傳錯誤就停。
func Each(path string, here Here, since time.Time, each func(Request) error) error {
	return (*Meter)(nil).Each(path, here, since, each)
}

// Each 跟上面的一樣，一邊讀一邊記下進度。
func (m *Meter) Each(path string, here Here, since time.Time, each func(Request) error) error {
	return m.eachLine(path, since, func(line []byte) error {
		if r, _, ok := here.read(line); ok && !r.Time.Before(since) {
			return each(r)
		}
		return nil
	})
}

// EachMessage 跟 Each 一樣，給 Caddy 自己的訊息用。
func (m *Meter) EachMessage(path string, since time.Time, each func(Message) error) error {
	return m.eachLine(path, since, func(line []byte) error {
		if x, _, ok := readMessage(line); ok && !x.Time.Before(since) {
			return each(x)
		}
		return nil
	})
}

func (m *Meter) eachLine(path string, since time.Time, each func(line []byte) error) error {
	list, err := files(path, since)
	if err != nil {
		return err
	}
	m.expect(list)
	for _, file := range list {
		if _, err := read(file, 0, m, each); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
