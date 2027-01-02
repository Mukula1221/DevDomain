package view

import (
	"slices"
	"strings"
	"time"

	"devdomain/internal/host/registry"
)

// 用一個字串說是哪個網域或哪個專案。
const (
	SiteKey      = "site:"
	ProjectKey   = "project:"
	ContainerKey = "container:" // 後面是網域
)

// Told 拆成專案的編號或網域的編號，不是的都是空白。
func Told(key string) (project, site string) {
	if id, ok := strings.CutPrefix(key, ProjectKey); ok {
		return id, ""
	}
	site, ok := strings.CutPrefix(key, SiteKey)
	if !ok {
		return "", ""
	}
	return "", site
}

// Together 是要跟這個 container 的網域一起分享的，自己排第一個。
// 同一個 compose 專案的會有一樣的結尾，例如 web.shop.localhost 和 api.shop.localhost。
func (s State) Together(domain string) (out []string) {
	if domain == "" { // 沒有網域的 container
		return nil
	}
	_, family, _ := strings.Cut(domain, ".")
	for _, c := range s.State.Containers {
		if c.Domain == domain {
			out = slices.Insert(out, 0, domain)
		} else if family != "localhost" && strings.HasSuffix(c.Domain, "."+family) {
			out = append(out, c.Domain)
		}
	}
	if !slices.Contains(out, domain) {
		return nil
	}
	return out
}

// Share 是一個正在分享給手機看的。這裡不能有網址，會出現在狀態裡，網址只有打開的人能知道。
type Share struct {
	ID      string    `json:"id"`
	Of      string    `json:"of"`    // 哪一個專案或網域，跟 engine.ProjectKey 和 SiteKey 一樣
	Host    string    `json:"host"`  // 打開連結會看到的網域
	Hosts   []string  `json:"hosts"` // 一起分享的，包含上面那個
	Address string    `json:"address"`
	Until   time.Time `json:"until"`
	Seen    int       `json:"seen"` // 幾台裝置打開過
}

// Link 是給使用者看的，多了可以打開的網址。
type Link struct {
	Share
	URL  string `json:"url"`
	Size int    `json:"size"` // QR code 一邊有幾格
	Path string `json:"path"` // 畫成 SVG 的 path，一格是 1
}

// ShareRequest 是要分享什麼。
type ShareRequest struct {
	Of      string        `json:"of"`
	Domains []ShareDomain `json:"domains"`
	For     time.Duration `json:"for"`
	Address string        `json:"address"` // 空白是自動選
}

// ShareDomain 是要分享的網域。
type ShareDomain struct {
	Host string `json:"host"`
	HTTP int    `json:"http"` // 只用 http 的網域開在哪個 port，0 是用 https
}

// Sharing 是打開對話框時要知道的。
type Sharing struct {
	Addresses []Address `json:"addresses"` // 手機可能連得到的位址，平常上網用的在最前面
	Shares    []Share   `json:"shares"`
}

// Address 是這台電腦在某個網路上的位址。
type Address struct {
	IP   string `json:"ip"`
	Name string `json:"name"` // 網路卡的名稱，例如 Wi-Fi。使用者自己指定的是空白
}

// Now 是專案現在的網域，不含每個分支固定的。
func Now(p registry.ProjectState) (out []string) { return under(p, p.Name) }
