// Package tail 只留最後一段輸出，用來說明程式為什麼結束。
package tail

import (
	"bytes"
	"sync"
)

// Tail 可以當成程式的輸出，邊寫邊讀也沒關係。
type Tail struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

// New 最多留 limit 個 byte。
func New(limit int) *Tail { return &Tail{limit: limit} }

func (t *Tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if extra := t.buf.Len() - t.limit; extra > 0 {
		t.buf.Next(extra)
	}
	return len(p), nil
}

func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}
