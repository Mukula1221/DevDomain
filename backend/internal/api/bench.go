package api

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"devdomain/internal/bench"
	"devdomain/internal/engine"
	"devdomain/internal/reply"
	"devdomain/lang"
)

// benchJob 是網頁開始量的那一次。要一段時間，所以放背景做，畫面自己來問進度。
type benchJob struct {
	mu   sync.Mutex
	now  *engine.Bench // 沒有在量是 nil
	stop context.CancelFunc
	why  error // 上一次量完存不起來
}

type benchView struct {
	Running *benchNow      `json:"running"`
	Runs    []bench.Result `json:"runs"`  // 新的在前面
	Error   string         `json:"error"` // 上一次量完存不起來
}

type benchNow struct {
	bench.Plan
	Target   string         `json:"target"`
	Progress bench.Progress `json:"progress"`
}

func (s *Server) getBench(w http.ResponseWriter, r *http.Request) error {
	runs, err := s.Engine.Benches()
	if err != nil {
		return err
	}
	view := benchView{Runs: runs}
	s.bench.mu.Lock()
	defer s.bench.mu.Unlock()
	if b := s.bench.now; b != nil {
		view.Running = &benchNow{Plan: b.Plan, Target: b.Target, Progress: b.Live.Progress()}
	}
	if s.bench.why != nil {
		view.Error = lang.Say(s.speaks(r), s.bench.why)
	}
	reply.JSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) startBench(w http.ResponseWriter, r *http.Request) error {
	var in engine.BenchInput
	if err := reply.Read(r, &in); err != nil {
		return err
	}
	b, err := s.Engine.PrepareBench(r.Context(), in)
	var why *lang.Text
	if errors.As(err, &why) { // 現在不能量，不是程式出錯
		return reply.Because(http.StatusConflict, why)
	}
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(context.WithoutCancel(r.Context())) // 關掉網頁也要量完
	s.bench.mu.Lock()
	defer s.bench.mu.Unlock()
	s.bench.now, s.bench.stop, s.bench.why = b, stop, nil
	go func() {
		defer stop()
		_, err := b.Do(ctx)
		s.bench.mu.Lock()
		defer s.bench.mu.Unlock()
		if s.bench.now == b { // 別人可能已經開始量下一次了
			s.bench.now, s.bench.why = nil, err
		}
	}()
	return ok(w)
}

func (s *Server) stopBench(w http.ResponseWriter, _ *http.Request) error {
	s.bench.mu.Lock()
	defer s.bench.mu.Unlock()
	if s.bench.now != nil {
		s.bench.stop()
	}
	return ok(w)
}

func (s *Server) removeBench(w http.ResponseWriter, r *http.Request) error {
	err := s.Engine.RemoveBench(r.PathValue("id"))
	var why *lang.Text
	if errors.As(err, &why) {
		return reply.Because(http.StatusNotFound, why)
	}
	if err != nil {
		return err
	}
	return ok(w)
}
