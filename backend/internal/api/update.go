package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"devdomain/internal/reply"
	"devdomain/lang"
)

// 更新的步驟。
const (
	stepDownload = "downloading"
	stepSwitch   = "switching"
	stepDone     = "done"
	stepFailed   = "failed"
)

type updateState struct {
	Version string `json:"version"`
	Step    string `json:"step"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Error   string `json:"error"`

	why error // Error 的原文，換語言用
}

func (st *updateState) said(c lang.Code) *updateState {
	if st != nil && st.why != nil {
		st.Error = lang.Say(c, st.why)
	}
	return st
}

// updateJob 記錄正在進行的更新。下載要一段時間，所以放背景做，畫面自己來問進度。
type updateJob struct {
	mu    sync.Mutex
	state *updateState
}

func (j *updateJob) get() *updateState {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state == nil {
		return nil
	}
	copied := *j.state
	return &copied
}

func (st *updateState) running() bool {
	return st != nil && (st.Step == stepDownload || st.Step == stepSwitch)
}

// start 開始一次更新。已經有一個在跑時回傳 false，連點兩下才不會跑兩次。
func (j *updateJob) start(version string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state.running() {
		return false
	}
	j.state = &updateState{Version: version, Step: stepDownload}
	return true
}

func (j *updateJob) set(edit func(*updateState)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	edit(j.state)
}

func (j *updateJob) clear() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.state.running() {
		j.state = nil
	}
}

func (s *Server) updateAction(w http.ResponseWriter, r *http.Request) error {
	switch r.PathValue("action") {
	case "check":
		status, err := s.Engine.Caddy.Versions.Check(r.Context())
		if err != nil {
			return reply.Because(http.StatusBadGateway, err)
		}
		reply.JSON(w, http.StatusOK, status.Said(s.speaks(r)))
		return nil
	case "skip":
		var b struct{ Version string }
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		if err := s.Engine.Caddy.Versions.Skip(b.Version); err != nil {
			return err
		}
		return ok(w)
	case "apply":
		var b struct{ Version string }
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		return s.startUpdate(w, r, b.Version)
	default:
		return reply.Because(http.StatusNotFound, lang.T("不支援這個動作"))
	}
}

// releaseAction 是 DevDomain 自己的新版。下載和換上由電腦上的背景程式做，網頁直接請它（/api/host/update）。
func (s *Server) releaseAction(w http.ResponseWriter, r *http.Request) error {
	switch r.PathValue("action") {
	case "check":
		status, err := s.Engine.Release.Check(r.Context())
		if err != nil {
			return reply.Because(http.StatusBadGateway, err)
		}
		reply.JSON(w, http.StatusOK, status.Said(s.speaks(r)))
		return nil
	case "skip":
		var b struct{ Version string }
		if err := reply.Read(r, &b); err != nil {
			return err
		}
		if err := s.Engine.Release.Skip(b.Version); err != nil {
			return err
		}
		return ok(w)
	}
	return reply.Because(http.StatusNotFound, lang.T("不支援這個動作"))
}

func (s *Server) startUpdate(w http.ResponseWriter, r *http.Request, version string) error {
	status := s.Engine.Caddy.Versions.Status()
	if version != status.Latest && version != status.Previous {
		return reply.Because(http.StatusBadRequest, lang.T("只能切換到最新版或上一版"))
	}
	if !s.update.start(version) {
		return reply.Because(http.StatusConflict, lang.T("正在更新，請等待完成"))
	}
	s.Supervisor.ClearNotice()
	go func() {
		// 使用者關掉分頁也要把更新做完，所以不跟著請求結束。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Minute)
		defer cancel()
		err := s.runUpdate(ctx, version)
		s.update.set(func(st *updateState) {
			st.Step = stepDone
			if err != nil {
				st.Step, st.Error, st.why = stepFailed, err.Error(), err
			}
		})
	}()
	reply.JSON(w, http.StatusAccepted, s.update.get())
	return nil
}

func (s *Server) runUpdate(ctx context.Context, version string) error {
	before := s.Supervisor.Starts()
	err := s.Engine.Update(ctx, version, func(done, total int64) {
		s.update.set(func(st *updateState) {
			st.Done, st.Total = done, total
			if total > 0 && done >= total {
				st.Step = stepSwitch
			}
		})
	})
	if err != nil {
		return err
	}
	s.update.set(func(st *updateState) { st.Step = stepSwitch })
	wait, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := s.Supervisor.WaitStarted(wait, before); err != nil {
		return err
	}
	if _, now := s.Engine.Caddy.Versions.Active(); now != version {
		if why := s.Supervisor.Status().Reverted(); why != nil {
			s.Supervisor.ClearNotice() // 同一件事只在更新結果說一次
			return why
		}
		return lang.T("Caddy {version}無法啟動，已還原到{now}", version, now)
	}
	return nil
}
