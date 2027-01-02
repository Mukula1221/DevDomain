package filter

import (
	"io"
	"sync"
	"testing"
)

// endless 是一直送不完的上傳。
type endless struct{}

func (endless) Read(p []byte) (int, error) { return min(len(p), 1000), nil }
func (endless) Close() error               { return nil }

// 伺服器先回答、不收剩下的內容時，另一邊可能還在讀。佔的位子要剛好還回去，不然之後的複製會一直說 busy。
func TestDuplicateFinishesWhileReading(t *testing.T) {
	f := &Filter{outward: newOutward()}
	for range 500 {
		d := &duplicate{ReadCloser: endless{}, f: f, t: &trip{}, most: 100 << 20}
		d.hold(0)
		var reading sync.WaitGroup
		reading.Go(func() {
			for range 50 {
				if _, err := d.Read(make([]byte, 4096)); err != nil && err != io.EOF {
					t.Error(err)
				}
			}
		})
		d.finish()
		reading.Wait()
		if held := f.outward.held.Load(); held != 0 {
			t.Fatalf("還佔著 %d", held)
		}
	}
}
