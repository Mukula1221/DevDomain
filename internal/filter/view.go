package filter

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"slices"
	"strings"
	"time"

	"devdomain/internal/accesslog"
)

// Tick 變了，List 才會不一樣。畫面每秒問一次，沒有變就不用再送。
func (f *Filter) Tick() int64 { return f.records.now() }

// Detail 是一筆的全部，內容另外用 Content 拿。
func (f *Filter) Detail(id string) (Detail, bool) {
	s, _, ok := f.records.find(id, time.Time{})
	if !ok {
		return Detail{}, false
	}
	return s.detail(), true
}

// Clear 清掉在這幾個地方記下的，沒有寫就是全部。
func (f *Filter) Clear(of []string) error { return f.records.clear(of) }

// Drop 清掉符合的那幾筆。
func (f *Filter) Drop(match func(accesslog.Request) bool) error { return f.records.remove(match) }

// Message 是 WebSocket 的一則訊息，Data 只留前面的一段。
type Message struct {
	At   time.Time `json:"at"`
	Sent bool      `json:"sent"` // 瀏覽器送出的
	Kind string    `json:"kind"` // text、binary、close
	Size int64     `json:"size"`
	Data []byte    `json:"data"`
}

// Messages 是第 after 則之後的。from 是第一則是第幾則，前面的可能已經丟掉了。
func (f *Filter) Messages(id string, after int) (out []Message, from int) {
	all, from := f.records.messages(id, after)
	out = make([]Message, len(all))
	for i, m := range all {
		if m.data == nil {
			m.data = []byte{} // 沒有內容的在 JSON 裡要是空字串，不是 null
		}
		out[i] = Message{m.At, m.Sent, m.Kind, m.Size, m.data}
	}
	return out, from
}

// Content 是解開壓縮之後的內容。
type Content struct {
	Data []byte
	Type string
	Cut  bool // 後面還有，沒有留下來
	Raw  bool // 解不開，還是壓縮過的樣子
}

func (f *Filter) Content(id string, which Side) (Content, bool) {
	s, from, ok := f.records.find(id, time.Time{})
	if !ok {
		return Content{}, false
	}
	kept, size, err := contentOf(s, from, which)
	if err != nil { // 剛好過期，檔案刪掉了
		return Content{}, false
	}
	d := s.detail()
	info := d.Request
	if which == Reply {
		info = d.Response
	}
	out := Content{Data: kept, Type: info.Type, Cut: size > int64(len(kept))}
	data, clean, ok := unpack(kept, info.Encoding)
	if !ok {
		out.Raw = true
		return out, true
	}
	out.Data, out.Cut = data, out.Cut || !clean
	return out, true
}

// contentOf 讀留下的內容，size 是全部有多大。
func contentOf(s saved, from reader, which Side) (kept []byte, size int64, err error) {
	kind, size := kindAsk, s.Received
	if which == Reply {
		kind, size = kindReply, s.Size
	}
	parts, err := from.Read(kind)
	return slices.Concat(parts...), size, err
}

// 解開之後最多是原本的幾倍。有人會做出解開之後非常大的檔案。
const mostUnpacked = 40

// unpack 解開內容。只有前面一段時，解得開多少算多少。clean 是整個都解開了。
func unpack(data []byte, encoding string) (out []byte, clean, ok bool) {
	ways := strings.FieldsFunc(encoding, func(r rune) bool { return r == ',' || r == ' ' })
	clean = true
	for _, way := range slices.Backward(ways) { // 後面寫的是最外面那一層
		var from io.Reader
		var err error
		switch way {
		case "identity":
			continue
		case "gzip", "x-gzip":
			from, err = gzip.NewReader(bytes.NewReader(data))
		case "deflate": // 規定是 zlib，但是很多伺服器只送裡面那一層
			if from, err = zlib.NewReader(bytes.NewReader(data)); err != nil {
				from, err = flate.NewReader(bytes.NewReader(data)), nil
			}
		default:
			return nil, false, false
		}
		if err != nil {
			return nil, false, len(data) == 0
		}
		most := int64(len(data)*mostUnpacked + 1<<20)
		data, err = io.ReadAll(io.LimitReader(from, most))
		clean = clean && err == nil && int64(len(data)) < most
	}
	return data, clean, true
}
