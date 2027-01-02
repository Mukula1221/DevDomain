package control

import (
	"net/url"
	"regexp"
	"strconv"
)

// ServedHeader 是 devdomain-host 和 internal/filter 加在回應上的：這個請求接到哪裡。瀏覽器的開發者工具看得到，Caddy 也會寫進連線記錄。
const ServedHeader = "X-DevDomain-Served"

const ownAnswer = "devdomain"

// 沒有接到伺服器，照網域的設定回答的。
const (
	ByMock    = "mock"    // 假回應
	ByCache   = "cache"   // 快取
	ByLimit   = "limit"   // 限制次數
	ByNetwork = "network" // 模擬網路的失敗
)

// Served 是請求真正接到哪裡。空的代表 devdomain-host 自己回答的。
type Served struct {
	Target string // 主機和 port，在這台電腦上的一律寫 localhost
	Branch string // 哪個分支，主資料夾是空白
	By     string // ByMock 那幾個，接到伺服器的是空白
}

func (s Served) String() string {
	switch {
	case s.By != "":
		return s.By
	case s.Target == "":
		return ownAnswer
	case s.Branch == "":
		return s.Target
	}
	return s.Target + "; branch=" + url.PathEscape(s.Branch)
}

var served = regexp.MustCompile(`^((?:[\w.-]+|\[[0-9a-fA-F:.]+\]):(\d{1,5}))(?:; branch=([\w.~%-]+))?$`)

// ParseServed 讀 String 寫出來的內容。伺服器自己也可能送同名的標頭，寫法不一樣的都不算。
func ParseServed(text string) (s Served, ok bool) {
	switch text {
	case ownAnswer:
		return Served{}, true
	case ByMock, ByCache, ByLimit, ByNetwork:
		return Served{By: text}, true
	}
	m := served.FindStringSubmatch(text)
	if m == nil {
		return Served{}, false
	}
	port, _ := strconv.Atoi(m[2]) // 上面已經確認都是數字
	branch, err := url.PathUnescape(m[3])
	return Served{Target: m[1], Branch: branch}, err == nil && port > 0 && port < 65536
}
