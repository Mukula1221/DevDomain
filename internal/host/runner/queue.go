package runner

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"devdomain/lang"
)

var errStopped = lang.T("已停止")

// NextTurn 是下一次啟動的編號。同一次一起啟動的用同一個，比較大的可以等比較小的。
func (r *Runner) NextTurn() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turn++
	return r.turn
}

// Queue 把 server 列在清單上，開好 log，還不執行。準備好之後用 Run。
func (r *Runner) Queue(s Spec, l Limits) (Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Job{}, errClosed
	}
	if slices.ContainsFunc(r.jobs, func(j *job) bool { return !j.Failed && j.same(s) }) {
		return Job{}, lang.T("已啟動")
	}
	if info, err := os.Stat(s.Folder); s.Folder != "" && (err != nil || !info.IsDir()) {
		return Job{}, lang.T("找不到資料夾{folder}", s.Folder)
	}
	log, run, err := r.logFor(s, l)
	if err != nil {
		return Job{}, lang.T("無法建立 log：{why}", err)
	}
	if before := len(r.jobs); r.forgetFailed(s) < before {
		r.letAhead(s.Turn)
	}
	j := &job{Job: Job{Spec: s, ID: rand.Text()[:10], Run: run, Began: time.Now(), Waiting: true}, limits: l, log: log, done: make(chan struct{})}
	r.jobs = append(r.jobs, j)
	return j.Job, nil
}

// logFor 開好這一次的 log，run 是它的名稱。不記 log 的是 nil。
func (r *Runner) logFor(s Spec, l Limits) (log *logFile, run string, err error) {
	if s.Log == "" {
		return nil, "", nil
	}
	copy := s.Copy
	if copy == "" {
		copy = "main"
	}
	log, err = create(s.Log, copy, l, func(path string) bool {
		return slices.ContainsFunc(r.jobs, func(j *job) bool { return !j.Failed && j.log != nil && j.log.path == path })
	})
	if err != nil {
		return nil, "", err
	}
	r.logs[log.path] = log
	return log, strings.TrimSuffix(filepath.Base(log.path), ".log"), nil
}

// letAhead 把還在排隊的移到這一次的後面，彼此的先後不變。
// 重試的編號比較大，不移的話，本來在等它的會以為不用等了。
func (r *Runner) letAhead(turn int) {
	moved := map[int]int{}
	var turns []int
	for _, j := range r.jobs {
		if j.Waiting && j.Turn != turn && !slices.Contains(turns, j.Turn) {
			turns = append(turns, j.Turn)
		}
	}
	slices.Sort(turns)
	for _, old := range turns {
		r.turn++
		moved[old] = r.turn
	}
	for _, j := range r.jobs {
		if to, ok := moved[j.Turn]; ok && j.Waiting {
			j.Turn = to
		}
	}
}

// queued 找出還在排隊的，已經停掉或執行了就是 nil。
func (r *Runner) queued(id string) *job {
	i := slices.IndexFunc(r.jobs, func(j *job) bool { return j.ID == id && j.Waiting && !j.Stopping })
	if i < 0 {
		return nil
	}
	return r.jobs[i]
}

// Run 執行排隊中的 server，不會等到它準備好。
func (r *Runner) Run(id, command string, env []string, port int) error {
	_, err := r.run(id, command, env, port)
	return err
}

func (r *Runner) run(id, command string, env []string, port int) (Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j := r.queued(id)
	if j == nil {
		return Job{}, errStopped
	}
	j.Command, j.Env, j.Port = command, env, port
	if err := j.log.note(lang.Sentences(r.speaks(), r.say(lang.T("在{folder}執行{command}", j.Folder, command)), j.Note)); err != nil {
		return Job{}, lang.T("無法寫入 log：{why}", err)
	}
	j.log.header = j.log.size
	cmd, out, err := r.spawn(j, j.Folder, command, env)
	if err != nil {
		return Job{}, err
	}
	j.Waiting, j.PID, j.Began = false, cmd.Process.Pid, time.Now()
	go r.watch(j, cmd, out)
	return j.Job, nil
}

// Do 在準備時執行一個指令，等到結束。印出來的內容寫進同一份 log。被停掉時回傳錯誤。
func (r *Runner) Do(id, folder, command string, env []string) (code int, err error) {
	r.mu.Lock()
	j := r.queued(id)
	if j == nil {
		r.mu.Unlock()
		return 0, errStopped
	}
	cmd, out, err := r.spawn(j, folder, command, env)
	r.mu.Unlock()
	if err != nil {
		return 0, err
	}
	j.collect(cmd, out)
	r.mu.Lock()
	j.hold = nil
	stopped, last := j.Stopping, j.last
	if stopped {
		r.remove(j)
	}
	r.mu.Unlock()
	if stopped {
		j.log.finish(last)
		r.changed()
		close(j.done)
		return 0, errStopped
	}
	return ExitCode(cmd.ProcessState), nil
}

// Note 在排隊中的 server 的 log 寫一行。
func (r *Runner) Note(id string, text *lang.Text) {
	r.mu.Lock()
	j := r.queued(id)
	line := r.say(text)
	r.mu.Unlock()
	if j != nil {
		j.log.note(line) // 寫不進去不影響啟動
	}
}

// GiveUp 把排隊中的改成失敗。why 是原因，沒有的話列出準備時最後印的幾行。
func (r *Runner) GiveUp(id string, code int, why error) {
	r.mu.Lock()
	j := r.queued(id)
	if j == nil {
		r.mu.Unlock()
		return
	}
	j.Waiting, j.Failed, j.Code, j.Why = false, true, code, why
	last := ""
	if why != nil {
		j.Lines, last = []string{why.Error()}, lang.Say(r.speaks(), why)
	} else {
		j.Lines, last = unstamped(j.log.tail(failureLines)), r.say(lang.T("已自行結束，結束代碼{code}", code))
	}
	r.mu.Unlock()
	j.log.finish(last)
	r.changed()
	close(j.done)
}

// Free 讓排隊中的不再等別人。
func (r *Runner) Free(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j := r.queued(id); j != nil {
		j.Group = ""
	}
}

var stamp = regexp.MustCompile(`^\[\d\d/\d\d \d\d:\d\d:\d\d\] `)

// unstamped 拿掉自己寫的那幾行前面的時間，顯示在畫面上用。
func unstamped(lines []string) []string {
	for i, line := range lines {
		lines[i] = stamp.ReplaceAllString(line, "")
	}
	return lines
}
