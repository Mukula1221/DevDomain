package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// 使用者電腦上的 devdomain-host 負責自動偵測的專案，這裡只負責轉達。
// token 留在這裡，不會交給瀏覽器。

type hostView struct {
	Enabled bool            `json:"enabled"` // 用 docker compose 直接啟動時沒有這個功能
	Online  bool            `json:"online"`
	State   json.RawMessage `json:"state"`
}

func (s *Server) hostState(r *http.Request, settings config.Settings) hostView {
	host := s.Engine.Host(settings)
	if host == nil {
		return hostView{}
	}
	host = host.In(s.speaks(r))
	view := hostView{Enabled: true}
	wait := 500 * time.Millisecond // 沒開的時候，不能讓整個畫面跟著等
	if s.hostSeen.Load() {
		// 剛剛還連得上的話，可能只是電腦正忙，例如在編譯。太早放棄，專案會從畫面上閃一下不見
		wait = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	defer cancel()
	status, body, err := host.Do(ctx, http.MethodGet, "state", nil)
	if err == nil && status == http.StatusOK && json.Valid(body) {
		view.Online, view.State = true, body
	}
	s.hostSeen.Store(view.Online)
	return view
}

func (s *Server) hostAction(w http.ResponseWriter, r *http.Request) error {
	// 只查資料的請求 CrossOriginProtection 不擋。這裡的會去讀網址上寫的資料夾，寫成別台電腦的，Windows 就會連過去並送出登入資料
	if from := r.Header.Get("Sec-Fetch-Site"); from != "" && from != "same-origin" && from != "none" {
		return reply.Because(http.StatusForbidden, lang.T("管理畫面只能從 localhost 開啟"))
	}
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	host := s.Engine.Host(c.Settings)
	if host == nil {
		return reply.Because(http.StatusNotFound, lang.T("目前的啟動方式不支援自動偵測。請在 DevDomain 資料夾使用{command}啟動", s.Engine.Command("up")))
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	action := r.PathValue("action")
	if r.URL.RawQuery != "" {
		action += "?" + r.URL.RawQuery
	}
	status, answer, err := host.In(s.speaks(r)).Do(r.Context(), r.Method, action, body)
	if err != nil {
		reply.JSON(w, http.StatusServiceUnavailable, reply.New("host-down", "", lang.T("背景程式未執行。請在 DevDomain 資料夾執行{command}", s.Engine.Command("up"))).Said(s.speaks(r)))
		return nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(answer) // 對方已經斷線的話，寫不進去也沒關係
	return nil
}
