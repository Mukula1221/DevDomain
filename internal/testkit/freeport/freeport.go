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
	held  net.Listener // 佔著自己那一段，要留到程式結束
)

// segment 是這個測試程式用的那一段從哪裡開始，0 是每一段都有人用。
var segment = sync.OnceValue(func() (from int) {
	held, from = take(os.Getpid())
	return from
})

// take 從第 start 段開始，找一段沒有人用的，開著第一個 port 當記號。
func take(start int) (mark net.Listener, from int) {
	for i := range blocks {
		from = first + (start+i)%blocks*block
		if l, err := listen(from); err == nil {
			return l, from
		}
	}
	return nil, 0
}

func listen(port int) (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)) // 開在所有位址的話，Windows 會跳出防火牆詢問
}

// Pick 挑一個 port。同一個測試程式裡不會給兩次，同時在跑的測試程式各用一段。
// 只看現在有沒有人用不夠：在 Linux 上，兩個 Caddy 可以開在同一個 port，請求會跑到別的測試去。
func Pick(t testing.TB) int {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	from := segment()
	if from == 0 {
		t.Fatal("同時在跑的測試太多，沒有空的 port 可以分")
	}
	for range 200 {
		port := from + 1 + rand.IntN(block-1)
		if given[port] {
			continue
		}
		l, err := listen(port)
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
