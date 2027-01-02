package host

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"devdomain/internal/host/prepare"
	"devdomain/internal/host/project"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/lang"
)

// locks 一個名稱一把鎖。
type locks struct {
	mu  sync.Mutex
	all map[string]*sync.Mutex
}

// lock 拿到某個名稱的鎖。被別人拿著時先呼叫 busy 再等。
func (l *locks) lock(name string, busy func()) (unlock func()) {
	l.mu.Lock()
	if l.all == nil {
		l.all = map[string]*sync.Mutex{}
	}
	one := l.all[name]
	if one == nil {
		one = &sync.Mutex{}
		l.all[name] = one
	}
	l.mu.Unlock()
	if !one.TryLock() {
		busy()
		one.Lock()
	}
	return one.Unlock
}

// todo 是啟動前要先做什麼。
type todo struct{ files, packages bool }

func (t todo) any() bool { return t.files || t.packages }

// lacks 是啟動前要先做什麼：從主資料夾複製檔案、安裝套件。
func (a *agent) lacks(s registry.Start) (t todo) {
	if s.Root != s.Main {
		_, err := os.Stat(filepath.Join(s.Main, prepare.IncludeFile))
		t.files = len(s.Files) > 0 || err == nil
	}
	t.packages = a.installs(s)
	return t
}

// installs 是要不要先安裝套件。上次裝到一半的，node_modules 在也要重新安裝。
func (a *agent) installs(s registry.Start) bool {
	_, where, ok := project.Installer(s.Folder, s.Root)
	return ok && s.Install && (project.NotInstalled(s.Folder, s.Root, s.Command) != nil || a.memory.halfway(where))
}

// makeReady 在排隊時準備好，不用等前一步。準備好之後才輪得到。
func (a *agent) makeReady(id string, q *queued, t todo) {
	if t.files && !a.bring(id, q.start) {
		return
	}
	if t.packages && !a.install(id, q) {
		return
	}
	a.mu.Lock()
	q.busy = false
	a.mu.Unlock()
	a.proceed()
}

// shownFiles 是 log 裡最多列出幾個檔名。
const shownFiles = 10

// bring 從主資料夾複製檔案。回傳能不能繼續。
func (a *agent) bring(id string, s registry.Start) bool {
	defer a.preparing.lock(s.Root, func() {})() // 同一個分支的伺服器一起啟動時，只要複製一次
	env, err := runner.Environment()
	var files []string
	if err == nil {
		files, err = prepare.Files(a.ctx, env, s.Main, s.Root, s.Files)
	}
	if errors.Is(err, prepare.ErrNoGit) { // 以前沒有 git 也開得起來，不能因為專案裡有 .worktreeinclude 就開不了
		a.runner.Note(id, lang.T("找不到 git，未從主資料夾複製檔案"))
		return true
	}
	if err == nil && len(files) > 0 {
		err = prepare.Copy(s.Main, s.Root, files, a.registry.CopySize())
	}
	switch {
	case err != nil:
		a.runner.GiveUp(id, 0, err)
	case len(files) > shownFiles:
		a.runner.Note(id, lang.T("從主資料夾複製{n}個檔案", len(files)))
	case len(files) > 0:
		a.runner.Note(id, lang.T("從主資料夾複製：{files}", lang.Join(files)))
	}
	return err == nil
}

// install 安裝套件。回傳能不能繼續。
func (a *agent) install(id string, q *queued) bool {
	command, where, _ := project.Installer(q.start.Folder, q.start.Root)
	defer a.preparing.lock(where, func() { a.runner.Note(id, lang.T("等待其他伺服器安裝套件")) })()
	if !a.installs(q.start) { // 等的時候別人裝好了
		return true
	}
	a.memory.installing(where, true)
	a.runner.Note(id, lang.T("安裝套件：{command}", command))
	code, err := a.runner.Do(id, where, command, q.env)
	if err != nil || code != 0 { // 被停掉的話已經不在清單上，GiveUp 什麼都不會做
		a.runner.GiveUp(id, code, err)
		return false
	}
	a.memory.installing(where, false)
	return true
}

// ignored 列出主資料夾裡 git 沒有收的檔案，給使用者挑。
func (a *agent) ignored(r *http.Request) (any, error) {
	folder, err := a.registry.Folder(r.URL.Query().Get("project"), "")
	if err != nil {
		return nil, refused(err)
	}
	env, err := runner.Environment()
	if err != nil {
		return nil, err
	}
	files, err := prepare.Ignored(r.Context(), env, folder)
	if err != nil {
		return nil, refused(err)
	}
	return map[string][]string{"files": append([]string{}, files...)}, nil
}
