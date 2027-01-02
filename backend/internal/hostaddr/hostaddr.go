// Package hostaddr 找出 container 要用哪個位址，才連得回使用者的電腦。
package hostaddr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"devdomain/internal/config"
)

// Fallback 是測不出來時用的位址，Docker 都有提供。
const Fallback = "host.docker.internal"

// PingPath 是用來認出自己的網址路徑。
const PingPath = "/.devdomain/ping"

// Candidates 由最可靠排到最不可靠。Podman 在 Windows 上會把 host.docker.internal
// 指到自己的虛擬機，所以把 Podman 真正連得到 Windows 的位址排在前面。
var Candidates = []string{"192.168.127.254", Fallback, "host.containers.internal"}

// Detect 從 container 裡面，用每個候選位址連自己對外開的 port。
// 拿得回同一個 token 的，就是真的連得回使用者電腦的位址。
func Detect(ctx context.Context, candidates []string, port int, token string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	found := make([]chan bool, len(candidates))
	for i, host := range candidates {
		found[i] = make(chan bool, 1)
		go func() {
			found[i] <- ping(ctx, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port))+PingPath, token)
		}()
	}
	for i, ok := range found {
		if <-ok {
			return candidates[i], true
		}
	}
	return "", false
}

func ping(ctx context.Context, client *http.Client, url, token string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Host = "localhost" // 管理畫面只收 localhost 的請求
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 256))
	return err == nil && strings.TrimSpace(string(b)) == token
}

// PingHandler 回覆 token，給 Detect 認出自己。
func PingHandler(token string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, token)
	}
}

// ListenHint 是建議開發 server 監聽的位址。偵測得到本機位址時，開在 127.0.0.1 就連得到。
// Docker 直接裝在 Linux 上時連不到 127.0.0.1，要開在 Docker 橋接網路的位址。
// 不建議開在 0.0.0.0，同一個網路的人也會連得到。
func ListenHint(detected bool) string {
	if detected {
		return "127.0.0.1"
	}
	return bridge()
}

// bridge 是 Docker 橋接網路上，這台電腦的位址。啟動 container 時寫進 hosts 檔，不會變。
var bridge = sync.OnceValue(func() string { return addressOf(Fallback) })

func addressOf(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
	if err != nil || len(found) == 0 {
		return "0.0.0.0"
	}
	return found[0].Unmap().String()
}

// Gateway 是 container 的出口。從這台電腦連進來的，在 container 裡看到的都是這個位址。沒有是空白。
var Gateway = sync.OnceValue(func() string {
	table, err := os.ReadFile("/proc/net/route")
	if err != nil { // 不在 Linux 上
		return ""
	}
	return gatewayIn(string(table))
})

// gatewayIn 找預設的那一條。位址是 16 進位，而且前後顛倒，例如 0104590A 是 10.89.4.1。
func gatewayIn(table string) string {
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "00000000" {
			continue
		}
		if n, err := strconv.ParseUint(f[2], 16, 32); err == nil {
			return netip.AddrFrom4([4]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)}).String()
		}
	}
	return ""
}

// 目標連不連得到，或資料夾在不在。
const (
	Reachable  = "ok"
	Refused    = "refused"    // 那個 port 沒有程式在聽
	Timeout    = "timeout"    // 沒有回應
	Unresolved = "unresolved" // 找不到這個主機名稱
	Hidden     = "hidden"     // 有開，但是開在 container 連不到的位址
	Gone       = "gone"       // 資料夾不見了
)

// Check 從 container 連一次目標。
func Check(ctx context.Context, t config.Target, hostAddr string) string {
	host := t.Host
	if t.Local {
		host = hostAddr
	}
	d := net.Dialer{Timeout: 1500 * time.Millisecond}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(t.Port)))
	if err == nil {
		conn.Close()
		return Reachable
	}
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns) && !dns.IsTimeout:
		return Unresolved
	case errors.Is(err, syscall.ECONNREFUSED):
		return Refused
	default:
		return Timeout
	}
}
