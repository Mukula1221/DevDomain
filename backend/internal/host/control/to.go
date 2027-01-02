package control

import (
	"net/url"
	"strconv"
	"strings"
)

// ToHeader 是自己新增的網域請 devdomain-host 接到哪裡，由 Caddy 加上。
// 要跟 token 一起送才算數，不然惡意網站可以借 devdomain-host 連到這台電腦的任何 port。
const ToHeader = "X-DevDomain-To"

// RunHeader 是 devdomain-host 說這個請求要由 PHP 回答，寫的是哪一支，例如 /index.php。
const RunHeader = "X-DevDomain-Run"

// WaitHeader 是沒有回應時先等多久，跟 ToHeader 一起送才算數。
const WaitHeader = "X-DevDomain-Wait"

// To 是要接到哪裡：這台電腦的某個 port、某個專案的某個 server，或電腦上的某個資料夾。
type To struct {
	Port    int
	Project string // 專案的編號，有值就不看 Port
	Server  string // server 在專案裡的資料夾
	Rule    bool   // 是網域的路徑規則，不是頁面本身

	Folder string // 電腦上的資料夾，有值就只看這個
	SPA    bool   // 找不到檔案時改給 index.html
	Browse bool   // 沒有 index.html 時列出檔案
	PHP    bool   // 要由 PHP 回答的不給檔案，用 RunHeader 說是哪一支
}

func (t To) String() string {
	kind := "project/"
	switch {
	case t.Folder != "":
		how := "-"
		if t.SPA {
			how += "s"
		}
		if t.Browse {
			how += "b"
		}
		if t.PHP {
			how += "p"
		}
		return "folder/" + how + "/" + url.PathEscape(t.Folder)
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
	case "folder":
		how, folder, _ := strings.Cut(rest, "/")
		folder, err := url.PathUnescape(folder)
		return To{Folder: folder, SPA: strings.Contains(how, "s"), Browse: strings.Contains(how, "b"), PHP: strings.Contains(how, "p")}, err == nil && folder != "" && strings.Trim(how, "-sbp") == ""
	case "project", "rule":
		id, server, found := strings.Cut(rest, "/")
		server, err := url.PathUnescape(server)
		return To{Project: id, Server: server, Rule: kind == "rule"}, found && err == nil && id != ""
	}
	return To{}, false
}
