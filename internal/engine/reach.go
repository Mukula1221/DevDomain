package engine

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/hostaddr"
)

// Reach 檢查所有目標連不連得到，回傳「目標 → 結果」。暫停的不檢查，專案的狀態 devdomain-host 另外會說。
func (e *Engine) Reach(ctx context.Context, c config.Config) map[string]string {
	ports, others := map[int]bool{}, map[string]config.Target{}
	add := func(a config.Action) {
		if port, ok := a.Through(); ok {
			ports[port] = true
			return
		}
		if a.Type != config.TypeProxy {
			return
		}
		for _, raw := range a.Targets {
			if t, err := config.ParseTarget(raw); err == nil {
				others[t.String()] = t
			}
		}
	}
	for _, s := range c.Sites {
		if c.Paused || s.Paused {
			continue
		}
		add(s.Action)
		for _, r := range s.Rules {
			add(r.Action)
		}
	}
	out := map[string]string{}
	open, asked := e.openPorts(ctx, c.Settings, slices.Sorted(maps.Keys(ports)))
	for port := range ports {
		t := config.Target{Host: "localhost", Port: port, Local: true}
		if !asked { // 沒有 devdomain-host，container 自己連
			others[t.String()] = t
			continue
		}
		out[t.String()] = hostaddr.Refused
		if slices.Contains(open, port) {
			out[t.String()] = hostaddr.Reachable
		}
	}

	host, _ := e.HostAddress(c.Settings)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name, t := range others {
		wg.Go(func() {
			state := hostaddr.Check(ctx, t, host)
			mu.Lock()
			defer mu.Unlock()
			out[name] = state
		})
	}
	wg.Wait()
	return out
}

// askLimit 是最多等 devdomain-host 多久。它每個 port 最多試 2 秒，再久就是卡住了。
var askLimit = 4 * time.Second

// openPorts 問 devdomain-host 哪些 port 連得到。問不到時 asked 是 false。
func (e *Engine) openPorts(ctx context.Context, s config.Settings, ports []int) (open []int, asked bool) {
	host := e.Host(s)
	if host == nil || len(ports) == 0 {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	var got control.Ports
	err := host.Call(ctx, http.MethodPost, "reach", control.Ports{Ports: ports}, &got)
	return got.Ports, err == nil
}
