package gate

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"devdomain/internal/host/registry"
)

// ConsolePath 收網頁裡的錯誤，由 report.js 送來。
const ConsolePath = "/.devdomain/console"

const (
	mostSaid    = 20        // 一次最多幾則，跟 report.js 一樣
	longestSaid = 4000      // 每一則最多幾個字
	mostConsole = 512 << 10 // 一個請求最多幾個 byte
)

// 網頁裡的錯誤是哪一種。
const (
	Uncaught = "error"
	Promise  = "promise"
	Printed  = "console"
	Load     = "load" // 圖片或程式載入失敗，Text 是網址
)

// Said 是網頁裡的一則錯誤。
type Said struct {
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Times int    `json:"times"` // 連續出現幾次
}

// serveConsole 收下網頁送來的錯誤。at 是那個網頁是誰的。
func (g *Gate) serveConsole(w http.ResponseWriter, r *http.Request, at registry.At) {
	// 別的網站也送得到這裡，瀏覽器會老實說是從哪裡來的。log 會給 AI 工具看，不能讓別人塞東西進來
	if r.Method != http.MethodPost || r.Header.Get("Sec-Fetch-Site") != "same-origin" || g.Console == nil || !g.registry.Extras(at).Console {
		http.Error(w, "DevDomain: 403", http.StatusForbidden)
		return
	}
	var list []Said
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, mostConsole)).Decode(&list); err != nil {
		http.Error(w, "DevDomain: 400", http.StatusBadRequest)
		return
	}
	list = slices.DeleteFunc(list[:min(len(list), mostSaid)], func(s Said) bool {
		return strings.TrimSpace(s.Text) == "" || !slices.Contains([]string{Uncaught, Promise, Printed, Load}, s.Kind)
	})
	for i := range list {
		list[i].Text = short(strings.TrimSpace(list[i].Text), longestSaid)
	}
	if len(list) > 0 {
		g.Console(at, list)
	}
	w.WriteHeader(http.StatusNoContent)
}

// short 最多留 most 個 byte，不會切到一個字的中間。
func short(s string, most int) string {
	if len(s) <= most {
		return s
	}
	for most > 0 && !utf8.RuneStart(s[most]) {
		most--
	}
	return s[:most] + "…"
}
