package engine

import (
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/config"
)

// linger 是不再經過中間層之後，內層的入口多留多久。
// 換設定時，舊的外層手上可能還有請求，會送進中間層再從內層出來。內層一起關掉的話，那幾個請求會收到 502。
const linger = 3 * time.Second

// passing 是哪些網域經過中間層。值是什麼時候停的，零是還在經過。
type passing struct {
	mu   sync.Mutex
	left map[string]time.Time
}

// keep 記下現在經過的，回傳剛停止、內層還要留著的。
func (p *passing) keep(now time.Time, through []string) (kept []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.left == nil {
		p.left = map[string]time.Time{}
	}
	for _, key := range through {
		p.left[key] = time.Time{}
	}
	for key, at := range p.left {
		if slices.Contains(through, key) {
			continue
		}
		if at.IsZero() {
			at = now
			p.left[key] = now
		}
		if now.Sub(at) >= linger {
			delete(p.left, key)
			continue
		}
		kept = append(kept, key)
	}
	slices.Sort(kept)
	return kept
}

// over 是有留夠久、可以收掉的。
func (p *passing) over(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, at := range p.left {
		if !at.IsZero() && now.Sub(at) >= linger {
			return true
		}
	}
	return false
}

// InnerLeft 是有內層的入口留夠久了，要用 Reapply 收掉。
func (e *Engine) InnerLeft() bool { return e.passing.over(time.Now()) }

// renderToApply 跟 Render 一樣，再加上剛停止的那幾個。Caddy 真的會用到的才用這個，預覽用 Render。
func (e *Engine) renderToApply(c config.Config) caddy.Output {
	env := e.env(c.Settings)
	env.Certs = e.certFiles(c)
	sites, hosts := env.Through(c)
	through := slices.Clone(hosts)
	for _, id := range sites {
		through = append(through, SiteKey(id))
	}
	for _, key := range e.passing.keep(time.Now(), through) {
		if id, ok := strings.CutPrefix(key, siteKey); ok {
			env.Kept = append(env.Kept, id)
		} else {
			env.KeptHosts = append(env.KeptHosts, key)
		}
	}
	return e.Caddy.Render(c, env)
}
