package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/reply"
)

// 使用者電腦上的 devdomain-host 負責自動接上的專案，這裡只負責轉達。
// token 留在這裡，不會交給瀏覽器。

type hostView struct {
	Enabled bool            `json:"enabled"` // 用 docker compose 直接啟動時沒有這個功能
	Online  bool            `json:"online"`
	State   json.RawMessage `json:"state"`
}

var errHostDown = errors.New("devdomain-host 沒有在跑。在 DevDomain 的資料夾執行 devdomain up")

func (s *Server) hostState(ctx context.Context, settings config.Settings) hostView {
	view := hostView{Enabled: s.Engine.HostToken != ""}
	if !view.Enabled {
		return view
	}
	wait := 500 * time.Millisecond // 沒開的時候，不能讓整個畫面跟著等
	if s.hostSeen.Load() {
		// 剛剛還連得上的話，可能只是電腦正忙，例如在編譯。太早放棄，專案會從畫面上閃一下不見
		wait = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	status, body, err := s.askHost(ctx, settings, http.MethodGet, "state", nil)
	if err == nil && status == http.StatusOK && json.Valid(body) {
		view.Online, view.State = true, body
	}
	s.hostSeen.Store(view.Online)
	return view
}

func (s *Server) askHost(ctx context.Context, settings config.Settings, method, action string, body []byte) (int, []byte, error) {
	addr, _ := s.Engine.HostAddress(settings)
	req, err := http.NewRequestWithContext(ctx, method, "http://"+net.JoinHostPort(addr, strconv.Itoa(s.Engine.HostPort))+"/.devdomain/host/"+action, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-DevDomain-Token", s.Engine.HostToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	return res.StatusCode, b, err
}

func (s *Server) hostAction(w http.ResponseWriter, r *http.Request) error {
	if s.Engine.HostToken == "" {
		return reply.Because(http.StatusNotFound, "這樣啟動沒有自動接上的功能，改用 devdomain up")
	}
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	action := r.PathValue("action")
	if r.URL.RawQuery != "" {
		action += "?" + r.URL.RawQuery
	}
	status, answer, err := s.askHost(r.Context(), c.Settings, r.Method, action, body)
	if err != nil {
		reply.JSON(w, http.StatusServiceUnavailable, reply.Error{Code: "host-down", Message: errHostDown.Error()})
		return nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(answer) // 對方已經斷線的話，寫不進去也沒關係
	return nil
}
