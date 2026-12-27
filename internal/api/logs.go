package api

import (
	"errors"
	"net/http"
	"strconv"

	"devdomain/internal/accesslog"
	"devdomain/internal/reply"
)

func logLimit(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n < 1 || n > 2000 {
		return 500
	}
	return n
}

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) error {
	entries, next, err := accesslog.Requests(s.Engine.AccessLog(), r.URL.Query().Get("after"), logLimit(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, map[string]any{"entries": entries, "next": next})
	return nil
}

func (s *Server) getMessages(w http.ResponseWriter, r *http.Request) error {
	entries, next, err := accesslog.Messages(s.Engine.RuntimeLog(), r.URL.Query().Get("after"), logLimit(r))
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, map[string]any{"entries": entries, "next": next})
	return nil
}

func (s *Server) clearLogs(w http.ResponseWriter, _ *http.Request) error {
	if err := errors.Join(accesslog.Clear(s.Engine.AccessLog()), accesslog.Clear(s.Engine.RuntimeLog())); err != nil {
		return err
	}
	return ok(w)
}
