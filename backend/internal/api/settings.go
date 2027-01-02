package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"devdomain/internal/alerts"
	"devdomain/internal/config"
	"devdomain/internal/reply"
	"devdomain/lang"
)

func (s *Server) service(w http.ResponseWriter, r *http.Request) error {
	var err error
	switch r.PathValue("action") {
	case "start":
		err = s.Engine.PauseAll(r.Context(), false)
	case "pause":
		err = s.Engine.PauseAll(r.Context(), true)
	case "restart":
		before := s.Supervisor.Starts()
		if err = s.Engine.Restart(r.Context()); err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
			defer cancel()
			err = s.Supervisor.WaitStarted(ctx, before)
		}
	default:
		return reply.Because(http.StatusNotFound, lang.T("不支援這個動作"))
	}
	if err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) error {
	settings := config.DefaultSettings()
	if err := reply.Read(r, &settings); err != nil {
		return err
	}
	if err := s.Engine.SaveSettings(r.Context(), settings); err != nil {
		return err
	}
	s.reach.expire()
	return ok(w)
}

func (s *Server) reset(w http.ResponseWriter, r *http.Request) error {
	var b struct{ All bool }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	act := s.Engine.ResetSettings
	if b.All {
		act = s.Engine.ResetAll
	}
	if err := act(r.Context()); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) getCaddyfile(w http.ResponseWriter, _ *http.Request) error {
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, s.Engine.Render(c).Text)
	return nil
}

func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) error {
	h, err := s.Engine.Store.History()
	if err != nil {
		return err
	}
	for i, e := range h {
		h[i] = e.Said(s.speaks(r))
	}
	reply.JSON(w, http.StatusOK, h)
	return nil
}

// getEntry 是某一筆變更紀錄當時的設定，還原之前用來說明會變什麼。
func (s *Server) getEntry(w http.ResponseWriter, r *http.Request) error {
	c, err := s.Engine.Store.At(r.PathValue("id"))
	if err != nil {
		return err
	}
	c.Settings = c.Settings.Masked()
	reply.JSON(w, http.StatusOK, c)
	return nil
}

// testAlert 送一則測試通知，用畫面上正在填的內容。
func (s *Server) testAlert(w http.ResponseWriter, r *http.Request) error {
	var b struct{ To, URL string }
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	if b.To == "" || !slices.Contains(config.AlertPlaces, b.To) {
		return reply.Because(http.StatusBadRequest, lang.T("「{what}」不是可以選的值", b.To))
	}
	err := s.Engine.TestAlert(r.Context(), b.To, strings.TrimSpace(b.URL), s.speaks(r))
	var failure *alerts.Failure
	if errors.As(err, &failure) {
		return reply.Because(http.StatusBadGateway, lang.T("無法傳送通知：{why}", failure.Text))
	}
	if err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request) error {
	if err := s.Engine.Restore(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	s.reach.expire()
	return ok(w)
}

func (s *Server) export(w http.ResponseWriter, _ *http.Request) error {
	c, err := s.Engine.Store.Load()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="devdomain-%s.json"`, time.Now().Format("20060102-1504")))
	reply.JSON(w, http.StatusOK, c.Shared())
	return nil
}

func (s *Server) importConfig(w http.ResponseWriter, r *http.Request) error {
	c, err := config.Decode(r.Body)
	if err != nil {
		return reply.Because(http.StatusBadRequest, err)
	}
	load := s.Engine.Import
	if r.URL.Query().Has("add") { // 只加進沒有的
		load = s.Engine.Merge
	}
	got, err := load(r.Context(), c)
	if err != nil {
		return err
	}
	s.reach.expire()
	reply.JSON(w, http.StatusOK, got)
	return nil
}

// readForeign 看 nginx 或 Caddy 的設定檔裡有哪些網域。要加進來的話，再用 importConfig。
func (s *Server) readForeign(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}
	if err := reply.Read(r, &in); err != nil {
		return err
	}
	plan, err := s.Engine.ReadForeign(r.Context(), "", in.Name, in.Text)
	if err != nil {
		return reply.Because(http.StatusBadRequest, err)
	}
	reply.JSON(w, http.StatusOK, plan.Said(s.speaks(r)))
	return nil
}

func (s *Server) getRootCert(w http.ResponseWriter, _ *http.Request) error {
	b, err := s.Engine.RootCert()
	if err != nil {
		return reply.Because(http.StatusServiceUnavailable, err)
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="devdomain-root.crt"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
	return nil
}

func (s *Server) detectHost(w http.ResponseWriter, r *http.Request) error {
	if s.Detect == nil {
		return reply.Because(http.StatusNotImplemented, lang.T("目前環境不支援偵測"))
	}
	if err := s.Detect(r.Context()); err != nil {
		return err
	}
	s.reach.expire()
	return ok(w)
}

func (s *Server) clearNotice(w http.ResponseWriter, _ *http.Request) error {
	s.Supervisor.ClearNotice()
	s.update.clear()
	return ok(w)
}
