package filter

import (
	"fmt"
	"testing"
	"time"
)

// 往回推一分鐘內最多三次，不是整點歸零。
func TestLimiter(t *testing.T) {
	start := time.Date(2026, 12, 29, 12, 0, 50, 0, time.UTC)
	l := &limiter{count: 3, per: time.Minute}
	for _, c := range []struct {
		key    string
		second int
		wait   time.Duration
	}{
		{"a", 0, 0}, {"a", 20, 0}, {"a", 30, 0},
		{"a", 40, 20 * time.Second}, // 第一次的 60 秒後
		{"b", 40, 0},                // 各算各的
		{"a", 59, time.Second},
		{"a", 60, 0}, // 第一次的過了
		{"a", 61, 19 * time.Second},
	} {
		if wait := l.take(c.key, start.Add(time.Duration(c.second)*time.Second)); wait != c.wait {
			t.Errorf("%s 在第 %d 秒要等 %s，得到 %s", c.key, c.second, c.wait, wait)
		}
	}
}

// 每個人都是新的來源時，記憶體不能一直長。
func TestLimiterForgets(t *testing.T) {
	l := &limiter{count: 1, per: time.Minute}
	now := time.Now()
	for i := range 3 * mostKeys {
		l.take(fmt.Sprint(i), now.Add(time.Duration(i)*time.Millisecond))
	}
	if n := len(l.seen); n > mostKeys {
		t.Errorf("還記著 %d 個", n)
	}
}
