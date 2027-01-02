// Package relay 讓好幾個目標的網域，連得到這台電腦上的每一個伺服器。
//
// Caddy 在 container 裡，連不到只開在 ::1 的伺服器，要請 devdomain-host 接過去。可是 Caddy 分配請求時，每個目標要有自己的位址，
// 所以每個目標各開一個 unix socket，有人連進來就請 devdomain-host 接到那個 port。
// 伺服器沒開時把 socket 拿掉。留著的話，Caddy 會以為連到了，要等到斷線才知道不行，POST 就不會換下一個目標。
package relay

import (
	"path"
	"strconv"
	"strings"
)

const ending = ".sock"

// Socket 是某個網域的某個 port 用的 socket。每個網域分開，處理中的數量和失敗次數才不會混在一起。
func Socket(dir, site string, port int) string {
	return dir + "/" + site + "." + strconv.Itoa(port) + ending
}

// Parse 讀 Socket 寫出來的位置。
func Parse(socket string) (site string, port int, ok bool) {
	name, found := strings.CutSuffix(path.Base(socket), ending)
	site, text, dotted := strings.Cut(name, ".")
	port, err := strconv.Atoi(text)
	return site, port, found && dotted && err == nil
}
