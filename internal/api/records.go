package api

import (
	"errors"
	"net/http"

	"devdomain/internal/accesslog"
	"devdomain/internal/caddy/supervisor"
	"devdomain/internal/engine"
	"devdomain/internal/reply"
	"devdomain/internal/stats"
)

// records 是「記錄」頁和 Prometheus 用的。
func (s *Server) records(handle func(pattern string, h func(w http.ResponseWriter, r *http.Request) error)) {
	handle("GET /api/logs", s.getLogs)
	handle("GET /api/logs/export", s.exportLogs)
	handle("DELETE /api/logs", s.clearLogs)
	handle("GET /api/messages", s.getMessages)
	handle("GET /api/messages/export", s.exportMessages)
	handle("DELETE /api/messages", s.clearMessages)
	handle("GET /api/stats", s.getStats)
	handle("GET /api/stats/export", s.exportStats)
	handle("DELETE /api/stats", s.clearStats)
	handle("GET /api/events", s.getEvents)
	handle("GET /api/events/export", s.exportEvents)
	handle("DELETE /api/events", s.clearEvents)
	handle("GET /metrics", s.metrics)
}

// clearLogs 之前先把還沒算到的加進統計，清掉就讀不到了。記下的內容跟連線列在同一張表，一起清掉。
func (s *Server) clearLogs(w http.ResponseWriter, _ *http.Request) error {
	if err := errors.Join(s.Engine.Stats.Read(), accesslog.Clear(s.Engine.AccessLog())); err != nil {
		return err
	}
	s.Filter.Clear(nil)
	return ok(w)
}

func (s *Server) clearMessages(w http.ResponseWriter, _ *http.Request) error {
	if err := accesslog.Clear(s.Engine.RuntimeLog()); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) getStats(w http.ResponseWriter, r *http.Request) error {
	window, err := spanOf(r)
	if err != nil {
		return err
	}
	report, err := s.Engine.Stats.Report(window, r.URL.Query()["host"])
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, report)
	return nil
}

func (s *Server) clearStats(w http.ResponseWriter, _ *http.Request) error {
	if err := s.Engine.Stats.Clear(); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) getEvents(w http.ResponseWriter, r *http.Request) error {
	at, _ := engine.ParseEventCursor(r.URL.Query().Get("after")) // 沒寫或看不懂就從最近的開始
	entries, next, err := s.Engine.EventsAfter(r.Context(), at, logLimit(r), s.speaks(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, map[string]any{"entries": entries, "next": next.String()})
	return nil
}

func (s *Server) clearEvents(w http.ResponseWriter, r *http.Request) error {
	if err := s.Engine.ClearEvents(r.Context()); err != nil {
		return err
	}
	return ok(w)
}

func (s *Server) metrics(w http.ResponseWriter, _ *http.Request) error {
	_, version := s.Engine.Caddy.Versions.Active()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	return s.Engine.Stats.Metrics(w, stats.Info{Version: s.Version, Caddy: version, Up: s.Supervisor.Status().State == supervisor.Running})
}
