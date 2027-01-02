package api

import (
	"errors"
	"net/http"

	"devdomain/internal/engine"
	"devdomain/internal/reply"
	"devdomain/internal/storage"
)

// storages 是「設定」的「儲存空間」用的。
func (s *Server) storages(handle func(pattern string, h func(w http.ResponseWriter, r *http.Request) error)) {
	handle("GET /api/storage", s.getStorage)
	handle("GET /api/storage/{kind}", s.cut(false))
	handle("DELETE /api/storage/{kind}", s.cut(true))
}

func (s *Server) getStorage(w http.ResponseWriter, r *http.Request) error {
	captures := storage.Item{Kind: storage.Captures}
	captures.Bytes, captures.Oldest = s.Filter.Used()
	items, err := s.Engine.Storage(r.Context(), captures)
	if err != nil {
		return err
	}
	reply.JSON(w, http.StatusOK, items)
	return nil
}

// cut 清掉一種資料，before 空白是全部。really 是 false 時只算會清掉多少。
func (s *Server) cut(really bool) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		before, err := storage.ParseBefore(r.URL.Query().Get("before"))
		if err != nil {
			return reply.Because(http.StatusBadRequest, err)
		}
		var out storage.Cut
		if kind := r.PathValue("kind"); kind == storage.Captures {
			out, err = s.Filter.Cut(before, really)
		} else {
			out, err = s.Engine.CutStorage(r.Context(), kind, before, really)
		}
		if errors.Is(err, engine.ErrNoKind) {
			return reply.Because(http.StatusNotFound, err)
		}
		if err != nil {
			return err
		}
		reply.JSON(w, http.StatusOK, out)
		return nil
	}
}
