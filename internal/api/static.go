package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"

	"devdomain/lang"
)

var htmlTag = regexp.MustCompile(`<html[^>]*>`)

func (s *Server) static() http.Handler {
	files := http.FileServerFS(s.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // 檔名有雜湊，內容不會變
		} else {
			w.Header().Set("Cache-Control", "no-cache")
			if _, err := fs.Stat(s.UI, name); name == "" || err != nil {
				s.index(w, r) // 畫面自己處理網址，例如 /logs
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

// index 送出網頁時就寫好顏色和語言，畫面才不會先閃一下別的。
func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	page, err := fs.ReadFile(s.UI, "index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	p := s.preferences()
	if !s.signed(r) { // 記著看過哪個專案，登入之前不能給
		p.View = map[string]string{}
	}
	view, err := json.Marshal(p.View)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	speaks := lang.Of(s.speaks(r))
	direction := "ltr"
	if speaks.RightToLeft() {
		direction = "rtl"
	}
	page = htmlTag.ReplaceAllLiteral(page, fmt.Appendf(nil, `<html data-mode="%s" data-color="%s" data-view="%s" data-lang="%s" lang="%s" dir="%s">`, p.Mode, p.Color, html.EscapeString(string(view)), p.Lang, speaks.Tag, direction))
	w.Header().Set("Vary", "Accept-Language")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page))
}
