package filter

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// frame 做出一個 WebSocket 的 frame。masked 是瀏覽器送出的，一定要遮罩。
func frame(op byte, fin, masked bool, body string) []byte {
	b := []byte{op, 0}
	if fin {
		b[0] |= 0x80
	}
	switch n := len(body); {
	case n < 126:
		b[1] = byte(n)
	case n < 1<<16:
		b[1] = 126
		b = binary.BigEndian.AppendUint16(b, uint16(n))
	default:
		b[1] = 127
		b = binary.BigEndian.AppendUint64(b, uint64(n))
	}
	if !masked {
		return append(b, body...)
	}
	b[1] |= 0x80
	key := []byte{1, 2, 3, 4}
	b = append(b, key...)
	for i := range len(body) {
		b = append(b, body[i]^key[i%4])
	}
	return b
}

func TestFrames(t *testing.T) {
	long := strings.Repeat("長", 30_000) // 90000 bytes，長度要用 8 個 byte 寫
	middle := strings.Repeat("x", 300)
	all := slices.Concat(
		frame(1, true, true, "hello"), frame(9, true, true, "ping"), frame(2, true, true, "\x00\x01"),
		frame(1, false, true, "one "), frame(10, true, true, ""), frame(0, false, true, "two "), frame(0, true, true, "three"),
		frame(1, true, true, middle), frame(1, true, true, ""), frame(1, true, true, long), frame(8, true, true, "\x03\xe9bye"),
	)
	want := []string{"text 5 hello", "binary 2 \x00\x01", "text 13 one two three", "text 300 " + middle, "text 0 ", "text 90000 " + long[:1000], "close 5 \x03\xe9bye"}
	rng := rand.New(rand.NewPCG(1, 2))
	for round := range 30 { // 一次收到多少不一定，切在哪裡結果都要一樣
		var got []string
		f := &frames{most: 1000, done: func(m message) {
			if !m.Sent || m.At.IsZero() {
				t.Errorf("方向和時間不對：%+v", m)
			}
			got = append(got, fmt.Sprintf("%s %d %s", m.Kind, m.Size, m.data))
		}, sent: true}
		for rest := bytes.Clone(all); len(rest) > 0; {
			n := min(len(rest), 1+rng.IntN(1+round*200))
			f.Write(rest[:n])
			rest = rest[n:]
		}
		if !slices.Equal(got, want) {
			t.Fatalf("第 %d 次得到 %d 則 %.200q", round, len(got), got)
		}
	}
}

// 對方送來的不一定是真的 WebSocket，看不懂就不要再看，不能當掉。
func TestStrangeFrames(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		n := 0
		f := &frames{most: 100, done: func(message) { n++ }}
		for range 50 {
			b := make([]byte, rng.IntN(40))
			for i := range b {
				b[i] = byte(rng.Uint32())
			}
			f.Write(b)
		}
	}
	f := &frames{most: 100, done: func(message) { t.Error("長度不對的不能算一則") }}
	f.Write([]byte{0x82, 127, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1, 2, 3})
}

// quick 是一收到就馬上回答的伺服器，快到這一邊還在送的時候，另一邊已經收到回答。
type quick struct{ answer func() }

func (q quick) Read([]byte) (int, error)    { return 0, io.EOF }
func (q quick) Write(p []byte) (int, error) { q.answer(); return len(p), nil }
func (q quick) Close() error                { return nil }

// 伺服器回得再快，記下的順序也要是先送出、再收到。
func TestMessagesStayInOrder(t *testing.T) {
	var got []string
	hear := func(sent bool) *frames {
		return &frames{sent: sent, most: 100, done: func(m message) { got = append(got, string(m.data)) }}
	}
	w := &wire{from: hear(false), to: hear(true)}
	w.ReadWriteCloser = quick{func() { w.from.Write([]byte("\x81\x03bye")) }}
	if _, err := w.Write([]byte("\x81\x03hey")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"hey", "bye"}) {
		t.Errorf("得到 %q", got)
	}
}
