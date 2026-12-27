package control

import (
	"net/url"
	"strconv"
	"strings"
)

// ToHeader 是自己新增的網域請 devdomain-host 接到哪裡，由 Caddy 加上。
// 要跟 token 一起送才算數，不然惡意網站可以借 devdomain-host 連到這台電腦的任何 port。
const ToHeader = "X-DevDomain-To"

// To 是要接到哪裡：這台電腦的某個 port，或某個專案的某個 server。
type To struct {
	Port    int
	Project string // 專案的編號，有值就不看 Port
	Server  string // server 在專案裡的資料夾
	Rule    bool   // 是網域的路徑規則，不是頁面本身
}

func (t To) String() string {
	kind := "project/"
	switch {
	case t.Project == "":
		return "port/" + strconv.Itoa(t.Port)
	case t.Rule:
		kind = "rule/"
	}
	return kind + t.Project + "/" + url.PathEscape(t.Server)
}

// ParseTo 讀 String 寫出來的內容。
func ParseTo(text string) (t To, ok bool) {
	kind, rest, _ := strings.Cut(text, "/")
	switch kind {
	case "port":
		n, err := strconv.Atoi(rest)
		return To{Port: n}, err == nil && n > 0 && n < 65536
	case "project", "rule":
		id, server, found := strings.Cut(rest, "/")
		server, err := url.PathUnescape(server)
		return To{Project: id, Server: server, Rule: kind == "rule"}, found && err == nil && id != ""
	}
	return To{}, false
}
