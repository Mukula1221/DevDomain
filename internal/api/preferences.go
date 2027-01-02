package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"devdomain/internal/reply"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// Preferences 是使用者對畫面的偏好。跟設定分開放，匯出設定和變更紀錄裡都不會有。
type Preferences struct {
	Mode  string            `json:"mode"`
	Color string            `json:"color"`
	Lang  string            `json:"lang"` // 語言的代碼，auto 是跟著瀏覽器
	View  map[string]string `json:"view"` // 各個畫面自己記的東西，例如上次看的分類
}

var (
	modes  = []string{"auto", "light", "dark"}
	colors = []string{"blue", "violet", "amber", "teal", "rose", "graphite"}
)

const auto = "auto"

const maxViews, maxViewText = 60, 2000 // 總覽勾選的專案記成一串編號，一個 9 個字

func (s *Server) preferencesFile() string {
	return filepath.Join(s.Engine.DataDir, "devdomain", "preferences.json")
}

// preferences 讀不懂檔案時用預設的，不能因為顏色存壞了就打不開畫面。
func (s *Server) preferences() Preferences {
	var p Preferences
	if b, err := os.ReadFile(s.preferencesFile()); err == nil {
		if json.Unmarshal(b, &p) != nil {
			p = Preferences{}
		}
	}
	if !slices.Contains(modes, p.Mode) {
		p.Mode = modes[0]
	}
	if !slices.Contains(colors, p.Color) {
		p.Color = colors[0]
	}
	if p.View == nil {
		p.View = map[string]string{}
	}
	p.Lang = cmp.Or(string(s.Engine.Chosen()), auto) // 跟提示頁和背景程式共用，所以由 Engine 記
	return p
}

// changePreferences 只改有寫的，其他維持原樣。View 裡的值是 null 就刪掉。
func (s *Server) changePreferences(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Mode, Color, Lang *string
		View              map[string]*string
	}
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	s.prefs.Lock()
	defer s.prefs.Unlock()
	p := s.preferences()
	for _, x := range []struct {
		value   *string
		allowed []string
		into    *string
	}{{b.Mode, modes, &p.Mode}, {b.Color, colors, &p.Color}} {
		if x.value == nil {
			continue
		}
		if !slices.Contains(x.allowed, *x.value) {
			return reply.Because(http.StatusUnprocessableEntity, lang.T("沒有「{what}」這個選項", *x.value))
		}
		*x.into = *x.value
	}
	if b.Lang != nil {
		if *b.Lang != auto && !lang.Valid(lang.Code(*b.Lang)) {
			return reply.Because(http.StatusUnprocessableEntity, lang.T("沒有「{what}」這個選項", *b.Lang))
		}
		if err := s.Engine.Choose(r.Context(), lang.Code(strings.TrimPrefix(*b.Lang, auto))); err != nil {
			return err
		}
		p.Lang = *b.Lang
	}
	for name, value := range b.View {
		if value == nil {
			delete(p.View, name)
			continue
		}
		p.View[name] = *value
		if len(name) > maxViewText || len(*value) > maxViewText || len(p.View) > maxViews {
			return reply.Because(http.StatusUnprocessableEntity, lang.T("偏好設定過多"))
		}
	}
	out, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := filesys.WriteFile(s.preferencesFile(), out, 0o600); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return reply.Because(http.StatusInternalServerError, lang.T("無法儲存偏好設定，沒有寫入權限"))
		}
		return err
	}
	reply.JSON(w, http.StatusOK, p)
	return nil
}
