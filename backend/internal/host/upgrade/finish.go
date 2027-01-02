package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/internal/semver"
	"devdomain/lang"
)

// FinishCommand 是 devdomain-host 的內部指令，不給使用者直接執行。
const FinishCommand = "finish-update"

const upLimit = 40 * time.Minute // 下載不到現成的 image 時要在這台電腦建立，慢的電腦要很久

var liveLimit = 2 * time.Minute // 測試時改短

// job 是交給另外那個程式的工作。
type job struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	Root      string    `json:"root"` // DevDomain 的資料夾
	Dir       string    `json:"dir"`  // 裡面的 host 資料夾
	Stage     string    `json:"stage"`
	Backup    string    `json:"backup"`
	Engine    string    `json:"engine"`
	Container string    `json:"container"`
	Port      int       `json:"port"`
	UIPort    int       `json:"uiPort"` // cmd 版是 0
	Env       []string  `json:"env"`
	Restart   []Running `json:"restart"`
	At        time.Time `json:"at"`
	PID       int       `json:"pid"`
	Started   int64     `json:"started"`
}

func (j job) write(file string) error { return writeJSON(file, j) }

// alive 是另外那個程式還在不在。剛開起來的時候還沒寫上自己是誰。
func (j job) alive() bool {
	if j.PID == 0 {
		return time.Since(j.At) < 30*time.Second
	}
	at, ok := scan.Born(j.PID)
	return ok && (j.Started == 0 || at == j.Started)
}

// Finish 換上新版。file 是 devdomain-host 寫好的工作，過程印在 out。
func Finish(file string, out io.Writer) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var j job
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	j.PID = os.Getpid()
	j.Started, _ = scan.Born(j.PID)
	if err := j.write(file); err != nil { // devdomain-host 要看得出這個程式還在不在
		return err
	}
	r := result{To: j.To}
	if err := j.do(out); err != nil {
		fmt.Fprintln(out, err)
		r.Why.Text = lang.Wrap(err)
	}
	return writeJSON(filepath.Join(filepath.Dir(file), resultFile), r)
}

func (j job) do(out io.Writer) error {
	say := func(what *lang.Text) {
		fmt.Fprintln(out, time.Now().Format("15:04:05 ")+what.In(lang.Console()))
	}
	say(began(j.From, j.To))
	if err := j.save(); err != nil { // 只是多一份保險，備份不了也可以繼續
		say(notSaved(err))
	}
	if err := swap(j.Root, j.Stage, j.Backup); err != nil {
		return err
	}
	if err := j.up(out, j.To); err != nil {
		j.lastWords(out)
		say(goingBack(j.From, err))
		if back := errors.Join(restore(j.Root, j.Backup), j.up(out, j.From)); back != nil {
			return lang.T("{why}。還原到{from}也失敗：{back}", err, j.From, back)
		}
		j.startAgain(say)
		return err
	}
	j.startAgain(say)
	j.tidy(say)
	say(finished())
	return nil
}

// save 備份設定。新版把設定弄壞時，使用者還有原本的。
func (j job) save() error {
	to := filepath.Join(filepath.Dir(j.Backup), "settings-"+j.From)
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	err := copyFile(filepath.Join(j.Dir, "projects.json"), filepath.Join(to, "projects.json"))
	if errors.Is(err, os.ErrNotExist) {
		err = nil // 還沒有任何專案
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	text, readErr := engine{j.Engine, j.Container}.run(ctx, "exec", j.Container, "cat", "/data/devdomain/config.json")
	if readErr != nil {
		return err // 還沒改過任何設定時沒有這個檔
	}
	return errors.Join(err, os.WriteFile(filepath.Join(to, "config.json"), []byte(text), 0o600))
}

// up 執行那一版自己的啟動腳本，等到真的可以用。
func (j job) up(out io.Writer, version string) error {
	line := runner.Quote(filepath.Join(j.Root, "devdomain.cmd")) + " up"
	if runtime.GOOS != "windows" {
		line = "exec sh " + runner.Quote(filepath.Join(j.Root, "devdomain.sh")) + " up"
	}
	if slices.Contains(j.Env, "DEVDOMAIN_MODE=cmd") {
		line += " --cmd"
	}
	cmd := runner.Background(line)
	cmd.Dir, cmd.Stdout, cmd.Stderr = j.Root, out, out
	cmd.Env = append(os.Environ(), j.Env...)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		if err != nil {
			return lang.T("{version}啟動失敗。過程記錄於{file}", version, filepath.Join(filepath.Dir(j.Backup), logName))
		}
	case <-time.After(upLimit):
		cmd.Process.Kill()
		return lang.T("{version}等待{time}仍未啟動", version, config.AmountOf(upLimit))
	}
	return j.wait(version)
}

// lastWords 記下新版的 container 印了什麼，換回舊版之後就看不到了。
func (j job) lastWords(out io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, j.Engine, "logs", "--tail", "50", j.Container)
	runner.Hide(cmd)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(out, err)
	}
}

// wait 等到 container 和 devdomain-host 都是這一版，而且能用。
func (j job) wait(version string) error {
	ctx, cancel := context.WithTimeout(context.Background(), liveLimit)
	defer cancel()
	var why error
	for {
		err := errors.Join(j.serves(ctx, version), j.recognizes(ctx, version))
		if err == nil {
			return nil
		}
		if why == nil || ctx.Err() == nil { // 問到一半時間到了，前一次問到的才是真正的原因
			why = err
		}
		select {
		case <-ctx.Done():
			return lang.T("{version}啟動後無法使用：{why}", version, why)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// serves 看 container 是不是這一版，Caddy 有沒有在跑。
func (j job) serves(ctx context.Context, version string) error {
	if j.UIPort == 0 { // cmd 版沒有管理畫面可以問
		e := engine{j.Engine, j.Container}
		if _, err := e.run(ctx, "exec", j.Container, "devdomain", "status", "--quiet"); err != nil {
			return err
		}
		text, err := e.run(ctx, "exec", j.Container, "devdomain", "version")
		if err == nil && !slices.Contains(strings.Fields(text), version) {
			err = still(j.From)
		}
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(j.UIPort)+"/api/state", nil)
	if err != nil {
		return err
	}
	if token, err := (control.Options{Dir: j.Dir}).ReadToken(false); err == nil { // 管理畫面設了密碼時要帶
		req.Header.Set(control.TokenHeader, token)
	}
	res, err := (&http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var got struct {
		App     struct{ Version string }
		Service struct{ State, Message string }
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		return err
	}
	switch {
	case got.App.Version != version:
		return still(got.App.Version)
	case got.Service.State == "running":
		return nil
	case got.Service.Message != "":
		return lang.Raw(got.Service.Message)
	}
	return lang.T("等待逾時，Caddy 尚未啟動完成")
}

func still(version string) *lang.Text { return lang.T("目前執行的仍是{version}", version) }

func (j job) host() *control.Client {
	return control.Local(control.Options{Dir: j.Dir, Port: j.Port})
}

// recognizes 看 devdomain-host 是不是這一版。
func (j job) recognizes(ctx context.Context, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s, err := j.host().State(ctx)
	if err == nil && s.Version != version {
		err = still(s.Version)
	}
	return err
}

// startAgain 把更新之前在跑的 server 再開起來。開不起來的，畫面上會有原因。
func (j job) startAgain(say func(*lang.Text)) {
	for _, r := range j.Restart {
		copy := r.Copy
		if copy == "" {
			copy = "main"
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		if err := j.host().Call(ctx, http.MethodPost, "start", map[string]any{"project": r.Project, "copy": copy, "servers": r.Servers}, nil); err != nil {
			say(notStarted(err))
		}
		cancel()
	}
}

// tidy 清掉用不到的：下載的檔案，比上一版更舊的備份和 image。上一版的留著，新版有問題時還換得回去。
func (j job) tidy(say func(*lang.Text)) {
	dir := filepath.Dir(j.Backup)
	entries, err := os.ReadDir(dir)
	if err != nil {
		say(notTidied(err))
	}
	for _, e := range entries {
		name := e.Name()
		_, version, dashed := strings.Cut(name, "-")
		old := (dashed && semver.Newer(j.From, version)) || (semver.Stable(name) && !semver.Newer(name, j.To))
		if old || strings.HasPrefix(name, ".tmp-") {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				say(notTidied(err))
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	e := engine{j.Engine, j.Container}
	list, err := e.run(ctx, "images", "--format", "{{.Repository}}:{{.Tag}}")
	if err != nil {
		say(notTidied(err))
		return
	}
	for ref := range strings.FieldsSeq(list) {
		at := strings.LastIndex(ref, ":")
		if at < 0 || !(ref[:at] == "devdomain" || strings.HasSuffix(ref[:at], "/devdomain")) || !semver.Newer(j.From, ref[at+1:]) {
			continue
		}
		e.run(ctx, "rmi", ref) // 別的 container 還在用的刪不掉，那就留著
	}
}
