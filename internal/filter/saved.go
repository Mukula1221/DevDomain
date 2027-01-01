package filter

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"devdomain/internal/filter/journal"
)

// 檔案裡的內容有哪幾種。改了號碼，以前記的就讀不出來。
const (
	kindAsk     = journal.First
	kindReply   = journal.First + 1
	kindMessage = journal.First + 2
)

// saved 是一筆存在檔案裡的樣子，內容另外存。清單要的 Summary 自己一行，列清單時不用解開後面的標頭。
type saved struct {
	Summary  `json:"-"`
	Asked    headers     `json:"askedHeaders,omitempty"`
	Replied  headers     `json:"repliedHeaders,omitempty"`
	Trailers headers     `json:"trailerHeaders,omitempty"`
	AskKept  int64       `json:"askKept,omitempty"`
	GotKept  int64       `json:"gotKept,omitempty"`
	Origin   *Origin     `json:"origin,omitempty"`
	Mock     *MockUse    `json:"mock,omitempty"`
	Network  *NetworkUse `json:"network,omitempty"`
	Cache    string      `json:"cache,omitempty"`
	Mirror   *MirrorUse  `json:"mirror,omitempty"`
	Replaced int         `json:"replaced,omitempty"`
}

// save 是現在的樣子。拿出去之後原本的還會改，所以會改的那幾個要複製。
func (r *record) save() saved {
	return saved{
		Summary: r.summary(), Asked: headers(r.asked), Replied: headers(r.replied), Trailers: headers(r.trailers), AskKept: r.request.kept, GotKept: r.response.kept,
		Origin: copied(r.replay), Mock: copied(r.mock), Network: copied(r.network), Cache: r.cache, Mirror: copied(r.mirror), Replaced: r.replaced,
	}
}

func (s saved) encode() []byte {
	first, err := json.Marshal(s.Summary)
	rest, other := json.Marshal(s)
	if err = errors.Join(err, other); err != nil {
		panic(err) // 結構裡只有基本型別，不會發生
	}
	return slices.Concat(first, []byte{'\n'}, rest)
}

func decode(b []byte) (s saved, err error) {
	first, rest, _ := bytes.Cut(b, []byte{'\n'})
	return s, errors.Join(json.Unmarshal(first, &s.Summary), json.Unmarshal(rest, &s))
}

// summaryOf 只讀清單要的那幾項。看不懂的是空的。
func summaryOf(e *journal.Entry) (s Summary) {
	first, _, _ := bytes.Cut(e.State, []byte{'\n'})
	if json.Unmarshal(first, &s) != nil {
		return Summary{}
	}
	return s
}

func (s saved) detail() Detail {
	return Detail{
		Summary:        s.Summary,
		RequestHeaders: lines(http.Header(s.Asked)), ResponseHeaders: lines(http.Header(s.Replied)), Trailers: lines(http.Header(s.Trailers)),
		Request: info(http.Header(s.Asked), s.Received, s.AskKept), Response: info(http.Header(s.Replied), s.Size, s.GotKept),
		Origin: s.Origin, Mock: s.Mock, Network: s.Network, Cache: s.Cache, Mirror: s.Mirror, Replaced: s.Replaced,
	}
}

// interrupted 把上一次沒有寫完的，寫成中途停止。已經結束、只是在等別的結果的，照原本的。
func interrupted(state []byte, when time.Time, kept func(journal.Kind) (n int, size int64)) []byte {
	s, err := decode(state)
	if err != nil {
		return state
	}
	_, s.AskKept = kept(kindAsk)
	_, s.GotKept = kept(kindReply)
	s.Received, s.Size = max(s.Received, s.AskKept), max(s.Size, s.GotKept)
	said, _ := kept(kindMessage)
	s.Messages = max(s.Messages, said)
	if s.Mirror != nil && !s.Mirror.Done {
		s.Mirror.Error, s.Mirror.Done = MirrorTimeout, true
	}
	if s.Ended.IsZero() {
		s.Time, s.Ended, s.Broken = when, when, Stopped // 不知道花多久，Millis 留著 0
	}
	return s.encode()
}

// headers 存成 JSON 時，不是 UTF-8 的值換成 base64，不然重新送出時會跟原本的不一樣。
type headers http.Header

// rawMark 後面是 base64。標頭裡不能有 NUL，所以不會跟真的值弄混。
const rawMark = "\x00"

func (h headers) MarshalJSON() ([]byte, error) {
	out := make(map[string][]string, len(h))
	for name, values := range h {
		plain := values
		for i, v := range values {
			if !utf8.ValidString(v) {
				if &plain[0] == &values[0] {
					plain = append([]string(nil), values...)
				}
				plain[i] = rawMark + base64.StdEncoding.EncodeToString([]byte(v))
			}
		}
		out[name] = plain
	}
	return json.Marshal(out)
}

func (h *headers) UnmarshalJSON(b []byte) error {
	var out map[string][]string
	if err := json.Unmarshal(b, &out); err != nil {
		return err
	}
	for _, values := range out {
		for i, v := range values {
			if coded, ok := strings.CutPrefix(v, rawMark); ok {
				if raw, err := base64.StdEncoding.DecodeString(coded); err == nil {
					values[i] = string(raw)
				}
			}
		}
	}
	*h = out
	return nil
}

// keyOf 是檔案裡用的編號。Caddy 給的是 UUID，不是的話（例如測試）用雜湊。
func keyOf(id string) (key journal.ID) {
	if b, err := hex.DecodeString(strings.ReplaceAll(id, "-", "")); err == nil && len(b) == len(key) {
		return journal.ID(b)
	}
	sum := sha256.Sum256([]byte(id))
	return journal.ID(sum[:len(key)])
}

// 一則訊息存成：時間 8、大小 8、是不是瀏覽器送的 1、種類的長度 1、種類、內容。
const messageHead = 8 + 8 + 1 + 1

func (m message) encode() []byte {
	b := make([]byte, 0, messageHead+len(m.Kind)+len(m.data))
	b = binary.LittleEndian.AppendUint64(b, uint64(m.At.UnixNano()))
	b = binary.LittleEndian.AppendUint64(b, uint64(m.Size))
	sent := byte(0)
	if m.Sent {
		sent = 1
	}
	b = append(b, sent, byte(len(m.Kind)))
	b = append(b, m.Kind...)
	return append(b, m.data...)
}

func decodeMessage(b []byte) (m message) {
	if len(b) < messageHead || len(b) < messageHead+int(b[17]) {
		return m
	}
	kind := b[messageHead : messageHead+int(b[17])]
	return message{
		At: time.Unix(0, int64(binary.LittleEndian.Uint64(b))), Size: int64(binary.LittleEndian.Uint64(b[8:])), Sent: b[16] == 1, Kind: string(kind),
		data: b[messageHead+len(kind):],
	}
}
