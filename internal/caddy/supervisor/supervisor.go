// Package supervisor 在有介面的版本裡看守 Caddy：負責啟動，意外結束就重開。
package supervisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"devdomain/internal/caddy"
	"devdomain/internal/events"
	"devdomain/internal/lowport"
	"devdomain/lang"
)

// Caddy 目前的狀態。
const (
	Preparing  = "preparing"  // 第一次啟動，正在準備 Caddy
	Starting   = "starting"   // 正在啟動
	Running    = "running"    // 正常
	Restarting = "restarting" // 意外結束，等一下會重開
)

type Status struct {
	State   string `json:"state"`
	Message string `json:"message"` // 起不來的原因
	Notice  string `json:"notice"`  // 換版本失敗、已經退回時的說明
	Done    int64  `json:"done"`    // 下載了多少 bytes
	Total   int64  `json:"total"`

	message, notice error // 上面兩個的原文，換語言用
}

// Said 是換成某一種語言的。
func (s Status) Said(c lang.Code) Status {
	s.Message, s.Notice = lang.Say(c, s.message), lang.Say(c, s.notice)
	return s
}

// Reverted 是換版本失敗、已經退回時的說明。沒有是 nil。
func (s Status) Reverted() error { return s.notice }

type Supervisor struct {
	// Note 在 Caddy 啟動、停掉、換版本時呼叫。沒有給就不記
	Note func(ctx context.Context, e events.Event)

	server        *caddy.Server
	prepare       func() error // 啟動之前先寫好設定檔
	log           io.Writer
	healthTimeout time.Duration
	firstRetry    time.Duration
	maxRetry      time.Duration

	mu     sync.Mutex
	status Status
	starts int // 成功啟動過幾次，用來分辨是不是重新啟動完成了

	told map[string]bool // 還沒好之前記過的失敗原因。會一直重試，同樣的原因只記一次
}

func New(server *caddy.Server, prepare func() error, log io.Writer) *Supervisor {
	return &Supervisor{
		server: server, prepare: prepare, log: log,
		healthTimeout: 20 * time.Second, firstRetry: time.Second, maxRetry: 30 * time.Second,
		status: Status{State: Preparing}, told: map[string]bool{},
	}
}

func (s *Supervisor) note(ctx context.Context, e events.Event) {
	if s.Note != nil {
		s.Note(ctx, e)
	}
}

func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Supervisor) set(edit func(*Status)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit(&s.status)
}

// Progress 更新下載進度，給畫面顯示。
func (s *Supervisor) Progress(done, total int64) {
	s.set(func(st *Status) { st.Done, st.Total = done, total })
}

// ClearNotice 在使用者看過說明、或開始另一次更新時呼叫。
func (s *Supervisor) ClearNotice() { s.set(func(st *Status) { st.Notice, st.notice = "", nil }) }

// Run 會一直執行到 ctx 結束。結束前會先讓 Caddy 正常關閉。
func (s *Supervisor) Run(ctx context.Context) {
	wait := s.firstRetry
	for ctx.Err() == nil {
		err := s.server.Versions.EnsureFirst(ctx, s.Progress)
		if err == nil {
			break
		}
		s.fail(ctx, err, &wait)
	}
	wait = s.firstRetry
	for ctx.Err() == nil {
		s.set(func(st *Status) { st.State = Starting })
		if err := s.prepare(); err != nil {
			s.fail(ctx, err, &wait)
			continue
		}
		began, before := time.Now(), s.Starts()
		_, launched := s.server.Versions.Active()
		err := s.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		// 更新時會先關掉舊版，那時新版還沒試過，不能算失敗。
		if _, active := s.server.Versions.Active(); s.server.Versions.OnTrial() && launched == active {
			s.revert(err)
			continue
		}
		if err == nil { // 使用者按了重新啟動
			wait = s.firstRetry
			continue
		}
		if time.Since(began) > time.Minute {
			wait = s.firstRetry
		}
		if s.Starts() > before {
			s.note(ctx, events.Event{Kind: events.Crashed, Bad: true, Say: lang.T("Caddy 自己停掉了：{why}", err)})
			s.told[err.Error()] = true
		}
		s.fail(ctx, err, &wait)
	}
}

func (s *Supervisor) print(source string, args ...any) {
	fmt.Fprintln(s.log, lang.T(source, args...).In(lang.Console()))
}

func (s *Supervisor) fail(ctx context.Context, why error, wait *time.Duration) {
	s.print("Caddy 起不來，{time}後再試：{why}", *wait, why)
	if !s.told[why.Error()] {
		s.told[why.Error()] = true
		s.note(ctx, events.Event{Kind: events.Failed, Bad: true, Say: lang.T("Caddy 起不來：{why}", why)})
	}
	s.set(func(st *Status) { st.State, st.Message, st.message = Restarting, why.Error(), why })
	select {
	case <-ctx.Done():
	case <-time.After(*wait):
	}
	*wait = min(*wait*2, s.maxRetry)
}

func (s *Supervisor) revert(cause error) {
	_, bad := s.server.Versions.Active()
	if err := s.server.Versions.Revert(); err != nil {
		cause = errors.Join(cause, err)
	}
	_, good := s.server.Versions.Active()
	notice := lang.T("Caddy {bad}起不來，已經換回{good}", bad, good)
	if cause != nil {
		notice = lang.T("{what}。原因：{why}", notice, cause)
	}
	s.print("{what}", notice)
	s.note(context.Background(), events.Event{Kind: events.Failed, Bad: true, Say: notice})
	s.set(func(st *Status) { st.Notice, st.notice = notice.Error(), notice })
}

// runOnce 啟動一次 Caddy 並等到結束。正常結束回傳 nil。
func (s *Supervisor) runOnce(ctx context.Context) error {
	_, version := s.server.Versions.Active()
	bin, args, env := s.server.Command()
	cmd := exec.Command(bin, args...)
	cmd.Env, cmd.SysProcAttr = env, &syscall.SysProcAttr{}
	lowport.Give(cmd.SysProcAttr)
	recent := &tail{limit: 16 << 10}
	cmd.Stderr = io.MultiWriter(s.log, recent)
	if err := cmd.Start(); err != nil {
		return lang.T("Caddy {version}不能執行：{why}", version, err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	stop := func() {
		cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(8 * time.Second): // container 停止時最多只等 10 秒
			cmd.Process.Kill()
			<-exited
		}
	}
	why := func(err error) error {
		if err == nil {
			return nil
		}
		if reason := caddy.Reason(recent.String()); reason != nil {
			return reason
		}
		return lang.T("Caddy 意外結束（{why}）", err)
	}

	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(s.healthTimeout)
	for healthy := false; !healthy; {
		select {
		case err := <-exited:
			return why(errors.Join(err, errIfNil(err)))
		case <-ctx.Done():
			stop()
			return nil
		case <-deadline:
			stop()
			return lang.T("等了{time}還沒啟動完成", s.healthTimeout)
		case <-tick.C:
			healthy = s.server.Running(ctx)
		}
	}
	if s.server.Versions.OnTrial() {
		if err := s.server.Versions.Confirm(); err != nil {
			s.print("清理舊版 Caddy 時出錯：{why}", err)
		}
	}
	s.mu.Lock()
	s.status.State, s.status.Message, s.status.message, s.status.Done, s.status.Total = Running, "", nil, 0, 0
	s.starts++
	s.mu.Unlock()
	s.told = map[string]bool{}
	s.print("Caddy {version}已經啟動", version)
	s.note(ctx, events.Event{Kind: events.Caddy, Say: lang.T("Caddy {version}已經啟動", version)})

	select {
	case err := <-exited:
		return why(err)
	case <-ctx.Done():
		stop()
		return nil
	}
}

// errIfNil 把「還沒啟動完成就正常結束」也當成失敗，不然會無限重開。
func errIfNil(err error) error {
	if err == nil {
		return lang.T("還沒啟動完成就結束了")
	}
	return nil
}

// Starts 是到目前為止成功啟動過幾次。
func (s *Supervisor) Starts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.starts
}

// WaitRunning 等到 Caddy 正常運作、而且新版已經確認或退回。
func (s *Supervisor) WaitRunning(ctx context.Context) error { return s.WaitStarted(ctx, 0) }

// WaitStarted 跟 WaitRunning 一樣，但是要比 since 之後多啟動過一次。
// 叫 Caddy 停止之後，舊的還會撐一下才結束，只看「有沒有在跑」會把舊的當成新的。
func (s *Supervisor) WaitStarted(ctx context.Context, since int) error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if s.Starts() > since && s.Status().State == Running && !s.server.Versions.OnTrial() && s.server.Running(ctx) {
			return nil
		}
		select {
		case <-ctx.Done():
			return lang.T("等太久了，Caddy 還沒啟動完成")
		case <-tick.C:
		}
	}
}

// tail 只留最後一段輸出，用來找出結束的原因。
type tail struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if extra := t.buf.Len() - t.limit; extra > 0 {
		t.buf.Next(extra)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}
