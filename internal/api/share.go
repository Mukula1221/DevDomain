package api

import (
	"errors"
	"net/http"

	"devdomain/internal/engine"
	"devdomain/internal/host/control"
	"devdomain/internal/reply"
)

// share 開始分享。看現在的、拿網址和停止，直接問電腦上的背景程式，不用經過這裡。
func (s *Server) share(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Of      []string
		For     string
		Address string
	}
	if err := reply.Read(r, &b); err != nil {
		return err
	}
	l, err := s.Engine.Share(r.Context(), b.Of, b.For, b.Address, s.speaks(r))
	switch {
	case errors.Is(err, engine.ErrNoShare):
		return reply.Because(http.StatusNotFound, err)
	case errors.Is(err, control.ErrDown):
		return s.edgeDown()
	case err != nil:
		if _, _, known := reply.Fail(err); known {
			return err
		}
		return reply.Because(http.StatusConflict, err)
	}
	reply.JSON(w, http.StatusOK, l)
	return nil
}
