package caddy

import (
	"context"
	"encoding/json"
	"regexp"

	"devdomain/internal/caddy/caddyfile"
	"devdomain/internal/config"
	"devdomain/lang"
)

// Target 是 Caddy 看到的某個目標。
type Target struct {
	Active  int  `json:"active"`  // 正在處理幾個請求
	Fails   int  `json:"fails"`   // 最近失敗幾次，過一陣子會忘掉
	Skipped bool `json:"skipped"` // 壞掉了，先不送請求過去
}

// 沒有其他地方看得到健康檢查的結果。Caddy 每 10 秒才更新一次這個數字
var healthyRE = regexp.MustCompile(`(?m)^caddy_reverse_proxy_upstreams_healthy\{upstream="([^"]+)"\} ([01])$`)

// Targets 是每個網域的每個目標現在怎樣，用網域的編號和目標找。只有好幾個目標的才有。
func (s *Server) Targets(ctx context.Context, c config.Config, env Env) (map[string]map[string]Target, error) {
	out := map[string]map[string]Target{}
	addresses := map[string]map[string]string{}
	for _, site := range c.Sites {
		if c.Paused || site.Paused {
			continue
		}
		if list := caddyfile.Addresses(site, env); len(list) > 0 {
			addresses[site.ID] = list
		}
	}
	if len(addresses) == 0 {
		return out, nil
	}
	body, err := s.admin.get(ctx, "/reverse_proxy/upstreams")
	if err != nil {
		return nil, err
	}
	var all []struct {
		Address     string `json:"address"`
		NumRequests int    `json:"num_requests"`
		Fails       int    `json:"fails"`
	}
	if err := json.Unmarshal([]byte(body), &all); err != nil {
		return nil, lang.T("無法辨識 Caddy 的回應：{why}", err)
	}
	metrics, err := s.admin.get(ctx, "/metrics")
	if err != nil {
		return nil, err
	}
	skipped := map[string]bool{}
	for _, m := range healthyRE.FindAllStringSubmatch(metrics, -1) {
		skipped[m[1]] = m[2] == "0"
	}
	seen := map[string]Target{}
	for _, x := range all {
		seen[x.Address] = Target{Active: x.NumRequests, Fails: x.Fails, Skipped: skipped[x.Address]}
	}
	for id, list := range addresses {
		out[id] = map[string]Target{}
		for target, address := range list {
			if t, ok := seen[address]; ok {
				out[id][target] = t
			}
		}
	}
	return out, nil
}
