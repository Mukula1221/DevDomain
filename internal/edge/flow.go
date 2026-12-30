package edge

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"devdomain/lang"
)

const (
	// 閒置的連線只佔 4 KB，正在傳大量資料的才換成 64 KB
	smallSize, bigSize = 4 << 10, 64 << 10
	// 一邊講完之後，另一邊最多可以多久沒有動靜。TCP 分不出對方是在等回答，還是整個離開了
	halfClosed = 5 * time.Minute
	// 請連線結束時，這麼久沒有資料就當成傳完了
	settled = 100 * time.Millisecond
)

var (
	smallBuffers = sync.Pool{New: func() any { b := make([]byte, smallSize); return &b }}
	bigBuffers   = sync.Pool{New: func() any { b := make([]byte, bigSize); return &b }}
)

func release(b *[]byte) {
	if len(*b) == smallSize {
		smallBuffers.Put(b)
	} else {
		bigBuffers.Put(b)
	}
}

// half 是可以只關一個方向的連線：告訴對方「我講完了」，還聽得到對方說話。
type half interface {
	net.Conn
	CloseWrite() error
}

// flow 在來源和目標之間來回送資料。
type flow struct {
	link           *link
	client, target half
	grace, delay   time.Duration

	idle    atomic.Int64 // 閒置多久要結束，0 是不限
	leaving atomic.Bool  // 正在收尾
	until   time.Time    // 收尾最多到什麼時候，leaving 之後才能看
	broken  chan struct{}
	cut     func() // 兩邊都直接切斷
}

func newFlow(l *link, s *setup, client, target half) *flow {
	w := &flow{link: l, client: client, target: target, grace: s.grace, delay: s.delay, broken: make(chan struct{})}
	w.idle.Store(int64(s.idle))
	w.cut = sync.OnceFunc(func() {
		close(w.broken)
		client.Close()
		target.Close()
	})
	return w
}

// run 送到兩邊都講完，或其中一邊斷線。回傳為什麼結束。
func (w *flow) run() (why *lang.Text, bad bool) {
	defer w.cut()
	defer context.AfterFunc(w.link.round, w.leave)()

	type end struct {
		of  half // 哪一邊不再送東西了
		err error
	}
	ends := make(chan end, 2)
	pump := func(from, to half, count *atomic.Int64, delay time.Duration) {
		err := w.pump(from, to, count, delay)
		if err == nil {
			err = to.CloseWrite() // 照轉「我講完了」
		}
		if err != nil {
			w.cut() // 有一邊斷了，另一邊也不用等
		}
		ends <- end{from, err}
	}
	go pump(w.client, w.target, &w.link.sent, 0)
	go pump(w.target, w.client, &w.link.received, w.delay)

	first := <-ends
	switch {
	case w.leaving.Load():
		why = lang.Wrap(context.Cause(w.link.round))
	case errors.Is(first.err, errIdle):
		why = lang.T("閒置逾時")
	case first.err == nil && first.of == w.client:
		why = lang.T("來源關閉連線")
	case first.err == nil:
		why = lang.T("目標關閉連線")
	default:
		why, bad = lang.T("連線中斷"), true
	}
	w.shorten(halfClosed)
	<-ends
	w.sweep()
	return why, bad
}

var errIdle = errors.New("idle")

// pump 把 from 送來的交給 to，到 from 講完為止。
func (w *flow) pump(from, to half, count *atomic.Int64, delay time.Duration) (err error) {
	var out sink = direct{to}
	if delay > 0 {
		out = newLate(to, delay, w.broken)
	}
	defer func() {
		if e := out.finish(); err == nil {
			err = e
		}
	}()
	buf := smallBuffers.Get().(*[]byte)
	defer func() { release(buf) }()
	for {
		w.arm(from)
		n, err := from.Read(*buf)
		if n > 0 {
			count.Add(int64(n))
			w.link.touch()
			if err := out.write((*buf)[:n]); err != nil {
				return err
			}
			w.link.touch() // 對方收得慢的時候，也算有動靜
		}
		switch {
		case errors.Is(err, os.ErrDeadlineExceeded):
			over, idle := w.over()
			if idle {
				return errIdle
			}
			if over {
				return nil
			}
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF): // 後面那個是用 TLS 的對方沒有說再見就關掉
			return nil
		case err != nil:
			return err
		case n == len(*buf) && n == smallSize:
			release(buf)
			buf = bigBuffers.Get().(*[]byte)
		case n < smallSize && len(*buf) == bigSize:
			release(buf)
			buf = smallBuffers.Get().(*[]byte)
		}
	}
}

// arm 決定這次最多等多久。不用限制時就不設，才不會多花時間。
func (w *flow) arm(from half) {
	if w.leaving.Load() {
		from.SetReadDeadline(time.Now().Add(max(0, settled-w.link.quiet())))
		return
	}
	idle := time.Duration(w.idle.Load())
	if idle == 0 {
		return
	}
	from.SetReadDeadline(time.Now().Add(max(0, idle-w.link.quiet())))
	if w.leaving.Load() { // 剛好同時被請結束，上面設的會蓋掉 leave 設的
		from.SetReadDeadline(time.Now())
	}
}

// over 在等到時間之後，看是不是真的該結束了。另一個方向還有動靜的話要繼續等。
func (w *flow) over() (over, idle bool) {
	if w.leaving.Load() {
		return w.link.quiet() >= settled || time.Now().After(w.until), false
	}
	limit := time.Duration(w.idle.Load())
	return false, limit > 0 && w.link.quiet() >= limit
}

// shorten 把閒置的限制縮短。
func (w *flow) shorten(limit time.Duration) {
	if old := time.Duration(w.idle.Load()); old == 0 || old > limit {
		w.idle.Store(int64(limit))
		if !w.leaving.Load() {
			w.wake(time.Now().Add(limit))
		}
	}
}

func (w *flow) wake(at time.Time) {
	w.client.SetReadDeadline(at)
	w.target.SetReadDeadline(at)
}

// leave 請這條連線結束：正在傳的送完，再告訴兩邊。超過時間就直接切斷。
func (w *flow) leave() {
	w.until = time.Now().Add(w.grace)
	w.leaving.Store(true)
	w.wake(time.Now())
	time.AfterFunc(w.grace, w.cut)
}

// sweep 等兩邊真的關掉再關自己這邊。還有沒讀的資料就關的話，系統會送出「連線被重設」，對方可能收不到最後一段。
func (w *flow) sweep() {
	select {
	case <-w.broken:
		return
	default:
	}
	w.wake(time.Now().Add(settled))
	io.Copy(io.Discard, w.client)
	io.Copy(io.Discard, w.target)
}

// sink 是資料要送去的地方。
type sink interface {
	write(b []byte) error
	finish() error // 等全部送出去
}

type direct struct{ to io.Writer }

func (d direct) write(b []byte) error { _, err := d.to.Write(b); return err }
func (d direct) finish() error        { return nil }

// late 讓每一段資料都晚一樣久才送出去，中間不會停下來，所以速度不變。
type late struct {
	wait  time.Duration
	queue chan parcel
	done  chan struct{}
	err   error // done 之後才能看
}

type parcel struct {
	due  time.Time
	data []byte
	buf  *[]byte
}

func newLate(to io.Writer, wait time.Duration, broken <-chan struct{}) *late {
	// 佇列有上限，對方收得慢時才會停下來等。128 段最多 8 MB
	l := &late{wait: wait, queue: make(chan parcel, 128), done: make(chan struct{})}
	go func() {
		defer close(l.done)
		for p := range l.queue {
			if l.err == nil {
				select {
				case <-time.After(time.Until(p.due)):
					_, l.err = to.Write(p.data)
				case <-broken:
					l.err = net.ErrClosed
				}
			}
			release(p.buf)
		}
	}()
	return l
}

func (l *late) write(b []byte) error {
	pool := &smallBuffers
	if len(b) > smallSize {
		pool = &bigBuffers
	}
	buf := pool.Get().(*[]byte)
	l.queue <- parcel{time.Now().Add(l.wait), (*buf)[:copy(*buf, b)], buf}
	return nil
}

func (l *late) finish() error {
	close(l.queue)
	<-l.done
	return l.err
}
