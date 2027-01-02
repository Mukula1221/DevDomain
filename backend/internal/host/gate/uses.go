package gate

import (
	"sync"
	"time"

	"devdomain/internal/host/registry"
)

// uses 記住每個專案的每一份，最後一次有人用是什麼時候。
type uses struct {
	mu   sync.Mutex
	open map[registry.At]int // 還沒結束的請求，包含開著的 WebSocket
	last map[registry.At]time.Time
}

// begin 記下有人開始用，用完要呼叫 end。認不出是誰的不用記。
func (u *uses) begin(at registry.At) (end func()) {
	if at.Project == "" {
		return func() {}
	}
	at.Server = "" // 一份一起算，不分是哪個伺服器
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.open == nil {
		u.open, u.last = map[registry.At]int{}, map[registry.At]time.Time{}
	}
	u.open[at]++
	return func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.open[at]--; u.open[at] == 0 {
			delete(u.open, at)
		}
		u.last[at] = time.Now()
	}
}

// Used 是某一份最後一次有人用的時間，沒有人用過是零。busy 是現在還有人在用。
func (g *Gate) Used(at registry.At) (last time.Time, busy bool) {
	at.Server = ""
	g.uses.mu.Lock()
	defer g.uses.mu.Unlock()
	return g.uses.last[at], g.uses.open[at] > 0
}

// Using 是有人直接連到某個 port。結束時要呼叫 end。
func (g *Gate) Using(port int) (end func()) { return g.uses.begin(g.registry.OnPort(port)) }
