package host

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/containers"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
)

func (k *kit) stack(id string) (out view.StackState) {
	k.t.Helper()
	var got view.Crates
	if err := k.ask("GET", "containers", nil, &got); err != nil {
		k.t.Fatal(err)
	}
	for _, s := range got.Stacks {
		if s.ID == id {
			return s
		}
	}
	return out
}

// saveStack 存好，回傳編號。
func (k *kit) saveStack(s registry.Stack) string {
	k.t.Helper()
	var got struct{ ID string }
	if err := k.ask("POST", "stack", s, &got); err != nil {
		k.t.Fatal(err)
	}
	return got.ID
}

// fakeFolder 是假的 docker 放東西的地方。
func fakeFolder() string {
	folder, _, _ := strings.Cut(os.Getenv("PATH"), string(os.PathListSeparator))
	return folder
}

func TestStackLifecycle(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "web", "Dockerfile")
	put(t, file, "FROM node:26 AS build\nARG API_URL\nEXPOSE 3000\nVOLUME /data\n")
	put(t, filepath.Join(root, "web", ".env"), "DB_PASSWORD=very-secret\n")
	k, _, did := docked(t, nil, root)

	var found struct{ Files []struct{ Name string } }
	if err := k.ask("GET", "stacks/look?"+url.Values{"folder": {root}}.Encode(), nil, &found); err != nil || len(found.Files) != 1 || found.Files[0].Name != "web/Dockerfile" {
		t.Errorf("找到 %+v %v", found, err)
	}
	var read struct {
		Name       string
		EnvFile    bool
		Dockerfile struct{ Ports []int }
	}
	if err := k.ask("GET", "stacks/read?"+url.Values{"engine": {"docker"}, "file": {file}, "folder": {root}}.Encode(), nil, &read); err != nil || !read.EnvFile || len(read.Dockerfile.Ports) != 1 || !strings.HasSuffix(read.Name, "-web") {
		t.Errorf("讀到 %+v %v", read, err)
	}

	for field, change := range map[string]func(*registry.Stack){
		"名稱":   func(s *registry.Stack) { s.Name = "Shop Web" },
		"port": func(s *registry.Stack) { s.Ports = "abc" },
		"檔案":   func(s *registry.Stack) { s.File = filepath.Join(root, "nope", "Dockerfile") },
		"指令":   func(s *registry.Stack) { s.Engine = "rm" },
		"變數":   func(s *registry.Stack) { s.Values = map[string]string{"A B": "1"} },
	} {
		s := registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Dockerfile: true}
		change(&s)
		if k.ask("POST", "stack", s, nil) == nil {
			t.Errorf("%s 寫錯不能存", field)
		}
	}
	if got := did(); got[0] != "" {
		t.Errorf("還沒存就不能執行，得到 %v", got)
	}

	id := k.saveStack(registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Dockerfile: true, Ports: "3000", Env: "TOKEN=env-secret", EnvFile: true, Keep: "/data"})
	s := k.stack(id)
	if s.Doing != "" || s.Changed || s.Gone || !s.Builds || s.Source != file {
		t.Errorf("還沒建立：%+v", s)
	}
	act := func(action string) {
		t.Helper()
		k.send("POST", "stack/"+id+"/"+action, struct{}{})
	}
	act("create")
	k.until("建立好", 10*time.Second, func() bool { return k.stack(id).Doing == "" && k.crate("shop-stack").State == "running" })
	if got := did(); got[len(got)-1] != "compose -f "+s.File+" -p shop-stack up -d" {
		t.Errorf("得到 %v", got)
	}

	// 從 Container 頁整組停止，再整組啟動
	bundle := registry.Need{Engine: "docker", File: s.File, Project: "shop-stack"}
	k.send("POST", "container/stop", bundle)
	if got := k.crate("shop-stack").State; got != "stopped" {
		t.Errorf("停止之後是 %s", got)
	}
	k.send("POST", "container/start", bundle)
	k.until("再啟動", 10*time.Second, func() bool { return k.stack(id).Doing == "" && k.crate("shop-stack").State == "running" })

	// 改了 Dockerfile 要說，套用之後才算新的
	put(t, file, "FROM node:26\nEXPOSE 3000\n")
	if !k.stack(id).Changed {
		t.Error("檔案改過要說")
	}
	act("apply")
	k.until("套用", 10*time.Second, func() bool { x := k.stack(id); return x.Doing == "" && !x.Changed })

	// 建置失敗說得出原因，原本的還在
	broken := filepath.Join(fakeFolder(), "broken")
	put(t, broken, "")
	act("build")
	k.until("失敗", 10*time.Second, func() bool { return k.stack(id).Wrong != "" })
	if why := k.stack(id).Wrong; why != "ERROR: failed to solve: npm ci did not complete" {
		t.Errorf("原因是 %q", why)
	}
	if list := k.state().Stacks; len(list) != 1 || list[0].ID != id {
		t.Errorf("總覽要看得到，得到 %+v", list)
	}
	if k.crate("shop-stack").State != "running" {
		t.Error("建置失敗不能動到正在執行的")
	}
	os.Remove(broken)
	act("dismiss")
	if len(k.state().Stacks) != 0 {
		t.Error("關掉說明之後不用再列")
	}

	// 建置到一半可以停
	slow := filepath.Join(fakeFolder(), "slow")
	put(t, slow, "")
	act("build")
	k.until("看得到進度", 10*time.Second, func() bool { x := k.stack(id); return x.Doing == "build" && x.Line == "#5 [build 1/2] RUN npm ci" })
	act("cancel")
	if x := k.stack(id); x.Doing != "" || x.Wrong != "已停止" {
		t.Errorf("停掉之後 %+v", x)
	}
	os.Remove(slow)

	var log struct{ Text string }
	if err := k.ask("GET", "stack/"+id+"/log", nil, &log); err != nil || !strings.Contains(log.Text, "#5 [build 1/2] RUN npm ci") {
		t.Errorf("log 是 %q %v", log.Text, err)
	}
	lines, _ := k.happened(0)
	events := strings.Join(lines, "\n")
	for _, want := range []string{"新增 container shop-stack", "啟動 container shop-stack", "container shop-stack 啟動失敗：ERROR: failed to solve"} {
		if !strings.Contains(events, want) {
			t.Errorf("事件少了 %s：\n%s", want, events)
		}
	}
	for _, secret := range []string{"very-secret", "env-secret"} {
		if strings.Contains(events+log.Text, secret) {
			t.Errorf("%s 不能出現在事件和 log", secret)
		}
	}

	// 從清單移除，container 照樣執行
	k.send("DELETE", "stack/"+id, nil)
	if k.stack(id).ID != "" || k.crate("shop-stack").State != "running" {
		t.Error("只移除清單上的")
	}
	if _, err := os.Stat(s.File); err == nil {
		t.Error("DevDomain 寫的檔案要一起刪")
	}
}

// 群組要用到的，還沒建立時會先建立。compose 檔裡留給人填的要檢查，值不能出現在指令裡。
func TestStackForGroup(t *testing.T) {
	root, main, _ := shop(t)
	k, _, did := docked(t, nil, root)
	put(t, filepath.Join(fakeFolder(), "variables.json"), `{"DB_PASSWORD":{"Required":true},"TZ":{"DefaultValue":"UTC"}}`)
	file := filepath.Join(main, "compose.yaml")
	put(t, file, `{"name":"shop","services":{"db":{"image":"postgres:18"},"tool":{"image":"x","profiles":["tools"]}}}`)
	s := registry.Stack{Name: "shop-stack-db", Engine: "docker", File: file, Services: []string{"db"}}
	if err := k.ask("POST", "stack", s, nil); err == nil || !strings.Contains(err.Error(), "請填寫") {
		t.Errorf("必填的沒有填要說，得到 %v", err)
	}
	t.Setenv("TZ", "from-computer")
	s.Values = map[string]string{"DB_PASSWORD": "it's $ecret", "TZ": "from-form"}
	s.Services = []string{"nope"}
	if k.ask("POST", "stack", s, nil) == nil {
		t.Error("檔案裡沒有的服務不能選")
	}
	s.Services = []string{"db"}
	id := k.saveStack(s)
	g := k.supplied("網站", k.addShop(main), registry.Need{Engine: "docker", File: file, Project: "shop-stack-db"})
	k.send("POST", "group/"+g+"/start", nil)
	k.until("先建立再啟動", 20*time.Second, k.running("shop", "web"))
	got := did()[0]
	if !strings.HasPrefix(got, "compose --env-file ") || !strings.HasSuffix(got, " -f "+file+" -p shop-stack-db up -d db") || strings.Contains(got, "ecret") {
		t.Errorf("得到 %s", got)
	}
	if b, err := os.ReadFile(filepath.Join(fakeFolder(), "tz.txt")); err != nil || string(b) != "from-form" {
		t.Errorf("填的要比電腦的環境變數優先，compose 看到 %q %v", b, err)
	}
	if x := k.stack(id); x.Changed || x.Wrong != "" {
		t.Errorf("得到 %+v", x)
	}
	put(t, filepath.Join(main, ".env"), "DB_PASSWORD=new\n")
	if !k.stack(id).Changed {
		t.Error("旁邊的 .env 改了也要說")
	}
}

// 新增之前先看要開的 port 有沒有人在用，不要等到啟動失敗。
func TestStackPorts(t *testing.T) {
	root, main, _ := shop(t)
	k, change, did := docked(t, nil, root, crate{Name: "shop-other", State: "running", Status: "Up 2 hours", Ports: "127.0.0.1:25436->5432/tcp"})
	k.addShop(main)
	k.send("POST", "start", map[string]any{"project": k.shop().ID, "servers": []string{"web"}})
	k.until("伺服器開好", 20*time.Second, k.running("shop", "web"))
	file := filepath.Join(main, "compose.yaml")
	needs := func(ports ...int) {
		var all []string
		for _, p := range ports {
			all = append(all, fmt.Sprintf(`{"target":80,"published":"%d","protocol":"tcp"}`, p))
		}
		put(t, file, `{"name":"shop","services":{"db":{"image":"postgres:18","ports":[`+strings.Join(all, ",")+`]}}}`)
	}
	s := registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Values: map[string]string{"TZ": "UTC"}}
	server := k.server("shop", "web").Ports[0]
	needs(25436, server, 25437)
	err := k.ask("POST", "stack", s, nil)
	if err == nil || !strings.Contains(err.Error(), "localhost:25436 被 container（shop-other）佔用、localhost:"+strconv.Itoa(server)+" 被") || strings.Contains(err.Error(), "25437") {
		t.Errorf("要說哪個 port 被誰佔用，得到 %v", err)
	}
	docker := registry.Stack{Name: "shop-stack", Engine: "docker", File: filepath.Join(root, "Dockerfile"), Dockerfile: true, Ports: "25436:80"}
	put(t, docker.File, "FROM nginx\n")
	if err := k.ask("POST", "stack", docker, nil); err == nil || !strings.Contains(err.Error(), "25436") {
		t.Errorf("Dockerfile 的也要看，得到 %v", err)
	}
	if k.stackID("shop-stack") != "" || did()[0] != "" {
		t.Errorf("被佔用時不能新增，執行了 %v", did())
	}
	if left, _ := os.ReadDir(k.o.Path("stacks")); len(left) != 0 {
		t.Errorf("檢查用的檔案要刪掉，還有 %v", left)
	}

	// 沒有固定的不用看，自己已經開著的不算
	docker.Ports, docker.Name = "25436", "shop-stack-web"
	k.saveStack(docker)
	change(func(all map[string]*crate) {
		all["shop-other"].Project, all["shop-other"].File = "shop-stack", file
	})
	needs(25436)
	id := k.saveStack(s)

	// 修改設定不會馬上啟動，不用擋
	needs(server)
	s.ID = id
	k.saveStack(s)
}

// 下載新版 image 之前，先說會換掉哪些。
func TestStackImages(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "compose.yaml")
	put(t, file, `{"name":"shop","services":{"db":{"image":"postgres"},"web":{"image":"nginx:1.29"}}}`)
	k, _, did := docked(t, nil, root)
	id := k.saveStack(registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Values: map[string]string{"TZ": "UTC"}})
	var got struct {
		Images []struct {
			Name        string
			Loose, Data bool
		}
	}
	if err := k.ask("GET", "stack/"+id+"/images", nil, &got); err != nil || len(got.Images) != 2 || got.Images[0].Name != "nginx:1.29" || got.Images[0].Loose || !got.Images[1].Loose || !got.Images[1].Data {
		t.Errorf("得到 %+v %v", got, err)
	}
	if did()[0] != "" {
		t.Errorf("只是看看，不能執行 %v", did())
	}
}

// 檔案裡引用網路上的檔案時，只是讀內容不能去下載。使用者按了啟動才可以。
func TestStackRemote(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "compose.yaml")
	local, remote := `{"name":"shop","services":{"db":{"image":"postgres:18"}}}`, `{"name":"shop","include":["https://example.com/x.git"],"services":{"db":{"image":"postgres:18"}}}`
	k, _, _ := docked(t, nil, root)
	refused := func(when string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "compose 檔引用了網路上的檔案，DevDomain 不會下載") {
			t.Errorf("%s要說明為什麼讀不到，得到 %v", when, err)
		}
		if _, err := os.Stat(filepath.Join(fakeFolder(), "fetched")); err == nil {
			t.Errorf("%s不能下載", when)
		}
	}
	s := registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Values: map[string]string{"TZ": "UTC"}}
	put(t, file, remote)
	refused("填表單時", k.ask("GET", "stacks/read?"+url.Values{"engine": {"docker"}, "file": {file}, "folder": {root}}.Encode(), nil, nil))
	refused("新增時", k.ask("POST", "stack", s, nil))

	put(t, file, local)
	id := k.saveStack(s)
	put(t, file, remote)
	refused("看有哪些 image 時", k.ask("GET", "stack/"+id+"/images", nil, nil))
	k.send("POST", "stack/"+id+"/create", struct{}{})
	k.until("啟動", 10*time.Second, func() bool { return k.stack(id).Doing == "" && k.crate("shop-stack").State == "running" })
	if _, err := os.Stat(filepath.Join(fakeFolder(), "fetched")); err != nil {
		t.Error("按了啟動，跟在終端機開的一樣可以下載")
	}
}

// 引用別台電腦分享的檔案時，compose 一讀就會連過去，所以連 compose 都不能執行。只有 Windows 有這種寫法。
func TestStackShare(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "compose.yaml")
	local, share := `{"name":"shop","services":{"db":{"image":"postgres:18"}}}`, `{"name":"shop","include":["//192.0.2.1/s/x.yaml"],"services":{"db":{"image":"postgres:18"}}}`
	k, _, _ := docked(t, nil, root)
	check := func(when string, err error) {
		t.Helper()
		if runtime.GOOS != "windows" {
			if err != nil {
				t.Errorf("%s不用擋，得到 %v", when, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "//192.0.2.1/s/x.yaml") {
			t.Errorf("%s要說是哪個檔案，得到 %v", when, err)
		}
	}
	s := registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Values: map[string]string{"TZ": "UTC"}}
	put(t, file, local)
	id := k.saveStack(s)
	put(t, file, share)
	check("填表單時", k.ask("GET", "stacks/read?"+url.Values{"engine": {"docker"}, "file": {file}, "folder": {root}}.Encode(), nil, nil))
	check("看有哪些 image 時", k.ask("GET", "stack/"+id+"/images", nil, nil))
	s.Name = "shop-stack-2"
	check("新增時", k.ask("POST", "stack", s, nil))
}

// 建置的資料夾在別台電腦時，還沒啟動就不能去看 Dockerfile 有沒有改過。
func TestStackBuildOnShare(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "compose.yaml")
	put(t, file, `{"name":"shop","services":{"web":{"build":{"context":"\\\\192.0.2.1\\s"}},"api":{"build":{"context":"`+filepath.ToSlash(root)+`"}}}}`)
	k, _, _ := docked(t, nil, root)
	id := k.saveStack(registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Values: map[string]string{"TZ": "UTC"}})
	var got registry.Stack
	if err := k.ask("GET", "stack/"+id, nil, &got); err != nil || !got.Builds || len(got.Watch) != 1 || !strings.HasPrefix(got.Watch[0], filepath.ToSlash(root)) {
		t.Errorf("得到 %+v %v", got, err)
	}
}

// 同一個檔案已經在清單上時要說是哪一個，畫面才能開它的設定。
func TestStackAdded(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "Dockerfile")
	put(t, file, "FROM nginx\n")
	k, _, _ := docked(t, nil, root)
	read := func(file string) (got struct{ Added *struct{ ID, Name string } }) {
		t.Helper()
		if err := k.ask("GET", "stacks/read?"+url.Values{"engine": {"docker"}, "file": {file}, "folder": {root}}.Encode(), nil, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(file); got.Added != nil {
		t.Errorf("還沒新增，得到 %+v", got.Added)
	}
	id := k.saveStack(registry.Stack{Name: "shop-stack", Engine: "docker", File: file, Dockerfile: true})
	if got := read(file); got.Added == nil || got.Added.ID != id || got.Added.Name != "shop-stack" {
		t.Errorf("得到 %+v", got.Added)
	}
	other := filepath.Join(root, "web", "Dockerfile")
	put(t, other, "FROM nginx\n")
	if got := read(other); got.Added != nil {
		t.Errorf("別的檔案不算，得到 %+v", got.Added)
	}
}

func TestStackCommand(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "Dockerfile")
	put(t, file, "FROM node:26\nEXPOSE 3000\n")
	k, _, did := docked(t, nil, root, crate{Name: "shop-db", State: "exited", Volume: "shop_db"})
	k.want(0, []string{"container", "add", file, "name=shop-stack", "API_URL=http://x"}, "已啟動 shop-stack")
	if s := k.stack(k.stackID("shop-stack")); s.Source != file || !s.Dockerfile {
		t.Errorf("得到 %+v", s)
	}
	k.want(0, []string{"container", "build", "shop-stack"}, "#5 [build 1/2] RUN npm ci", "已啟動 shop-stack")
	put(t, filepath.Join(fakeFolder(), "broken"), "")
	k.want(1, []string{"container", "build", "shop-stack"}, "npm ci did not complete")
	k.want(1, []string{"container", "build", "shop-db"}, "不是從檔案建立的")
	k.want(1, []string{"container", "add", filepath.Join(root, "package.json")}, "不是 compose 檔或 Dockerfile")
	k.want(0, []string{"container", "rm", "shop-db"}, "已刪除 shop-db", "volume 仍保留")
	if got := strings.Join(did(), "|"); strings.Contains(got, "volume rm") {
		t.Errorf("用指令刪除時不能動到 volume，得到 %s", got)
	}
	k.want(1, []string{"container", "rm", "shop-stack"}, "執行中，請先停止")
}

// stackID 是某個名稱的編號。
func (k *kit) stackID(name string) string {
	k.t.Helper()
	var got view.Crates
	if err := k.ask("GET", "containers", nil, &got); err != nil {
		k.t.Fatal(err)
	}
	for _, s := range got.Stacks {
		if s.Name == name {
			return s.ID
		}
	}
	return ""
}

// 下載新版 image 時看得到是哪一個、下載了多少。下載中可以取消，換 container 時不行。
func TestStackPull(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "compose.yaml")
	put(t, file, `{"name":"shop","services":{"db":{"image":"postgres:18"}}}`)
	k, _, did := docked(t, nil, root)
	id := k.saveStack(registry.Stack{Name: "shop-stack", Engine: "docker", File: file})
	act := func(what string) { k.send("POST", "stack/"+id+"/"+what, nil) }
	flag := func(name string) string { return filepath.Join(fakeFolder(), name) }
	act("create")
	k.until("建立好", 10*time.Second, func() bool { return k.stack(id).Doing == "" && k.crate("shop-stack").State == "running" })
	created := len(did())

	put(t, flag("slow"), "")
	act("pull")
	want := containers.Pull{Name: "postgres:18", Done: 25, Total: 100, Part: 0.25}
	k.until("看得到進度", 10*time.Second, func() bool { x := k.stack(id); return x.Doing == "pull" && len(x.Pulls) == 1 && x.Pulls[0] == want })
	if list := k.state().Stacks; len(list) != 1 || list[0].Doing != "pull" || len(list[0].Pulls) != 1 {
		t.Errorf("換到別頁也要看得到，得到 %+v", list)
	}

	// 取消之後照舊版執行，不算失敗
	act("cancel")
	if x := k.stack(id); x.Doing != "" || x.Wrong != "" || len(k.state().Stacks) != 0 || k.crate("shop-stack").State != "running" || len(did()) != created {
		t.Errorf("取消之後 %+v，執行了 %v", x, did())
	}

	// 失敗時說得出是哪個 image
	os.Remove(flag("slow"))
	put(t, flag("broken"), "")
	act("pull")
	k.until("失敗", 10*time.Second, func() bool { return k.stack(id).Wrong != "" })
	if x := k.stack(id); x.Wrong != "postgres:18: manifest unknown" || !x.Unloaded {
		t.Errorf("原因是 %+v", x)
	}
	os.Remove(flag("broken"))

	// 下載完在換 container，停在一半會少掉 container，所以不能取消
	put(t, flag("stuck"), "")
	act("pull")
	k.until("換 container", 10*time.Second, func() bool { x := k.stack(id); return x.Doing == "renew" && len(x.Pulls) == 0 })
	if err := k.ask("POST", "stack/"+id+"/cancel", nil, nil); err == nil || !strings.Contains(err.Error(), "正在重新建立 container") {
		t.Errorf("不能取消，得到 %v", err)
	}
	os.Remove(flag("stuck"))
	k.until("完成", 10*time.Second, func() bool { x := k.stack(id); return x.Doing == "" && x.Wrong == "" })

	// 不支援進度的 compose 照樣下載得完
	put(t, flag("old"), "")
	before := len(did())
	act("pull")
	k.until("舊版的也完成", 10*time.Second, func() bool { return k.stack(id).Doing == "" })
	if got := did(); k.stack(id).Wrong != "" || len(got) != before+2 {
		t.Errorf("得到 %q，執行了 %v", k.stack(id).Wrong, got)
	}

	lines, _ := k.happened(0)
	if events := strings.Join(lines, "\n"); !strings.Contains(events, "取消下載 shop-stack 的 image") || !strings.Contains(events, "更新 shop-stack 的 image") || !strings.Contains(events, "下載 shop-stack 的 image 失敗：postgres:18: manifest unknown") {
		t.Errorf("事件是\n%s", events)
	}
}
