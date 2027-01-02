package filter

import (
	"encoding/binary"
	"errors"
	"io"
	"time"
)

// frames 從 WebSocket 其中一個方向的資料裡認出一則一則訊息。只看不改，資料照原樣往下送。
type frames struct {
	sent bool
	most int64 // 每一則最多留多少
	done func(message)

	head   []byte // 還沒收完的 frame 開頭
	inside bool   // 正在收內容
	op     byte
	last   bool // 是一則訊息的最後一個 frame
	left   int64
	key    [4]byte // 瀏覽器送出的都用這個遮罩過
	at     int

	data    message // 正在收的訊息，可能分成好幾個 frame
	control message // ping、close 會插在別的訊息中間
	lost    bool    // 看不懂了
}

func (f *frames) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 && !f.lost {
		if !f.inside {
			f.head = append(f.head, p[0])
			p = p[1:]
			if len(f.head) == headSize(f.head) {
				f.open()
			}
			continue
		}
		take := p[:min(int64(len(p)), f.left)]
		f.keep(take)
		p = p[len(take):]
		if f.left -= int64(len(take)); f.left == 0 {
			f.close()
		}
	}
	return n, nil
}

// headSize 是 frame 的開頭有多長。還不知道時回傳至少要幾個 byte。
func headSize(b []byte) int {
	if len(b) < 2 {
		return 2
	}
	n := 2
	switch b[1] & 0x7f {
	case 126:
		n += 2
	case 127:
		n += 8
	}
	if b[1]&0x80 != 0 {
		n += 4
	}
	return n
}

func (f *frames) open() {
	b := f.head
	f.head = nil
	f.op, f.last = b[0]&0x0f, b[0]&0x80 != 0
	rest := b[2:]
	switch length := b[1] & 0x7f; length {
	case 126:
		f.left, rest = int64(binary.BigEndian.Uint16(rest)), rest[2:]
	case 127:
		f.left, rest = int64(binary.BigEndian.Uint64(rest)), rest[8:]
	default:
		f.left = int64(length)
	}
	f.key, f.at = [4]byte{}, 0
	copy(f.key[:], rest) // 伺服器送來的沒有遮罩，剩下是空的
	if f.left < 0 {
		f.lost = true
		return
	}
	switch f.op {
	case 0: // 接著上一個
	case 1:
		f.data = message{Kind: "text"}
	case 2:
		f.data = message{Kind: "binary"}
	default:
		f.control = message{Kind: "close"}
	}
	if f.inside = f.left > 0; !f.inside {
		f.close()
	}
}

func (f *frames) into() *message {
	if f.op >= 8 {
		return &f.control
	}
	return &f.data
}

func (f *frames) keep(p []byte) {
	m := f.into()
	m.Size += int64(len(p))
	room := max(0, f.most-int64(len(m.data)))
	for i := range p[:min(int64(len(p)), room)] {
		m.data = append(m.data, p[i]^f.key[(f.at+i)%4])
	}
	f.at = (f.at + len(p)) % 4
}

func (f *frames) close() {
	f.inside = false
	if (f.op >= 8 && f.op != 8) || !f.last { // ping 和 pong 只是確認還連著
		return
	}
	m := *f.into()
	*f.into() = message{}
	m.Sent, m.At = f.sent, time.Now()
	f.done(m)
}

// wire 是升級之後的連線。讀到的是伺服器送來的，寫進去的是瀏覽器送出的。
type wire struct {
	io.ReadWriteCloser
	from, to *frames // 經過的資料也給它們看一份。沒有在記是 nil
}

func (w *wire) Read(p []byte) (int, error) {
	n, err := w.ReadWriteCloser.Read(p)
	if w.from != nil {
		w.from.Write(p[:n])
	}
	return n, err
}

func (w *wire) Write(p []byte) (int, error) {
	if w.to != nil { // 先記再送。伺服器回得很快時，回答會比這裡早記到，順序就反了
		w.to.Write(p)
	}
	return w.ReadWriteCloser.Write(p)
}

// CloseWrite 是瀏覽器說不會再送了，但是還要收。
func (w *wire) CloseWrite() error {
	if c, ok := w.ReadWriteCloser.(interface{ CloseWrite() error }); ok {
		return c.CloseWrite()
	}
	return errors.ErrUnsupported
}
