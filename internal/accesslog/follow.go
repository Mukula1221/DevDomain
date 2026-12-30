package accesslog

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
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
func open(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) && !strings.HasSuffix(path, ".gz") {
		if f, again := os.Open(path + ".gz"); again == nil {
			return unzip(f)
		}
	}
	if err != nil || !strings.HasSuffix(path, ".gz") {
		return f, err
	}
	return unzip(f)
}

type zipped struct {
	*gzip.Reader
	file *os.File
}

func (z zipped) Close() error { return z.file.Close() }

func unzip(f *os.File) (io.ReadCloser, error) {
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
	f, err := open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var from int64
	if plain, ok := f.(*os.File); ok { // 沒有壓縮的直接看那附近就好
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
	f, err := open(path)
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

// find 是要從第幾個檔案的哪裡接著讀。after 是只要這個時間之後的，0 是全部。
func find(list []string, m Mark) (index int, offset int64, after float64) {
	if m == (Mark{}) {
		return 0, 0, 0
	}
	for i := len(list) - 1; i >= 0; i-- {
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
// 回傳讀到哪裡，給下一次用。有檔案壞掉時會跳過，回傳錯誤，位置還是可以用。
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
		f, err := open(file)
		if errors.Is(err, fs.ErrNotExist) { // 剛好在換檔，下次就會有
			continue
		}
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if _, err := io.CopyN(io.Discard, f, offset); err != nil {
			failed = errors.Join(failed, err)
		}
		done, err := lines(f, func(line []byte) error {
			if empty(line) {
				return nil
			}
			if ts := each(line, after); ts != 0 {
				mark.Last = ts
			}
			return nil
		})
		f.Close()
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
	return eachLine(path, since, func(line []byte) error {
		if r, _, ok := here.read(line); ok && !r.Time.Before(since) {
			return each(r)
		}
		return nil
	})
}

// EachMessage 跟 Each 一樣，給 Caddy 自己的訊息用。
func EachMessage(path string, since time.Time, each func(Message) error) error {
	return eachLine(path, since, func(line []byte) error {
		if m, _, ok := readMessage(line); ok && !m.Time.Before(since) {
			return each(m)
		}
		return nil
	})
}

func eachLine(path string, since time.Time, each func(line []byte) error) error {
	list, err := files(path, since)
	if err != nil {
		return err
	}
	for _, file := range list {
		f, err := open(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = lines(f, each)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
