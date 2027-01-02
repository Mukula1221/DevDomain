package host

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/registry"
	"devdomain/internal/host/runner"
	"devdomain/internal/testkit/freeport"
)

// order 是測試用的群組：群組 → 專案/伺服器 → 第幾步。
type order map[string]map[string]int

func (o order) step(group, project, server string) int { return o[group][project+"/"+server] }

func onMain(string) string { return "" }

func names(list []runner.Job) string {
	var out []string
	for _, j := range list {
		out = append(out, j.Project+"/"+j.Server)
	}
	return strings.Join(out, " ")
}

func TestHeld(t *testing.T) {
	now := time.Now()
	groups := order{"site": {"auth/web": 1, "blog/web": 1, "shop/api": 2, "shop/web": 3}}
	job := func(project, server string, change func(*runner.Job)) runner.Job {
		j := runner.Job{Spec: runner.Spec{Project: project, Server: server, Group: "site", Turn: 5}, ID: project + server, Waiting: true, Began: now}
		if change != nil {
			change(&j)
		}
		return j
	}
	started := func(ago time.Duration) func(*runner.Job) {
		return func(j *runner.Job) { j.Waiting, j.Began = false, now.Add(-ago) }
	}
	web := job("shop", "web", nil)
	for name, x := range map[string]struct {
		me    runner.Job
		other runner.Job
		want  string
		stuck bool
	}{
		"前一步還沒開始":        {web, job("shop", "api", nil), "shop/api", false},
		"前一步正在啟動":        {web, job("shop", "api", started(time.Second)), "shop/api", false},
		"前一步就緒了":         {web, job("shop", "api", func(j *runner.Job) { j.Waiting, j.Ready = false, true }), "", false},
		"就緒之後才當掉":        {web, job("shop", "api", func(j *runner.Job) { j.Waiting, j.Ready, j.Failed = false, true, true }), "", false},
		"前一步失敗":          {web, job("shop", "api", func(j *runner.Job) { j.Waiting, j.Failed = false, true }), "shop/api", true},
		"失敗很久也要等":        {web, job("shop", "api", func(j *runner.Job) { j.Waiting, j.Failed, j.Began = false, true, now.Add(-time.Hour) }), "shop/api", true},
		"太久沒有就緒":         {web, job("shop", "api", started(3*time.Minute)), "", false},
		"同一步":            {job("auth", "web", nil), job("blog", "web", nil), "", false},
		"後面幾步":           {job("auth", "web", nil), job("shop", "api", nil), "", false},
		"不在群組裡":          {web, job("other", "web", nil), "", false},
		"沒有要等別人":         {job("shop", "web", func(j *runner.Job) { j.Group = "" }), job("shop", "api", nil), "", false},
		"同一個專案的別的分支":     {web, job("shop", "api", func(j *runner.Job) { j.Copy = "fix-cart" }), "", false},
		"更早啟動的":          {web, job("auth", "web", func(j *runner.Job) { j.Group, j.Turn = "", 2 }), "auth/web", false},
		"更早啟動，但是沒有在用的分支": {web, job("auth", "web", func(j *runner.Job) { j.Group, j.Turn, j.Copy = "", 2, "old" }), "", false},
		"更晚才啟動的":         {web, job("auth", "web", func(j *runner.Job) { j.Group, j.Turn = "", 9 }), "", false},
		"編號一樣，別的群組":      {web, job("auth", "web", func(j *runner.Job) { j.Group = "other" }), "", false},
	} {
		waits, stuck := held(x.me, []runner.Job{x.me, x.other}, groups.step, onMain, 2*time.Minute, now)
		if names(waits) != x.want || stuck != x.stuck {
			t.Errorf("%s：在等 %q，要的是 %q，stuck 是 %v", name, names(waits), x.want, stuck)
		}
	}
}

// 順序相反的群組，用各種先後啟動、失敗、重試之後，處理完失敗的就一定全部開得起來。
func TestHeldNeverLocks(t *testing.T) {
	groups := order{
		"a": {"auth/web": 1, "shop/web": 2, "blog/web": 3},
		"b": {"blog/web": 1, "shop/web": 2, "auth/web": 3},
		"c": {"shop/web": 1, "auth/web": 2, "blog/web": 2},
	}
	all := []string{"auth", "shop", "blog"}
	dir := t.TempDir()
	for seed := range uint64(400) {
		random := rand.New(rand.NewPCG(seed, 0))
		r := runner.New(func() {})
		var ready []runner.Job // 已經就緒的，編號停在執行的時候
		press := func(group string, projects []string) {
			turn := r.NextTurn()
			for _, p := range projects {
				if !slices.ContainsFunc(ready, func(j runner.Job) bool { return j.Project == p }) {
					r.Queue(runner.Spec{Project: p, Server: "web", Folder: dir, Group: group, Turn: turn, Log: filepath.Join(dir, strconv.Itoa(int(seed)), p)}, runner.Limits{Runs: 5, Size: 1 << 10}) // 已經在排隊的會說不行
				}
			}
		}
		// advance 執行一個不用等的，fail 是讓它失敗
		advance := func(fail bool) bool {
			jobs := append(r.Jobs(), ready...)
			for _, j := range r.Jobs() {
				if !j.Waiting {
					continue
				}
				if waits, _ := held(j, jobs, groups.step, onMain, time.Hour, time.Now()); len(waits) > 0 {
					continue
				}
				if fail {
					r.GiveUp(j.ID, 3, nil)
				} else {
					r.Stop(j.ID)
					j.Waiting, j.Ready = false, true
					ready = append(ready, j)
				}
				return true
			}
			return false
		}
		for range 8 {
			switch n := random.IntN(7); n {
			case 0, 1, 2:
				press([]string{"a", "b", "c"}[n], all)
			case 3:
				press("", all[random.IntN(3):][:1])
			case 4, 5:
				advance(true)
			case 6:
				advance(false)
			}
		}
		for _, j := range r.Jobs() {
			r.Clear(j.ID)
		}
		for advance(false) {
		}
		if left := r.Jobs(); len(left) > 0 {
			t.Fatalf("第 %d 組：%s 一直在等", seed, names(left))
		}
		r.Close()
	}
}

// site 有 auth 和 shop 兩個專案，shop 有前端和後端。每個的指令都可以換。
func site(t *testing.T) (k *kit, ids map[string]string) {
	t.Helper()
	root, main, _ := shop(t)
	auth := filepath.Join(root, "auth")
	put(t, filepath.Join(auth, ".git", "HEAD"), "ref: refs/heads/main\n")
	put(t, filepath.Join(auth, "package.json"), "{}")
	k = serve(t, root)
	k.send("PUT", "settings", map[string]string{"checkEvery": "200ms", "askAfter": "0s"})
	for _, x := range []struct{ folder, label string }{{auth, "auth"}, {filepath.Join(main, "web"), "web"}, {filepath.Join(main, "api"), "api"}} {
		k.send("POST", "project", map[string]any{"folder": x.folder, "command": self(x.label), "port": freeport.Pick(t)})
	}
	ids = map[string]string{}
	for _, p := range k.state().Projects {
		ids[p.Name] = p.ID
	}
	return k, ids
}

// server 是某個專案的主資料夾的某個伺服器，沒有在跑是空的。
func (k *kit) server(project, path string) registry.CopyServer {
	k.t.Helper()
	for _, p := range k.state().Projects {
		for _, c := range p.Copies {
			for _, s := range c.Servers {
				if p.Name == project && c.Key == "main" && s.Path == path {
					return s
				}
			}
		}
	}
	return registry.CopyServer{}
}

func (k *kit) change(name string, change func(*registry.Project)) {
	k.t.Helper()
	for _, p := range k.state().Projects {
		if p.Name == name {
			next := p.Project
			change(&next)
			k.send("PUT", "project", next)
			return
		}
	}
	k.t.Fatalf("沒有 %s", name)
}

func (k *kit) group(name string, members ...registry.Member) string {
	k.t.Helper()
	k.send("POST", "group", registry.Group{Name: name, Members: members})
	for _, g := range k.state().Groups {
		if g.Name == name {
			return g.ID
		}
	}
	k.t.Fatalf("沒有 %s 這個群組", name)
	return ""
}

func steps(project string, steps map[string]int) registry.Member {
	return registry.Member{Project: project, Steps: steps}
}

func (k *kit) running(project, path string) func() bool {
	return func() bool { return k.server(project, path).State == "running" }
}

func TestGroupStart(t *testing.T) {
	k, ids := site(t)
	gate := filepath.Join(t.TempDir(), "open")
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = gated("auth", gate) })
	g := k.group("網站", steps(ids["auth"], map[string]int{".": 1}), steps(ids["shop"], map[string]int{"api": 2, "web": 3}))
	k.send("POST", "group/"+g+"/start", nil)
	web, api := k.server("shop", "web"), k.server("shop", "api")
	if web.State != "starting" || !web.Waiting || web.Stuck || web.Group != g || web.For != "auth、api" || api.For != "auth" {
		t.Errorf("要等前面幾步，得到 %+v 和 %+v", web, api)
	}
	if s := k.server("auth", "."); s.State != "starting" || s.Waiting {
		t.Errorf("第 1 步馬上啟動，得到 %+v", s)
	}
	if list := k.state().Groups; !list[0].Open {
		t.Error("啟動之後群組是開著的")
	}
	time.Sleep(time.Second)
	if !k.server("shop", "api").Waiting {
		t.Error("前一步還沒就緒，不能啟動")
	}
	put(t, gate, "")
	k.until("全部開好", 15*time.Second, k.running("shop", "web"))
	if !k.running("shop", "api")() || !k.running("auth", ".")() {
		t.Error("前面的也要開著")
	}
	lines, _ := k.happened(0)
	said, at := strings.ReplaceAll(strings.Join(lines, "\n"), " ", ""), -1
	for _, want := range []string{"啟動auth", "auth已就緒", "啟動shop的api", "shop的api已就緒", "啟動shop的web"} {
		next := strings.Index(said, want)
		if next < at {
			t.Errorf("%s 的先後不對：\n%s", want, strings.Join(lines, "\n"))
		}
		at = next
	}

	// 從專案啟動，選了群組就整組一起開
	k.send("POST", "group/"+g+"/stop", nil)
	k.until("全部停止", 10*time.Second, func() bool { return k.server("auth", ".").State+k.server("shop", "web").State == "" })
	if k.state().Groups[0].Open {
		t.Error("停止之後群組就不是開著的")
	}
	k.send("POST", "start", map[string]any{"project": ids["shop"]})
	if k.server("auth", ".").State != "" || k.server("shop", "web").Waiting {
		t.Error("沒有選群組的只開自己，也不用等")
	}
	k.send("POST", "stop", map[string]any{"project": ids["shop"]})
	k.change("shop", func(p *registry.Project) { p.Group = g })
	k.send("POST", "start", map[string]any{"project": ids["shop"], "servers": []string{"web"}})
	if k.server("auth", ".").State != "" || k.server("shop", "web").Waiting {
		t.Error("只啟動一個伺服器時直接啟動")
	}
	k.send("POST", "stop", map[string]any{"project": ids["shop"]})
	k.send("POST", "start", map[string]any{"project": ids["shop"]})
	if k.server("auth", ".").State != "starting" || !k.server("shop", "web").Waiting {
		t.Error("選了群組要照順序開整組")
	}
	k.until("全部開好", 15*time.Second, k.running("shop", "web"))
}

func TestGroupStuck(t *testing.T) {
	k, ids := site(t)
	good := self("auth")
	bad := func() {
		k.change("auth", func(p *registry.Project) { p.Servers[0].Command = "echo cannot connect&& exit 3" })
	}
	g := k.group("網站", steps(ids["auth"], map[string]int{".": 1}), steps(ids["shop"], map[string]int{"api": 2, "web": 3}))
	start := func() {
		t.Helper()
		bad()
		k.send("POST", "group/"+g+"/start", nil)
		k.until("auth 失敗，後面的停在等待", 10*time.Second, func() bool { return k.server("shop", "web").Stuck && k.server("shop", "api").Stuck })
	}
	stop := func() {
		t.Helper()
		k.send("POST", "group/"+g+"/stop", nil)
		k.until("全部停止", 10*time.Second, func() bool { return k.server("shop", "web").State+k.server("shop", "api").State == "" })
	}

	start()
	if s := k.server("shop", "web"); s.State != "starting" || s.For != "auth" {
		t.Errorf("得到 %+v", s)
	}
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = good })
	k.send("POST", "start", map[string]any{"project": ids["auth"], "servers": []string{"."}}) // 畫面上的「重試」
	if s := k.server("shop", "web"); !s.Waiting || s.Stuck {
		t.Errorf("重試之後要等新的這一次，得到 %+v", s)
	}
	k.until("自動繼續", 15*time.Second, k.running("shop", "web"))
	stop()

	start()
	k.send("POST", "proceed", map[string]any{"project": ids["shop"], "copy": "main", "servers": []string{"web"}})
	k.until("直接啟動", 10*time.Second, k.running("shop", "web"))
	if !k.server("shop", "api").Stuck {
		t.Error("只有按的那一個不等")
	}
	stop()

	start()
	for _, p := range k.state().Projects {
		for _, f := range p.Failures {
			k.send("DELETE", "failure/"+f.Job, nil)
		}
	}
	k.until("關閉失敗訊息之後繼續", 10*time.Second, k.running("shop", "web"))
	stop()

	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = gated("auth", filepath.Join(t.TempDir(), "never")) })
	k.send("POST", "group/"+g+"/start", nil)
	if !k.server("shop", "web").Waiting {
		t.Fatal("要等 auth")
	}
	k.send("POST", "stop", map[string]any{"project": ids["shop"], "copy": "main", "servers": []string{"api"}})
	if k.server("shop", "api").State != "" || !k.server("shop", "web").Waiting {
		t.Error("等待中按停止就取消，不影響別的")
	}
	k.send("POST", "stop", map[string]any{"project": ids["auth"]})
	k.until("停掉前面的之後繼續", 10*time.Second, k.running("shop", "web"))
}

// 群組裡沒有填啟動指令、資料夾不見的，當成啟動失敗，後面的先等。
func TestGroupWaitsForUnready(t *testing.T) {
	k, ids := site(t)
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = "" })
	g := k.group("網站", steps(ids["auth"], map[string]int{".": 1}), steps(ids["shop"], map[string]int{"api": 2, "web": 3}))
	k.send("POST", "group/"+g+"/start", nil)
	failure := func() (f registry.Failure) {
		for _, p := range k.state().Projects {
			if p.Name == "auth" && len(p.Failures) == 1 {
				f = p.Failures[0]
			}
		}
		return f
	}
	if f := failure(); f.Fix != "command" || !strings.Contains(f.Lines[0], "尚未設定") {
		t.Errorf("要說出 auth 為什麼沒開，得到 %+v", f)
	}
	if s := k.server("shop", "web"); !s.Stuck || s.For != "auth" {
		t.Errorf("後面的要等，得到 %+v", s)
	}
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = self("auth") })
	k.send("POST", "start", map[string]any{"project": ids["auth"], "servers": []string{"."}})
	k.until("填好之後自己接下去", 20*time.Second, k.running("shop", "web"))
	k.send("POST", "group/"+g+"/stop", nil)

	var folder string
	for _, p := range k.state().Projects {
		if p.Name == "auth" {
			folder = p.Folder
		}
	}
	k.until("停好", 10*time.Second, func() bool { return k.server("auth", ".").State+k.server("shop", "web").State == "" })
	if err := os.Rename(folder, folder+"-moved"); err != nil {
		t.Fatal(err)
	}
	k.send("POST", "group/"+g+"/start", nil)
	if f := failure(); f.Fix != "" || !strings.Contains(f.Lines[0], "找不到") || !k.server("shop", "web").Stuck {
		t.Errorf("資料夾不見的也要說，得到 %+v", f)
	}
}

func TestGroupStop(t *testing.T) {
	k, ids := site(t)
	site := k.group("網站", steps(ids["auth"], nil), steps(ids["shop"], nil))
	admin := k.group("後台", steps(ids["auth"], nil))
	k.send("POST", "group/"+site+"/start", nil)
	k.until("開好", 15*time.Second, func() bool {
		return k.running("auth", ".")() && k.running("shop", "web")() && k.running("shop", "api")()
	})
	if err := k.ask("POST", "group/"+site+"/start", nil, nil); err == nil {
		t.Error("都在跑了要說已經在執行")
	}
	k.ask("POST", "group/"+admin+"/start", nil, nil) // auth 已經在跑，還是算開著
	var got struct {
		Kept []struct{ Project, Group string }
	}
	if err := k.ask("POST", "group/"+site+"/stop", nil, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Kept) != 1 || got.Kept[0].Project != "auth" || got.Kept[0].Group != "後台" {
		t.Errorf("要說 auth 為什麼留著，得到 %+v", got)
	}
	k.until("shop 停止", 10*time.Second, func() bool { return k.server("shop", "web").State == "" })
	if !k.running("auth", ".")() {
		t.Error("後台還在用 auth，不能停")
	}
	k.send("POST", "group/"+admin+"/stop", nil)
	k.until("auth 停止", 10*time.Second, func() bool { return k.server("auth", ".").State == "" })
	if err := k.ask("POST", "group/nope/start", nil, nil); err == nil {
		t.Error("沒有這個群組要說明")
	}
	k.send("DELETE", "group/"+admin, nil)
	if n := len(k.state().Groups); n != 1 {
		t.Errorf("刪掉之後剩 %d 個", n)
	}
}

func TestReorderWhileWaiting(t *testing.T) {
	k, ids := site(t)
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = gated("auth", filepath.Join(t.TempDir(), "never")) })
	g := k.group("網站", steps(ids["auth"], map[string]int{".": 1}), steps(ids["shop"], map[string]int{"api": 2, "web": 2}))
	k.send("POST", "group/"+g+"/start", nil)
	k.send("POST", "group", registry.Group{ID: g, Name: "網站", Members: []registry.Member{steps(ids["auth"], map[string]int{".": 2}), steps(ids["shop"], map[string]int{"api": 3, "web": 1})}})
	k.until("改到最前面的馬上啟動", 10*time.Second, k.running("shop", "web"))
	if !k.server("shop", "api").Waiting {
		t.Error("還在後面的繼續等")
	}
	k.send("DELETE", "group/"+g, nil)
	k.until("群組刪掉之後不用等", 10*time.Second, k.running("shop", "api"))
}

func TestStartWaitEnds(t *testing.T) {
	k, ids := site(t)
	k.send("PUT", "settings", map[string]string{"checkEvery": "200ms", "askAfter": "0s", "startWait": "10s"})
	k.change("auth", func(p *registry.Project) { p.Servers[0].Command = gated("auth", filepath.Join(t.TempDir(), "never")) })
	g := k.group("網站", steps(ids["auth"], map[string]int{".": 1}), steps(ids["shop"], map[string]int{"api": 2, "web": 2}))
	k.send("POST", "group/"+g+"/start", nil)
	time.Sleep(5 * time.Second)
	if !k.server("shop", "web").Waiting {
		t.Error("時間還沒到")
	}
	k.until("等太久就先啟動", 15*time.Second, k.running("shop", "web"))
	if text := k.serverLog(ids["shop"], "web"); !strings.Contains(text, "auth 超過 10 秒仍未就緒，先啟動") {
		t.Errorf("log 要寫原因：\n%s", text)
	}
}
