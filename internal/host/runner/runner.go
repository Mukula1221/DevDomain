// Package runner 啟動開發 server、看著它們，並記下印出來的內容。
package runner

import (
	"crypto/rand"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/host/scan"
	"devdomain/lang"
)

// Spec 是要啟動什麼。
type Spec struct {
	Project, Copy, Server string
	Folder                string // 在哪個資料夾執行
	Command               string
	Env                   []string // 另外加的環境變數
	Port                  int      // 給它用的 port
	Log                   string   // log 放在哪個資料夾
	Note                  string   // 加在 log 第一行後面，例如用了哪個版本、是誰啟動的
}

func (s Spec) same(x Spec) bool {
	return s.Project == x.Project && s.Copy == x.Copy && s.Server == x.Server
}

// Limits 是使用者在設定裡改得到的數值。
type Limits struct {
	Wait time.Duration // 停止時最多等多久
	Runs int           // log 保留幾次
	Size int64         // 每次最多幾個 byte
}

// Job 是一次啟動。失敗的會留著，直到再啟動一次或使用者關掉。
type Job struct {
	Spec
	ID       string
	Run      string // log 是哪一次
	PID      int    // 包在 server 外面的 hold，server 在它底下
	Began    time.Time
	Stopping bool
	Failed   bool
	Ready    bool // 曾經打得開
	Code     int  // 結束代碼
	Lines    []string
	Why      error // 還沒開始就知道會失敗的原因
}

type job struct {
	Job
	wait time.Duration
	hold io.Closer // hold 的標準輸入，關掉就會停
	log  *logFile
	last string // 停止時 log 的最後一行
	done chan struct{}
}

type Runner struct {
	// Lang 是 log 裡自己寫的那幾行要用的語言。沒有給就是原文
	Lang func() lang.Code

	changed func()

	mu     sync.Mutex
	jobs   []*job
	logs   map[string]*logFile // 這次開起來之後寫過的，讀到一半的人才接得下去
	closed bool
}

// New 的 changed 會在 server 自己結束時呼叫。
func New(changed func()) *Runner { return &Runner{changed: changed, logs: map[string]*logFile{}} }

func (r *Runner) speaks() lang.Code {
	if r.Lang == nil {
		return lang.Source
	}
	return r.Lang()
}

func (r *Runner) say(text *lang.Text) string { return text.In(r.speaks()) }

var errClosed = lang.T("DevDomain 正在關閉")

const failureLines = 8

// Start 啟動一個 server，不會等到它準備好。
func (r *Runner) Start(s Spec, l Limits) (Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Job{}, errClosed
	}
	if slices.ContainsFunc(r.jobs, func(j *job) bool { return !j.Failed && j.same(s) }) {
		return Job{}, lang.T("已經啟動了")
	}
	if info, err := os.Stat(s.Folder); err != nil || !info.IsDir() {
		return Job{}, lang.T("找不到資料夾{folder}", s.Folder)
	}
	env, err := Environment()
	if err != nil {
		return Job{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return Job{}, err
	}
	copy := s.Copy
	if copy == "" {
		copy = "main"
	}
	log, err := create(s.Log, copy, l, func(path string) bool {
		return slices.ContainsFunc(r.jobs, func(j *job) bool { return !j.Failed && j.log.path == path })
	})
	if err != nil {
		return Job{}, lang.T("log 開不起來：{why}", err)
	}
	started := false
	defer func() {
		if !started {
			log.finish("")
		}
	}()
	if err := log.note(lang.Sentences(r.speaks(), r.say(lang.T("在{folder}執行{command}", s.Folder, s.Command)), s.Note)); err != nil {
		return Job{}, lang.T("log 寫不進去：{why}", err)
	}
	log.header = log.size

	cmd := exec.Command(exe, "hold", l.Wait.String(), s.Command)
	cmd.Dir, cmd.Env = s.Folder, append(env, s.Env...)
	Hide(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Job{}, err
	}
	out, in, err := os.Pipe()
	if err != nil {
		return Job{}, err
	}
	cmd.Stdout, cmd.Stderr = in, in
	err = cmd.Start()
	in.Close()
	if err != nil {
		out.Close()
		return Job{}, lang.T("開不起來：{why}", err)
	}
	started = true
	run := strings.TrimSuffix(filepath.Base(log.path), ".log")
	j := &job{Job: Job{Spec: s, ID: rand.Text()[:10], Run: run, PID: cmd.Process.Pid, Began: time.Now()}, wait: l.Wait, hold: stdin, log: log, done: make(chan struct{})}
	r.forgetFailed(s)
	r.jobs = append(r.jobs, j)
	r.logs[log.path] = log
	go r.watch(j, cmd, out)
	return j.Job, nil
}

// watch 記下印出來的內容，等到 server 結束。
func (r *Runner) watch(j *job, cmd *exec.Cmd, out *os.File) {
	copied := make(chan struct{})
	go func() {
		io.Copy(j.log, out)
		io.Copy(io.Discard, out) // 寫不進檔案時也要繼續讀，不然 server 會卡住
		close(copied)
	}()
	cmd.Wait() // 結束代碼不是 0 也會回傳錯誤，下面看代碼就好
	select {
	case <-copied:
	case <-time.After(time.Second): // 有些工具會留下背景程式，它們沒關掉輸出就等不到結尾
	}
	out.Close()

	r.mu.Lock()
	last := j.last
	if j.Stopping {
		r.jobs = slices.DeleteFunc(r.jobs, func(x *job) bool { return x == j })
	} else {
		j.Failed, j.Code, j.Lines = true, ExitCode(cmd.ProcessState), j.log.tail(failureLines)
		last = r.say(lang.T("自己結束了，結束代碼{code}", j.Code))
	}
	r.mu.Unlock()
	j.log.finish(last) // 少了最後一行不影響使用
	r.changed()        // 要在 done 之前。Stop 回來的時候，別人看到的狀態才會是新的
	close(j.done)
}

// Print 把別的地方來的內容寫進某個 server 的 log，跟它自己印的放在一起。沒有在跑就不寫。
func (r *Runner) Print(project, copy, server, text string) {
	r.mu.Lock()
	i := slices.IndexFunc(r.jobs, func(j *job) bool { return !j.Failed && j.same(Spec{Project: project, Copy: copy, Server: server}) })
	var log *logFile
	if i >= 0 {
		log = r.jobs[i].log
	}
	r.mu.Unlock()
	if log != nil {
		log.print(text)
	}
}

func (r *Runner) forgetFailed(s Spec) {
	r.jobs = slices.DeleteFunc(r.jobs, func(j *job) bool { return j.Failed && j.same(s) })
}

// Fail 記下一次還沒開始就知道會失敗的啟動。
func (r *Runner) Fail(s Spec, why error) Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forgetFailed(s)
	j := &job{Job: Job{Spec: s, ID: rand.Text()[:10], Failed: true, Lines: []string{why.Error()}, Why: why}}
	r.jobs = append(r.jobs, j)
	return j.Job
}

// Stop 停掉這幾個 server，等到都結束才回來。
func (r *Runner) Stop(ids ...string) { r.StopWith(lang.T("已停止"), ids...) }

// StopWith 指定 log 的最後一行要寫什麼，例如是誰停的。
func (r *Runner) StopWith(why *lang.Text, ids ...string) {
	last := r.say(why)
	r.mu.Lock()
	var stopping []*job
	for _, j := range r.jobs {
		if slices.Contains(ids, j.ID) && !j.Failed {
			stopping = append(stopping, j)
			if !j.Stopping {
				j.Stopping, j.last = true, last
				j.hold.Close()
			}
		}
	}
	r.mu.Unlock()
	if len(stopping) > 0 {
		r.changed()
	}
	for _, j := range stopping {
		select {
		case <-j.done:
		case <-time.After(j.wait + 5*time.Second): // hold 自己會處理時間到的情況，這裡是怕連它都卡住
			scan.Kill(j.PID)
			<-j.done
		}
	}
}

// Ready 記下 server 已經打得開。之後才結束的話，要說是自己停掉，不是啟動失敗。first 是剛剛才打得開。
func (r *Runner) Ready(id string) (j Job, first bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.jobs {
		if x.ID == id {
			first, x.Ready = !x.Ready, true
			return x.Job, first
		}
	}
	return Job{}, false
}

// Clear 關掉失敗的說明。
func (r *Runner) Clear(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jobs = slices.DeleteFunc(r.jobs, func(j *job) bool { return j.ID == id && j.Failed })
}

func (r *Runner) Jobs() []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Job, len(r.jobs))
	for i, j := range r.jobs {
		out[i] = j.Job
	}
	return out
}

// Latest 是還在啟動的 server 印出來的最新一行，用專案、哪一份、哪個 server 找。等的人才看得到有沒有在動。
func (r *Runner) Latest() map[[3]string]string {
	r.mu.Lock()
	var starting []*job
	for _, j := range r.jobs {
		if !j.Ready && !j.Failed && !j.Stopping {
			starting = append(starting, j)
		}
	}
	r.mu.Unlock()
	out := map[[3]string]string{}
	for _, j := range starting {
		if last := j.log.tail(1); len(last) > 0 {
			out[[3]string{j.Project, j.Copy, j.Server}] = last[0]
		}
	}
	return out
}

// Read 讀某一次的 log。after 是上次讀到哪裡，0 代表從最後一段開始。
func (r *Runner) Read(folder, run string, after int64, limit int) (Chunk, error) {
	if !slices.ContainsFunc(Runs(folder), func(x Run) bool { return x.ID == run }) {
		return Chunk{}, lang.T("找不到這次的 log，可能已經清掉了")
	}
	path := filepath.Join(folder, run+".log")
	r.mu.Lock()
	log := r.logs[path]
	r.mu.Unlock()
	if log == nil { // 上次開著的時候留下來的
		info, err := os.Stat(path)
		if err != nil {
			return Chunk{}, err
		}
		log = &logFile{path: path, size: info.Size()}
	}
	return log.read(after, limit), nil
}

// Close 停掉全部的 server。之後不能再啟動。
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	var ids []string
	for _, j := range r.jobs {
		ids = append(ids, j.ID)
	}
	r.mu.Unlock()
	r.Stop(ids...)
}
