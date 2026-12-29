// Package freeport 幫測試挑沒有人用的 port。
// 跟 testkit 分開，是因為 testkit 用到的套件，自己的測試不能再用 testkit。
package freeport

import (
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
)

const (
	first  = 10000 // 再後面是系統自己會給的，連出去的連線也會用，挑好之後可能馬上被搶走
	block  = 500
	blocks = 40
)

var (
	mu    sync.Mutex
	given = map[int]bool{}
)

// Pick 挑一個 port。同一個測試程式裡不會給兩次，同時在跑的測試程式各用一段。
// 只看現在有沒有人用不夠：在 Linux 上，兩個 Caddy 可以開在同一個 port，請求會跑到別的測試去。
func Pick(t testing.TB) int {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	for range 200 {
		port := first + os.Getpid()%blocks*block + rand.IntN(block)
		if given[port] {
			continue
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)) // 開在所有位址的話，Windows 會跳出防火牆詢問
		if err != nil {
			continue
		}
		l.Close()
		given[port] = true
		return port
	}
	t.Fatal("找不到空的 port")
	return 0
}
