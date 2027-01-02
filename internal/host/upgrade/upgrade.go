// Package upgrade 讓 DevDomain 更新自己。
//
// 下載和核對由 devdomain-host 做。換檔案和重新啟動要由另外一個程式做，因為 devdomain-host 自己也會被換掉：
// 把自己複製一份再執行（Finish）。新版起不來的話，那個程式會把檔案和 container 都換回原本的版本。
package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/view"
	"devdomain/internal/release"
	"devdomain/internal/semver"
	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// 更新的步驟。
const (
	Downloading = "downloading" // 下載新版的檔案
	Pulling     = "pulling"     // 下載建好的 image
	Switching   = "switching"   // 換檔案、重新啟動
	Done        = "done"
	Failed      = "failed"
)

// 不能自己更新的原因。
const (
	FromSource = "source" // 用 git 管理的，或自己編的
	Locked     = "locked" // 資料夾不能寫
)

const (
	folder     = "update"
	jobFile    = "job.json"
	resultFile = "result.json"
	logName    = "update.log"
	fetchLimit = 30 * time.Minute
)

// Running 是更新之前從 DevDomain 啟動的 server，更新完要再開起來。
type Running struct {
	Project string   `json:"project"`
	Copy    string   `json:"copy"`
	Servers []string `json:"servers"`
}

// Upgrader 在 devdomain-host 裡跑，負責下載和告訴使用者做到哪裡。
type Upgrader struct {
	ctx     context.Context
	o       control.Options
	source  release.Source
	running func() []Running
	say     func(*lang.Text) // 寫進 log
	spawn   func(*exec.Cmd) error
	changed func(view.Upgrade) // 換上新版之後有結果了

	mu    sync.Mutex
	state view.Upgrade
	busy  bool
}

// New 的 running 是現在有哪些從 DevDomain 啟動的 server，spawn 是讓程式離開目前的視窗。
func New(ctx context.Context, o control.Options, source release.Source, running func() []Running, spawn func(*exec.Cmd) error, say func(*lang.Text), changed func(view.Upgrade)) *Upgrader {
	u := &Upgrader{ctx: ctx, o: o, source: source, running: running, spawn: spawn, say: say, changed: changed}
	u.state.Ready = u.ready()
	return u
}

func (u *Upgrader) root() string { return filepath.Dir(u.o.Dir) }
func (u *Upgrader) path(name ...string) string {
	return filepath.Join(append([]string{u.o.Dir, folder}, name...)...)
}

// cannot 是這一份為什麼不能自己更新，可以是空白。
func (u *Upgrader) cannot() string {
	if _, err := os.Stat(filepath.Join(u.root(), ".git")); err == nil || !semver.Stable(u.o.Version) {
		return FromSource
	}
	if _, err := os.Stat(filepath.Join(u.root(), "compose.yaml")); err != nil {
		return FromSource // 只複製了 host 資料夾出來用
	}
	probe, err := os.CreateTemp(u.root(), ".tmp-*")
	if err != nil {
		return Locked
	}
	probe.Close()
	os.Remove(probe.Name())
	return ""
}

// ready 是已經下載好、比現在新的版本。
func (u *Upgrader) ready() string {
	entries, _ := os.ReadDir(u.path()) // 還沒更新過就沒有這個資料夾
	best := ""
	for _, e := range entries {
		if semver.Newer(e.Name(), u.o.Version) && (best == "" || semver.Newer(e.Name(), best)) {
			best = e.Name()
		}
	}
	return best
}

// State 是現在做到哪裡。
func (u *Upgrader) State() view.Upgrade {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state
}

func (u *Upgrader) set(edit func(*view.Upgrade)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	edit(&u.state)
}

// Check 看這一份能不能自己更新。要真的試寫一次，所以只在開始時和更新前看。
func (u *Upgrader) Check() string {
	why := u.cannot()
	u.set(func(s *view.Upgrade) { s.Cannot = why })
	return why
}

var (
	errBusy   = lang.T("正在更新，請等待完成")
	errSource = lang.T("目前由原始碼執行，不支援自動更新")
	errLocked = lang.T("無法寫入 DevDomain 資料夾，不能自動更新")
)

// Start 開始更新到 version。prepare 是只下載，還不換上。
func (u *Upgrader) Start(version string, prepare bool) error {
	switch u.Check() {
	case FromSource:
		return errSource
	case Locked:
		return errLocked
	}
	if !semver.Newer(version, u.o.Version) {
		return lang.T("{version}不比目前的{current}新", version, u.o.Version)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy || u.state.Step == Switching {
		return errBusy
	}
	if prepare && u.state.Ready == version {
		return nil
	}
	u.busy = true
	if !prepare {
		u.state.To, u.state.Step, u.state.Done, u.state.Total = version, Downloading, 0, 0
		u.state = u.state.Because(nil)
	}
	go func() {
		err := u.work(version, prepare)
		u.mu.Lock()
		defer u.mu.Unlock()
		u.busy = false
		if err == nil {
			return
		}
		u.say(failed(version, err))
		if !prepare { // 背景下載失敗不用打擾使用者，按更新的時候會再試一次
			u.state.Step = Failed
			u.state = u.state.Because(err)
		}
	}()
	return nil
}

func (u *Upgrader) work(version string, prepare bool) error {
	ctx, cancel := context.WithTimeout(u.ctx, fetchLimit)
	defer cancel()
	m, err := u.source.Of(ctx, version)
	if err != nil {
		return err
	}
	if err := u.download(ctx, m, prepare); err != nil {
		return err
	}
	e := engine{u.o.Engine, u.o.Container}
	if err := e.works(ctx); err != nil {
		return err
	}
	if !prepare {
		u.set(func(s *view.Upgrade) { s.Step = Pulling })
	}
	// 下載不到現成的（例如公司擋住了）也能更新，重新啟動時會在這台電腦建立，只是比較久
	if err := e.pull(ctx, m); err != nil {
		u.say(notPulled(err))
	}
	u.set(func(s *view.Upgrade) { s.Ready = version })
	if prepare {
		return nil
	}
	return u.leave(ctx, e, m)
}

// download 準備好新版的檔案。下載過的就不用再下載。
func (u *Upgrader) download(ctx context.Context, m release.Manifest, quiet bool) error {
	stage := u.path(m.Version)
	if _, err := os.Stat(stage); err == nil {
		return nil
	}
	if err := os.MkdirAll(u.path(), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(u.path(), ".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "new.zip")
	err = u.source.Fetch(ctx, m, file, func(done, total int64) {
		if !quiet {
			u.set(func(s *view.Upgrade) { s.Done, s.Total = done, total })
		}
	})
	if err != nil {
		return err
	}
	fresh := filepath.Join(tmp, "files")
	if err := os.Mkdir(fresh, 0o755); err != nil {
		return err
	}
	if err := extract(file, fresh); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(fresh, "compose.yaml")); err != nil {
		return lang.T("壓縮檔內容錯誤：{name}", m.Zip.Name)
	}
	return os.Rename(fresh, stage)
}

// leave 把剩下的交給另外一個程式。
func (u *Upgrader) leave(ctx context.Context, e engine, m release.Manifest) error {
	env, err := e.settings(ctx)
	if err != nil {
		return err
	}
	j := job{
		From: u.o.Version, To: m.Version, Root: u.root(), Dir: u.o.Dir, Stage: u.path(m.Version), Backup: u.path("backup-" + u.o.Version),
		Engine: e.program, Container: e.container, Port: u.o.Port, UIPort: u.o.UIPort, Env: env, Restart: u.running(), At: time.Now(),
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	helper := u.path("devdomain-update")
	if runtime.GOOS == "windows" {
		helper += ".exe"
	}
	os.Remove(helper) // 上次留下的
	if err := copyFile(exe, helper); err != nil {
		return err
	}
	if err := os.Chmod(helper, 0o755); err != nil {
		return err
	}
	os.Remove(u.path(resultFile))
	if err := j.write(u.path(jobFile)); err != nil {
		return err
	}
	log, err := os.OpenFile(u.path(logName), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(helper, FinishCommand, u.path(jobFile))
	cmd.Dir, cmd.Stdout, cmd.Stderr = u.path(), log, log
	if err := u.spawn(cmd); err != nil {
		return err
	}
	go cmd.Wait() // 沒有收掉的話，在 Linux 上會一直留著
	go u.Resume() // 平常自己會先被換掉。檔案換不掉的時候不會，要等它說結果
	return nil
}

// Switching 是正在換版本，另外那個程式會負責把 server 開回來。
func (u *Upgrader) Switching() bool {
	_, err := os.Stat(u.path(jobFile))
	return err == nil
}

// Resume 等另外那個程式的結果。devdomain-host 開起來時也要看，可能是剛換上的新版。
func (u *Upgrader) Resume() {
	b, err := os.ReadFile(u.path(jobFile))
	if err != nil {
		return
	}
	var j job
	if json.Unmarshal(b, &j) != nil {
		os.Remove(u.path(jobFile))
		return
	}
	u.set(func(s *view.Upgrade) { s.To, s.Step = j.To, Switching })
	for u.ctx.Err() == nil {
		if r, err := readResult(u.path(resultFile)); err == nil {
			u.finish(r)
			return
		}
		if b, err := os.ReadFile(u.path(jobFile)); err == nil {
			json.Unmarshal(b, &j) // 它開起來之後才會寫上自己是誰
		}
		if !j.alive() {
			time.Sleep(200 * time.Millisecond) // 可能剛好寫完就結束
			r, err := readResult(u.path(resultFile))
			if err != nil {
				r = result{To: j.To, Why: lang.Saved{Text: lang.T("更新中斷。原本的檔案位於{folder}", j.Backup)}}
			}
			u.finish(r)
			return
		}
		select {
		case <-u.ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (u *Upgrader) finish(r result) {
	for _, name := range []string{jobFile, resultFile} {
		os.Remove(u.path(name))
	}
	u.set(func(s *view.Upgrade) {
		s.To, s.Step, s.Ready = r.To, Done, u.ready()
		*s = s.Because(nil)
		if r.Why.Text != nil {
			s.Step = Failed
			*s = s.Because(r.Why.Text)
		}
	})
	if u.changed != nil {
		u.changed(u.State())
	}
}

// Clear 使用者看過結果了。
func (u *Upgrader) Clear() {
	u.set(func(s *view.Upgrade) {
		if s.Step == Done || s.Step == Failed {
			s.To, s.Step = "", ""
			*s = s.Because(nil)
		}
	})
}

// engine 是用 docker 還是 podman，和 container 的名稱。
type engine struct{ program, container string }

func (e engine) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, e.program, args...)
	runner.Hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		why := err.Error()
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n")
			why = lines[len(lines)-1]
		}
		return "", lang.T("{program}說：{why}", e.program, why)
	}
	return string(out), nil
}

func (e engine) works(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err := e.run(ctx, "ps", "-q")
	return err
}

// pull 下載建好的 image，換成 compose.yaml 寫的名稱。
func (e engine) pull(ctx context.Context, m release.Manifest) error {
	ref, name := m.Image.Ref(), m.Image.Name
	if own := os.Getenv("DEVDOMAIN_IMAGE"); own != "" { // 使用者指定了別的來源，例如公司自己的倉庫，沒有雜湊可以比對
		ref, name = own+":"+m.Version, own
	}
	if ref == "" {
		return notPublished()
	}
	if _, err := e.run(ctx, "image", "inspect", name+":"+m.Version); err == nil {
		return nil
	}
	if _, err := e.run(ctx, "pull", "-q", ref); err != nil {
		return err
	}
	_, err := e.run(ctx, "tag", ref, name+":"+m.Version)
	return err
}

// carried 是重新啟動時要沿用的設定。使用者可能是用環境變數指定的，沒有寫在 .env。
var carried = []string{"DEVDOMAIN_MODE", "DEVDOMAIN_HTTP_PORT", "DEVDOMAIN_HTTPS_PORT", "DEVDOMAIN_UI_PORT", "DEVDOMAIN_HOST_PORT", "DEVDOMAIN_HOST", "DEVDOMAIN_PROXY", "DEVDOMAIN_MCP_WAIT", "DEVDOMAIN_MCP_MAX_TEXT", "TZ"}

func (e engine) settings(ctx context.Context) (out []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	all, err := e.run(ctx, "exec", e.container, "env")
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(all) {
		line = strings.TrimRight(line, "\r\n")
		if name, value, _ := strings.Cut(line, "="); value != "" && slices.Contains(carried, name) {
			out = append(out, line)
		}
	}
	return append(out, "DEVDOMAIN_NAME="+e.container, "DEVDOMAIN_ENGINE="+e.program), nil
}

// result 是另外那個程式做完之後留下的結果。Why 是空的就是成功。
type result struct {
	To  string     `json:"to"`
	Why lang.Saved `json:"why,omitzero"`
}

func readResult(file string) (r result, err error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

func writeJSON(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return filesys.WriteFile(file, b, 0o600)
}
