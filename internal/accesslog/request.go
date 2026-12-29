package accesslog

import (
	"encoding/json"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/host/control"
	"devdomain/lang"
)

// Request 是一筆連線記錄。0.17 以前的只有到 Size 為止的欄位，傳到一半斷線的也少了幾個。
type Request struct {
	Time   time.Time `json:"time"` // 結束的時間
	Host   string    `json:"host"`
	Method string    `json:"method"`
	URI    string    `json:"uri"`
	Status int       `json:"status"`
	Millis float64   `json:"millis"`
	Size   int64     `json:"size"` // 送出幾個 byte

	UUID     string  `json:"uuid,omitempty"`
	Port     int     `json:"port,omitempty"`     // 網址有寫 port 才有
	Received int64   `json:"received,omitempty"` // 收到幾個 byte
	Wait     float64 `json:"wait,omitempty"`     // 多久開始回應
	Target   string  `json:"target,omitempty"`   // 接到哪裡，例如 localhost:53211。DevDomain 自己回答的是空白
	Branch   string  `json:"branch,omitempty"`   // 接到哪個分支，主資料夾是空白
	By       string  `json:"by,omitempty"`       // 照網域的設定回答的是哪一種，例如 control.ByMock
	Proto    string  `json:"proto,omitempty"`
	TLS      string  `json:"tls,omitempty"` // 沒有用 https 是空白
	IP       string  `json:"ip,omitempty"`
	User     string  `json:"user,omitempty"` // 網域設了帳號密碼時，登入的是誰
	Agent    string  `json:"agent,omitempty"`
	Referer  string  `json:"referer,omitempty"`
	Type     string  `json:"type,omitempty"`  // 回應的 Content-Type
	Page     string  `json:"page,omitempty"`  // DevDomain 的提示頁是哪一種，例如 stopped
	Error    string  `json:"error,omitempty"` // Caddy 說的原因，英文
}

// Cut 是傳到一半斷線。Caddy 這時候不知道花了多久，一律記成 0。
func (r Request) Cut() bool { return r.Millis == 0 }

// Gone 是還沒有回應，瀏覽器就先斷線了。499 是 Caddy 給這種情況的代碼。
func (r Request) Gone() bool { return r.Status == 0 || r.Status == 499 }

// Failed 是有問題的，跟畫面上的「只看有問題的」同一個規則。
func (r Request) Failed() bool { return r.Status >= 400 || r.Gone() }

// Stays 是會一直開著的連線，花費是開了多久，不是有多慢。
func (r Request) Stays() bool {
	return r.Status == 101 || strings.HasPrefix(r.Type, "text/event-stream")
}

// Why 是出錯的原因。伺服器自己回的錯誤，這裡不知道原因，是 nil。說法跟網頁的詳細一樣。
func (r Request) Why() *lang.Text {
	switch r.Page {
	case "unreachable":
		return lang.T("目標沒有回應")
	case "nohost":
		return lang.T("背景程式沒有在跑")
	case "stopped":
		return lang.T("伺服器沒有在跑")
	case "starting":
		return lang.T("伺服器還在啟動")
	case "off", "paused":
		return lang.T("暫停中")
	case "missing":
		return lang.T("沒有這個網域")
	case "away":
		return lang.T("連不到別台主機")
	case "untrusted":
		return lang.T("不信任別台主機的憑證")
	case "nofolder":
		return lang.T("找不到這個資料夾")
	case "container":
		return lang.T("container 沒有在跑")
	case "nofile":
		return lang.T("找不到這個檔案")
	}
	if r.Error == "" {
		return nil
	}
	return lang.Raw(r.Error)
}

// Start 是收到請求的時間。
func (r Request) Start() time.Time {
	return r.Time.Add(-time.Duration(r.Millis * float64(time.Millisecond)))
}

// Scheme 以前的記錄看不出有沒有用 https，當成有。
func (r Request) Scheme() string {
	if r.TLS == "" && r.UUID != "" {
		return "http"
	}
	return "https"
}

func (r Request) URL() string {
	host := r.Host
	if r.Port != 0 {
		host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(r.Port))
	}
	return r.Scheme() + "://" + host + r.URI
}

// SplitHost 把請求的 Host 分成網域和 port，沒有寫 port 是 0。
func SplitHost(text string) (host string, port int) {
	host, number, err := net.SplitHostPort(text)
	if err != nil {
		host = text
	}
	port, _ = strconv.Atoi(number)
	return strings.ToLower(host), port
}

// Here 說明記錄裡的位址是誰。container 連回這台電腦時，用的不是 localhost。
type Here struct {
	Addrs []string // container 連回這台電腦用的位址
	Host  int      // devdomain-host 的 port。接到它不算，真正的目標由它自己說
	// Gateway 是從這台電腦連進來時，container 裡看到的位址。
	Gateway string
}

// From 是從哪裡連來的。從這台電腦連的一律是 127.0.0.1。
func (h Here) From(ip string) string {
	if a, _ := netip.ParseAddr(ip); a.IsLoopback() || (ip != "" && ip == h.Gateway) {
		return "127.0.0.1"
	}
	return ip
}

// ownSocket 是接到這台電腦某個 port 用的 socket，例如 unix//run/devdomain/to/ab12cd34.5173.sock。
var ownSocket = regexp.MustCompile(`^(?:unix/)?/.+\.(\d{1,5})\.sock$`)

// Served 是接到哪裡，寫法跟使用者填的一樣。up 是 Caddy 連的位址，at 是 control.ServedHeader 的內容。
// 看不懂的當作不知道，例如中間多一層時是 socket 的路徑。
func (h Here) Served(up, at string) control.Served {
	host, port, err := net.SplitHostPort(up)
	ip, _ := netip.ParseAddr(host)
	local := host == "localhost" || ip.IsLoopback() || slices.Contains(h.Addrs, host)
	if err != nil || (local && port == strconv.Itoa(h.Host)) {
		own := ownSocket.FindStringSubmatch(up)
		if s, known := control.ParseServed(at); known && (own == nil || s.Target != "") { // 連到伺服器的，對方只能說自己又接到哪裡
			return s
		}
		if own != nil {
			if n, _ := strconv.Atoi(own[1]); n < 65536 { // 上面已經確認都是數字
				return control.Served{Target: "localhost:" + own[1]}
			}
		}
		return control.Served{}
	}
	if local {
		host = "localhost"
	}
	return control.Served{Target: net.JoinHostPort(host, port)}
}

// record 是 Caddy 寫的一行。dd_ 開頭的是 internal/caddy/caddyfile 加上去的。
type record struct {
	TS      float64 `json:"ts"`
	Request struct {
		Host, Method, URI, Proto string
		IP                       string `json:"remote_ip"`
	} `json:"request"`
	Status   int     `json:"status"`
	Duration float64 `json:"duration"`
	Size     int64   `json:"size"`
	Received int64   `json:"bytes_read"`
	User     string  `json:"user_id"`
	ID       string  `json:"dd_id"`
	TLS      string  `json:"dd_tls"`
	Agent    string  `json:"dd_ua"`
	Referer  string  `json:"dd_ref"`
	Up       string  `json:"dd_up"`
	Wait     float64 `json:"dd_up_ms"`
	At       string  `json:"dd_at"`
	Type     string  `json:"dd_type"`
	Page     string  `json:"dd_page"`
	Error    string  `json:"dd_err"`
}

// read 讀一行。ts 是那一行的時間，不是連線記錄的 ok 是 false。
func (h Here) read(line []byte) (r Request, ts float64, ok bool) {
	var e record
	if json.Unmarshal(line, &e) != nil {
		return Request{}, 0, false
	}
	if e.Request.Method == "" {
		return Request{}, e.TS, false
	}
	host, port := SplitHost(e.Request.Host)
	at := h.Served(e.Up, e.At)
	return Request{
		Time: seconds(e.TS), Host: host, Method: e.Request.Method, URI: e.Request.URI, Status: e.Status, Millis: e.Duration * 1000, Size: e.Size,
		UUID: e.ID, Port: port, Received: e.Received, Wait: e.Wait, Target: at.Target, Branch: at.Branch, By: at.By, Proto: e.Request.Proto, TLS: e.TLS,
		IP: h.From(e.Request.IP), User: e.User, Agent: e.Agent, Referer: e.Referer, Type: e.Type, Page: e.Page, Error: e.Error,
	}, e.TS, true
}
