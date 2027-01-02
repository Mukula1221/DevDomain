package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/containers"
	"devdomain/internal/host/control"
	"devdomain/internal/host/login"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/testkit/freeport"
)

// crate 是假的 docker 裡的一個 container，存在檔案裡，start 和 stop 會真的改狀態。
type crate struct {
	Name, Image, State, Status, Ports, Project, Service, File string
	// Slow 是啟動之後要問幾次才通過健康檢查，Broken 是啟動時說的錯誤
	Slow   int
	Broken string
	Ends   string // 啟動之後馬上結束，這是結束後的 status
	Left   bool   // compose 檔裡已經沒有的，compose up 不會啟動
	Oneoff string // compose run 開的是 True
	Volume string // 資料存在哪個 volume
}

func (c *crate) open() {
	c.State, c.Status = "running", "Up 1 second"
	if c.Ends != "" {
		c.State, c.Status = "exited", c.Ends
	}
}

// docked 是有假的 docker 的 kit。change 改裡面的 container，did 是執行過哪些會改東西的指令。
func docked(t *testing.T, k0 func(o *control.Options), root string, crates ...crate) (k *kit, change func(func(map[string]*crate)), did func() []string) {
	t.Helper()
	folder, says := engines(t)
	says("docker", "")
	says("podman", "fail")
	file := filepath.Join(folder, "crates.json")
	change = func(work func(map[string]*crate)) {
		t.Helper()
		unlock := lockFile(file)
		defer unlock()
		all := map[string]*crate{}
		if b, err := os.ReadFile(file); err == nil {
			json.Unmarshal(b, &all)
		}
		work(all)
		b, _ := json.Marshal(all)
		put(t, file, string(b))
	}
	change(func(all map[string]*crate) {
		for _, c := range crates {
			all[c.Name] = &c
		}
	})
	k = serve(t, root, func(o *control.Options) {
		o.Engines, o.OnlyContainers, o.Container = []string{"docker", "podman"}, "shop-", "devdomain"
		if k0 != nil {
			k0(o)
		}
	})
	k.send("PUT", "settings", map[string]string{"checkEvery": "200ms", "askAfter": "0s", "containerEvery": "2s"})
	return k, change, func() []string {
		b, _ := os.ReadFile(filepath.Join(folder, "did.txt"))
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

// supply 是群組裡的某一項 container，用標題找。
func (k *kit) supply(title string) registry.SupplyState {
	k.t.Helper()
	for _, g := range k.state().Groups {
		for _, x := range g.Containers {
			if x.Title == title {
				return x
			}
		}
	}
	return registry.SupplyState{}
}

// supplied 存一個群組：這些 container 在第 1 步，專案的伺服器在第 2 步。
func (k *kit) supplied(name, project string, needs ...registry.Need) (id string) {
	k.t.Helper()
	g := registry.Group{Name: name}
	for _, n := range needs {
		g.Containers = append(g.Containers, registry.Supply{Need: n, Step: 1})
	}
	if project != "" {
		g.Members = []registry.Member{{Project: project, Steps: map[string]int{"web": 2, "api": 2}}}
	}
	var got struct{ ID string }
	if err := k.ask("POST", "group", g, &got); err != nil {
		k.t.Fatal(err)
	}
	return got.ID
}

const bothUp = "main/web=running* main/api=running*"

func TestGroupStartsContainers(t *testing.T) {
	root, main, _ := shop(t)
	k, _, did := docked(t, nil, root, crate{Name: "shop-db", Image: "postgres:18", State: "exited", Slow: 3})
	id := k.addShop(main)
	g := k.supplied("網站", id, registry.Need{Engine: "docker", Name: "shop-db"})
	k.until("看得到 container", 10*time.Second, func() bool { return k.supply("shop-db").State == "stopped" })

	k.send("POST", "group/"+g+"/start", nil)
	k.until("先啟動 container", 10*time.Second, func() bool { return strings.Join(did(), "|") == "start shop-db" })
	if s, x := k.server("shop", "web"), k.supply("shop-db"); !s.Waiting || s.For != "container（shop-db）" || !x.Waiting || x.For != "" {
		t.Errorf("健康檢查還沒通過，伺服器要等，得到 %+v 和 %+v", s, x)
	}
	k.until("都開好", 20*time.Second, func() bool { return k.states() == bothUp })
	if x := k.supply("shop-db"); x.State != "running" || x.Waiting {
		t.Errorf("得到 %+v", x)
	}
	if err := k.ask("POST", "group/"+g+"/start", nil, nil); err == nil || !strings.Contains(err.Error(), "都已在執行") {
		t.Errorf("都在跑了要說，得到 %v", err)
	}

	k.send("POST", "stop", map[string]any{"project": id})
	k.until("伺服器停了", 10*time.Second, func() bool { return k.states() == "" })
	if x, list := k.supply("shop-db"), k.state().Groups; x.State != "running" || !list[0].Open {
		t.Errorf("只停止專案時 container 照樣執行，群組也還開著，得到 %+v", x)
	}
	k.send("POST", "group/"+g+"/stop", nil)
	if got := strings.Join(did(), "|"); got != "start shop-db|stop shop-db" || k.supply("shop-db").State != "stopped" || k.state().Groups[0].Open {
		t.Errorf("停止群組時一起停，得到 %s", got)
	}

	k.send("POST", "start", map[string]any{"project": id})
	k.until("只開自己", 15*time.Second, func() bool { return k.states() == bothUp })
	if got := did(); len(got) != 2 {
		t.Errorf("專案沒有選群組，不能動 container，得到 %v", got)
	}
	k.send("POST", "stop", map[string]any{"project": id})
	k.edit(func(p *registry.Project) { p.Group = g })
	k.send("POST", "start", map[string]any{"project": id})
	k.until("選了群組就一起開", 15*time.Second, func() bool { return k.states() == bothUp && k.supply("shop-db").State == "running" })
}

// 啟動失敗時後面的先等。可以重試，在別的地方打開了也會繼續。
func TestGroupContainerFails(t *testing.T) {
	root, main, _ := shop(t)
	const busy = "Bind for 0.0.0.0:5432 failed: port is already allocated"
	k, change, did := docked(t, nil, root, crate{Name: "shop-db", State: "exited", Broken: busy})
	id := k.addShop(main)
	db := registry.Need{Engine: "docker", Name: "shop-db"}
	g := k.supplied("網站", id, db)
	start := func() {
		t.Helper()
		k.send("POST", "group/"+g+"/start", nil)
		k.until("說明原因，後面的等著", 10*time.Second, func() bool {
			web := k.server("shop", "web")
			return strings.HasSuffix(k.supply("shop-db").Wrong, busy) && web.Stuck && web.For == "container（shop-db）"
		})
	}
	stop := func() {
		t.Helper()
		k.send("POST", "group/"+g+"/stop", nil)
		k.until("全部停止", 10*time.Second, func() bool { return k.states() == "" })
	}
	start()
	lines, _ := k.happened(0)
	if text := strings.Join(lines, "\n"); strings.Count(text, "container shop-db 啟動失敗") != 1 || strings.Contains(text, "停止") {
		t.Errorf("事件寫一次就好：\n%s", text)
	}
	change(func(all map[string]*crate) { all["shop-db"].Broken = "" })
	k.send("POST", "container/start", db)
	k.until("重試之後繼續", 15*time.Second, func() bool { return k.states() == bothUp && k.supply("shop-db").Wrong == "" })
	stop()

	change(func(all map[string]*crate) { all["shop-db"].Broken = busy })
	start()
	change(func(all map[string]*crate) { all["shop-db"].Broken = ""; all["shop-db"].open() })
	k.until("在別的地方打開了", 15*time.Second, func() bool { return k.states() == bothUp && k.supply("shop-db").Wrong == "" })
	change(func(all map[string]*crate) { all["shop-db"].Broken = busy })
	stop()

	start()
	k.send("DELETE", "failure/"+k.supply("shop-db").Job, nil)
	k.until("關閉失敗訊息之後繼續", 15*time.Second, func() bool { return k.states() == bothUp })
	stop()

	// 被 compose down 刪掉了，記得 compose 檔就重新建立
	file := filepath.Join(main, "compose.yaml")
	put(t, file, "services: {}")
	change(func(all map[string]*crate) { delete(all, "shop-db") })
	k.send("POST", "group/"+g+"/start", nil)
	k.until("不見了要說明", 10*time.Second, func() bool { return strings.Contains(k.supply("shop-db").Wrong, "找不到 container shop-db") })
	stop()
	k.send("DELETE", "group/"+g, nil)
	g = k.supplied("網站", id, registry.Need{Engine: "docker", Name: "shop-db", File: file, Project: "shop", Service: "db"})
	k.send("POST", "group/"+g+"/start", nil)
	k.until("重新建立之後開好", 15*time.Second, func() bool { return k.states() == bothUp })
	if got := did(); got[len(got)-1] != "compose -f "+file+" -p shop up -d db" {
		t.Errorf("得到 %q", got)
	}
}

// 一直沒有通過健康檢查的，等到時間到就先啟動後面的，log 要說為什麼。
func TestGroupContainerTooSlow(t *testing.T) {
	root, main, _ := shop(t)
	k, _, _ := docked(t, nil, root, crate{Name: "shop-db", State: "exited", Slow: 1000})
	k.send("PUT", "settings", map[string]string{"startWait": "10s"})
	id := k.addShop(main)
	g := k.supplied("網站", id, registry.Need{Engine: "docker", Name: "shop-db"})
	k.send("POST", "group/"+g+"/start", nil)
	k.until("先啟動", 25*time.Second, func() bool { return k.states() == bothUp })
	if text := k.serverLog(id, "web"); !strings.Contains(text, "等待 container（shop-db）就緒") || !strings.Contains(text, "container（shop-db）超過 10 秒仍未就緒，先啟動") {
		t.Errorf("log 要說為什麼先啟動：\n%s", text)
	}
	if x := k.supply("shop-db"); x.State != "starting" || x.Waiting {
		t.Errorf("得到 %+v", x)
	}
}

// 一啟動就當掉的馬上說明，不用等到時間到。
func TestGroupContainerCrash(t *testing.T) {
	k, _, _ := docked(t, nil, t.TempDir(), crate{Name: "shop-db", State: "exited", Status: "Exited (0) 2 hours ago", Ends: "Exited (1) 1 second ago"})
	g := k.supplied("資料庫", "", registry.Need{Engine: "docker", Name: "shop-db"})
	k.send("POST", "group/"+g+"/start", nil)
	k.until("說明原因", 10*time.Second, func() bool { return strings.HasSuffix(k.supply("shop-db").Wrong, "已自行結束，結束代碼 1") })
}

// compose 檔裡常有跑完就結束的，例如建立資料表，不能一直等它。
func TestGroupComposeOneShot(t *testing.T) {
	root, main, _ := shop(t)
	file := filepath.Join(main, "compose.yaml")
	put(t, file, "services: {}")
	k, _, did := docked(t, nil, root,
		crate{Name: "shop-db", State: "exited", Status: "Exited (0) 2 hours ago", File: file},
		crate{Name: "shop-seed", State: "exited", Status: "Exited (0) 2 hours ago", File: file, Ends: "Exited (0) 1 second ago"},
		crate{Name: "shop-old", State: "exited", Status: "Exited (137) 2 days ago", File: file, Left: true},
		crate{Name: "shop-run-1", State: "exited", Status: "Exited (1) 1 second ago", File: file, Left: true, Oneoff: "True"})
	id := k.addShop(main)
	g := k.supplied("網站", id, registry.Need{Engine: "docker", File: file})
	k.send("POST", "group/"+g+"/start", nil)
	k.until("開好", 15*time.Second, func() bool { return k.states() == bothUp })
	if got := strings.Join(did(), "|"); got != "compose -f "+file+" up -d" {
		t.Errorf("整個 compose 檔一起啟動，得到 %s", got)
	}
}

// 兩個群組共用的，兩個都停了才停。一個選整個 compose、另一個只選其中一個時也一樣。
func TestGroupsShareContainers(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yaml")
	k, _, did := docked(t, nil, t.TempDir(),
		crate{Name: "shop-db", State: "running", File: file, Project: "infra", Service: "db"},
		crate{Name: "shop-web", State: "running", File: file, Project: "infra", Service: "web"},
		crate{Name: "shop-cache", State: "exited"})
	k.supplied("沒有啟動過", "", registry.Need{Engine: "docker", Name: "shop-web", File: file, Project: "infra", Service: "web"}) // 不能因此擋住別的群組
	site := k.supplied("網站", "", registry.Need{Engine: "docker", File: file, Project: "infra"}, registry.Need{Engine: "docker", Name: "shop-cache"})
	admin := k.supplied("後台", "", registry.Need{Engine: "docker", Name: "shop-db", File: file, Project: "infra", Service: "db"})
	k.send("POST", "group/"+site+"/start", nil)
	k.until("開好", 10*time.Second, func() bool { return k.supply("shop-cache").State == "running" })
	k.ask("POST", "group/"+admin+"/start", nil, nil) // 已經在跑，還是算開著
	var got struct {
		Kept []struct{ Project, Group string }
	}
	if err := k.ask("POST", "group/"+site+"/stop", nil, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Kept) != 1 || got.Kept[0].Project != "infra" || got.Kept[0].Group != "後台" {
		t.Errorf("要說為什麼留著，得到 %+v", got)
	}
	k.send("POST", "group/"+admin+"/stop", nil)
	list := did()
	slices.Sort(list)
	if got := strings.Join(list, "|"); got != "start shop-cache|stop shop-cache|stop shop-db|stop shop-web" {
		t.Errorf("得到 %s", got)
	}
}

// 恢復時照順序，container 也一起開。伺服器都個別停掉的群組不用恢復。
func TestReopenContainers(t *testing.T) {
	root, main, _ := shop(t)
	folder, says := engines(t)
	says("docker", "")
	says("podman", "fail")
	file := filepath.Join(folder, "crates.json")
	set := func(state string) {
		b, _ := json.Marshal(map[string]crate{"shop-db": {Name: "shop-db", State: state}, "shop-cache": {Name: "shop-cache", State: state}})
		put(t, file, string(b))
	}
	set("exited")
	_, run := sessions(t, root, func(o *control.Options) {
		o.Engines, o.OnlyContainers, o.Container = []string{"docker", "podman"}, "shop-", "devdomain"
	})
	up := func(k *kit, names ...string) func() bool {
		return func() bool {
			return !slices.ContainsFunc(names, func(n string) bool { return k.supply(n).State != "running" })
		}
	}
	var id string
	run(func(k *kit) {
		id = k.addShop(main)
		site, only := k.supplied("網站", id, registry.Need{Engine: "docker", Name: "shop-db"}), k.supplied("快取", "", registry.Need{Engine: "docker", Name: "shop-cache"})
		k.send("POST", "group/"+site+"/start", nil)
		k.send("POST", "group/"+only+"/start", nil)
		k.until("開好", 20*time.Second, func() bool { return k.states() == bothUp && up(k, "shop-db", "shop-cache")() })
	})
	set("exited") // 重開機之後都停著
	run(func(k *kit) {
		k.until("恢復", 20*time.Second, func() bool { return k.states() == bothUp && up(k, "shop-db", "shop-cache")() })
		k.send("POST", "stop", map[string]any{"project": id})
		k.until("停了", 10*time.Second, func() bool { return k.states() == "" })
	})
	set("exited")
	run(func(k *kit) {
		k.until("只有 container 的照樣恢復", 15*time.Second, up(k, "shop-cache"))
		k.quiet("伺服器停掉了")
		if up(k, "shop-db")() {
			t.Error("伺服器都停掉的群組，不用開 container")
		}
	})
}

// 從 DevDomain 停掉的網站要馬上顯示停了，而且留在清單上才能再啟動。
func TestStoppedContainerStays(t *testing.T) {
	k, change, _ := docked(t, nil, t.TempDir(), crate{Name: "shop-web", Image: "nginx", State: "running"})
	web := website(t, "web")
	row := ran("id-shop-web", "shop-web", portOn(web.Listener.Addr(), 80))
	folder, _, _ := strings.Cut(os.Getenv("PATH"), string(os.PathListSeparator)) // docked 把假的指令放在最前面
	docker := func(text string) { put(t, filepath.Join(folder, "docker.txt"), text) }
	docker(row)
	k.watch(true, map[string]any{"containerKeep": "0s", "askAfter": "2s"})
	k.until("出現", 8*time.Second, func() bool { return k.containers() == "shop-web.localhost true" })
	act := func(action string) {
		t.Helper()
		k.send("POST", "container/"+action, map[string]string{"engine": "docker", "name": "shop-web"})
	}

	docker("")
	act("stop")
	if got := k.containers(); got != "shop-web.localhost false" {
		t.Errorf("停掉之後得到 %q", got)
	}
	time.Sleep(3 * time.Second)
	if got := k.containers(); got != "shop-web.localhost false" {
		t.Errorf("要一直留著，得到 %q", got)
	}
	docker(row)
	act("start")
	if got := k.containers(); got != "shop-web.localhost true" {
		t.Errorf("啟動之後得到 %q", got)
	}
	docker("")
	act("stop")
	change(func(all map[string]*crate) { delete(all, "shop-web") })
	k.until("刪掉的就不留", 5*time.Second, func() bool { return k.containers() == "" })
}

// 一個 compose 專案整組啟動和停止，不用先存在專案的設定裡。
func TestBundleActions(t *testing.T) {
	file, other := filepath.Join(t.TempDir(), "compose.yaml"), filepath.Join(t.TempDir(), "compose.yaml")
	k, _, did := docked(t, nil, t.TempDir(),
		crate{Name: "shop-db", State: "exited", Ports: "0.0.0.0:5432->5432/tcp", File: file, Project: "infra", Service: "db"},
		crate{Name: "shop-web", State: "exited", Ports: "0.0.0.0:9229->9229/tcp, 0.0.0.0:8080->80/tcp", File: file, Project: "infra", Service: "web"},
		crate{Name: "shop-two", State: "exited", File: file, Project: "infra-two", Service: "db"}, // 同一個檔案，用別的專案名稱開的
		crate{Name: "shop-far", State: "exited", File: other, Project: "infra", Service: "db"})
	act := func(action string, n registry.Need) error { return k.ask("POST", "container/"+action, n, nil) }
	bundle := registry.Need{Engine: "docker", File: file, Project: "infra"}
	for _, action := range []string{"start", "stop"} {
		if err := act(action, bundle); err != nil {
			t.Errorf("%s：%v", action, err)
		}
	}
	if got := strings.Join(did(), "|"); got != "start shop-db shop-web|stop shop-db shop-web" {
		t.Errorf("一次交給 docker，只有這一組的，得到 %s", got)
	}
	for _, bad := range []registry.Need{{Engine: "docker", File: filepath.Join(t.TempDir(), "compose.yaml")}, {Engine: "docker", File: file, Project: "nope"}, {Engine: "docker"}} {
		if act("start", bad) == nil {
			t.Errorf("清單上沒有的不能執行：%+v", bad)
		}
	}
	var got struct{ Containers []registry.Crate }
	if err := k.ask("GET", "containers", nil, &got); err != nil {
		t.Fatal(err)
	}
	web := map[string]int{}
	for _, c := range got.Containers {
		web[c.Name] = c.Web
	}
	if web["shop-web"] != 8080 || web["shop-db"] != 0 {
		t.Errorf("像網站的 port 是 %v，資料庫不算", web)
	}
	if lines, _ := k.happened(0); !strings.Contains(strings.Join(lines, "\n"), "啟動 container infra") { // 寫得出是哪一組
		t.Errorf("事件是 %v", lines)
	}
}

// podman 太忙、沒有回應時，照樣列出上次看到的，並說明沒有回應，不能當成都不見了。
func TestSilentEngine(t *testing.T) {
	k, _, _ := docked(t, nil, t.TempDir(), crate{Name: "shop-db", State: "running"})
	k.send("PUT", "settings", map[string]string{"containerWait": "1s", "containerEvery": "2s"})
	see := func() (got view.Crates) {
		t.Helper()
		if err := k.ask("GET", "containers", nil, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := see(); len(got.Containers) != 1 || len(got.Lost) != 0 {
		t.Fatalf("得到 %+v", got) // podman 沒有開，但是也沒有用到，不用說
	}
	stuck := filepath.Join(fakeFolder(), "stuck")
	put(t, stuck, "")
	k.until("說明沒有回應", 15*time.Second, func() bool { return len(see().Lost) == 1 })
	if got := see(); !got.Lost[0].Silent || got.Lost[0].Engine != "docker" || got.Lost[0].Why != "超過 1 秒沒有回應" || len(got.Containers) != 1 || got.Containers[0].State != "running" || len(got.Engines) != 0 {
		t.Errorf("得到 %+v", got)
	}
	os.Remove(stuck)
	k.until("恢復", 15*time.Second, func() bool {
		got := see()
		return len(got.Lost) == 0 && len(got.Engines) == 1 && len(got.Containers) == 1
	})

	// 用到的那一個沒有開時也要說。沒有清單可以留，不能說是還沒建立
	k.supplied("快取", "", registry.Need{Engine: "podman", Name: "shop-cache"})
	k.until("說連不上", 10*time.Second, func() bool {
		got := see()
		return len(got.Lost) == 1 && got.Lost[0].Engine == "podman" && !got.Lost[0].Silent
	})
	if x := k.supply("shop-cache"); x.State != "" {
		t.Errorf("不知道在不在，得到 %+v", x)
	}
}

// 自己也列出來，但是不管怎麼要求都不能操作。
func TestOwnContainer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yaml")
	k, _, did := docked(t, func(o *control.Options) { o.Container = "shop-devdomain" }, t.TempDir(),
		crate{Name: "shop-devdomain", State: "running", File: file, Project: "devdomain", Service: "devdomain"},
		crate{Name: "shop-db", State: "exited"})
	if own, other := k.crate("shop-devdomain"), k.crate("shop-db"); !own.Own || other.Own {
		t.Errorf("得到 %+v %+v", own, other)
	}
	for _, n := range []registry.Need{{Engine: "docker", Name: "shop-devdomain"}, {Engine: "docker", File: file, Project: "devdomain"}, {Engine: "docker", File: file}} {
		for _, action := range []string{"start", "stop", "restart", "remove"} {
			if err := k.ask("POST", "container/"+action, n, nil); err == nil || !strings.Contains(err.Error(), "無法在此操作") {
				t.Errorf("%s %+v 要拒絕，得到 %v", action, n, err)
			}
		}
	}
	for _, n := range []registry.Need{{Engine: "docker", Name: "shop-devdomain"}, {Engine: "docker", File: file, Project: "devdomain"}} {
		if err := k.ask("POST", "group", registry.Group{Name: "自己", Containers: []registry.Supply{{Need: n}}}, nil); err == nil || !strings.Contains(err.Error(), "無法在此操作") {
			t.Errorf("不能放進群組，停止時會把自己關掉，得到 %v", err)
		}
	}
	if got := strings.Join(did(), "|"); got != "" {
		t.Errorf("不能執行任何指令，得到 %s", got)
	}
	var log struct{ Text string }
	if err := k.ask("GET", "container/log?engine=docker&name=shop-devdomain", nil, &log); err != nil || log.Text == "" {
		t.Errorf("log 看得到：%q %v", log.Text, err)
	}
}

// crate 是清單上的某一個。
func (k *kit) crate(name string) registry.Crate {
	k.t.Helper()
	var got struct{ Containers []registry.Crate }
	if err := k.ask("GET", "containers", nil, &got); err != nil {
		k.t.Fatal(err)
	}
	for _, c := range got.Containers {
		if c.Name == name {
			return c
		}
	}
	return registry.Crate{}
}

func TestRemoveContainers(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yaml")
	k, _, did := docked(t, nil, t.TempDir(),
		crate{Name: "shop-db", State: "exited", File: file, Project: "infra", Volume: "infra_db"},
		crate{Name: "shop-web", State: "exited", File: file, Project: "infra", Volume: "shared"},
		crate{Name: "shop-cache", State: "running", Volume: "shared"})
	remove := func(n registry.Need, volumes ...string) error {
		return k.ask("POST", "container/remove", map[string]any{"engine": n.Engine, "name": n.Name, "file": n.File, "project": n.Project, "volumes": volumes}, nil)
	}
	bundle := registry.Need{Engine: "docker", File: file, Project: "infra"}
	var got struct{ Volumes []containers.Volume }
	if err := k.ask("GET", "container/volumes?"+url.Values{"engine": {"docker"}, "file": {file}, "project": {"infra"}}.Encode(), nil, &got); err != nil {
		t.Fatal(err)
	}
	if want := []containers.Volume{{Name: "infra_db", Path: "/data", Users: []string{}}, {Name: "shared", Path: "/data", Users: []string{"shop-cache"}}}; !reflect.DeepEqual(got.Volumes, want) {
		t.Errorf("要寫出別人也在用，對應到電腦資料夾的不列，得到 %+v", got.Volumes)
	}
	for what, err := range map[string]error{
		"還在執行的":             remove(registry.Need{Engine: "docker", Name: "shop-cache"}),
		"別人也在用的 volume":     remove(bundle, "shared"),
		"不是這幾個 container 的": remove(bundle, "other_data"),
	} {
		if err == nil {
			t.Errorf("%s不能刪", what)
		}
	}
	if got := strings.Join(did(), "|"); got != "" {
		t.Errorf("拒絕時什麼都不能刪，得到 %s", got)
	}
	if err := remove(bundle, "infra_db"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(did(), "|"); got != "rm shop-db shop-web|volume rm infra_db|network rm infra_default" {
		t.Errorf("得到 %s", got)
	}
	if lines, _ := k.happened(0); !strings.Contains(strings.Join(lines, "\n"), "remove 刪除 container infra 和 volume infra_db") {
		t.Errorf("事件是 %v", lines)
	}
	if c := k.crate("shop-db"); c.Name != "" {
		t.Errorf("清單上還有 %+v", c)
	}
}

// 網域接到的 container 停著時，提示頁要寫出是哪一個。
func TestStoppedContainerBehindDomain(t *testing.T) {
	port := freeport.Pick(t)
	k, _, _ := docked(t, nil, t.TempDir(), crate{Name: "shop-web", State: "exited", Ports: fmt.Sprintf("0.0.0.0:%d->80/tcp", port)})
	detail := func(port int) string {
		t.Helper()
		req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(k.o.Port)+"/", nil)
		req.Host = "shop.localhost"
		req.Header.Set(control.ToHeader, control.To{Port: port}.String())
		token, _ := k.o.ReadToken(false)
		req.Header.Set(control.TokenHeader, token)
		req.Header.Set("Sec-Fetch-Dest", "document")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Header.Get("X-DevDomain-Detail")
	}
	if got := detail(port); got != "container shop-web 未執行" {
		t.Errorf("得到 %q", got)
	}
	if got := detail(freeport.Pick(t)); got != "" {
		t.Errorf("跟 container 無關的不用寫，得到 %q", got)
	}
}

// 登入 Windows 時打開：以 Windows 的設定為準，使用者在別的地方拿掉的，畫面要跟著變。
func TestLoginSetting(t *testing.T) {
	k := serve(t, t.TempDir(), func(o *control.Options) { o.LoginKey, o.Container = `Software\DevDomain-test\setting`, "devdomain" })
	entry := login.For(k.o.LoginKey, "", "devdomain")
	t.Cleanup(func() { exec.Command("reg.exe", "delete", `HKCU\Software\DevDomain-test\setting`, "/f").Run() }) // 別的系統沒有這個指令，不影響
	s := k.state()
	if s.CanLogin != login.Supported || s.Settings.Login {
		t.Fatalf("得到 %v %v", s.CanLogin, s.Settings.Login)
	}
	if !login.Supported {
		return
	}
	k.send("PUT", "settings", map[string]any{"login": true})
	if !k.state().Settings.Login || !entry.On() {
		t.Error("打開之後 Windows 也要有")
	}
	k.send("PUT", "settings", map[string]any{"reopen": true})
	if !entry.On() {
		t.Error("沒有提到這一項的，不能順手關掉")
	}
	entry.Set(false)
	if k.state().Settings.Login {
		t.Error("在別的地方拿掉的，要顯示關閉")
	}
}

func TestContainerActions(t *testing.T) {
	k, _, did := docked(t, nil, t.TempDir(), crate{Name: "shop-web", Image: "nginx", State: "running", Ports: "0.0.0.0:8080->80/tcp"}, crate{Name: "secret", State: "running"})
	var got struct {
		Containers []struct {
			Name, State string
			Ports       []int
		}
	}
	if err := k.ask("GET", "containers", nil, &got); err != nil || len(got.Containers) != 1 || got.Containers[0].State != "running" || got.Containers[0].Ports[0] != 8080 {
		t.Errorf("得到 %+v %v", got, err)
	}
	act := func(action, name string) error {
		return k.ask("POST", "container/"+action, map[string]string{"engine": "docker", "name": name}, nil)
	}
	for _, action := range []string{"stop", "start", "restart"} {
		if err := act(action, "shop-web"); err != nil {
			t.Errorf("%s：%v", action, err)
		}
	}
	if s := strings.Join(did(), "|"); s != "stop shop-web|start shop-web|restart shop-web" {
		t.Errorf("執行了 %s", s)
	}
	if act("rm", "shop-web") == nil || act("stop", "nope") == nil || act("stop", "secret") == nil || act("stop", "--all") == nil {
		t.Error("沒有的動作、不在清單上的名稱都不能執行")
	}
	var log struct{ Text string }
	if err := k.ask("GET", "container/log?engine=docker&name=shop-web", nil, &log); err != nil || !strings.Contains(log.Text, "log of shop-web") {
		t.Errorf("log 是 %q %v", log.Text, err)
	}
	k.want(0, []string{"container"}, "shop-web", "nginx", "● 執行中")
	k.want(0, []string{"container", "stop", "shop-web"}, "已停止 shop-web")
	k.want(0, []string{"container"}, "○ 未執行")
	k.want(0, []string{"container", "logs", "shop-web"}, "log of shop-web")
	k.want(1, []string{"container", "start", "nope"}, "找不到 container nope")
	k.want(2, []string{"container", "prune", "shop-web"}, "用法")
}

// podman 的服務讀不到 log 之後，要閒置幾秒才會換新的。log 視窗和清單一直問的話，就永遠不會好。
func TestLogRecovers(t *testing.T) {
	defer func(old time.Duration) { podmanRest = old }(podmanRest)
	podmanRest = 1500 * time.Millisecond
	k, _, _ := docked(t, nil, t.TempDir(), crate{Name: "shop-web", State: "running"})
	read := func() (string, error) {
		var log struct{ Text string }
		err := k.ask("GET", "container/log?engine=docker&name=shop-web", nil, &log)
		return log.Text, err
	}
	if _, err := read(); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(filepath.SplitList(os.Getenv("PATH"))[0], "unreadable"), "")
	if _, err := read(); err == nil || !strings.Contains(err.Error(), "暫時讀不到 log") {
		t.Fatalf("要說暫時讀不到，得到 %v", err)
	}
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		k.ask("GET", "containers", nil, nil)
		k.ask("GET", "containers/usage", nil, nil)
		if text, err := read(); err == nil && strings.Contains(text, "log of shop-web") {
			break
		} else if time.Now().After(end) {
			t.Fatalf("畫面一直開著也要自己恢復，得到 %q %v", text, err)
		}
	}
	if k.crate("shop-web").State != "running" {
		t.Error("沒有問的那幾秒，清單要照樣看得到")
	}
}
