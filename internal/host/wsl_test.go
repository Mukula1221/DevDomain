package host

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/wsl"
)

// linux 是假的 WSL。
type linux struct {
	Up   bool
	Slow int // 打開之後，docker 要問幾次才好
	Asks int // 執行過幾次裡面的指令，列出哪幾個開著的不算
	Held int
}

// fakeWSL 是假的 wsl.exe。狀態存在 linux.json，裡面的 docker 放在 linux 資料夾。
func fakeWSL() {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	folder := filepath.Dir(exe)
	if os.Args[1] == "-l" {
		fmt.Println("wsl: 設定檔中不明的按鍵 '4'")
		change(folder, func(l *linux) {
			if l.Up {
				fmt.Println("Ubuntu\r")
			}
		})
		return
	}
	args := os.Args[6:] // -d Ubuntu --cd / --exec
	inside := filepath.Join(folder, "linux")
	switch args[0] {
	case "cat":
		change(folder, func(l *linux) { l.Held, l.Up = l.Held+1, true })
		ended := make(chan struct{})
		go func() { io.Copy(io.Discard, os.Stdin); close(ended) }()
		for up := true; up; { // WSL 關掉時，接著的也會斷
			select {
			case <-ended:
				up = false
			case <-time.After(100 * time.Millisecond):
				up = change(folder, func(*linux) {}).Up
			}
		}
		change(folder, func(l *linux) { l.Held-- })
	case "docker":
		ready := true
		change(folder, func(l *linux) {
			l.Up = true
			l.Asks++
			if l.Slow > 0 {
				l.Slow, ready = l.Slow-1, false
			}
		})
		if !ready {
			fmt.Fprintln(os.Stderr, "failed to connect to the docker API at unix:///var/run/docker.sock")
			os.Exit(1)
		}
		if args[1] == "ps" && args[2] != "-a" {
			b, _ := os.ReadFile(filepath.Join(inside, "docker.txt"))
			fmt.Print(string(b))
			return
		}
		os.Args = append([]string{"docker"}, args[1:]...)
		actEngine(filepath.Join(inside, "crates.json"), args[1:])
	default:
		fmt.Fprintf(os.Stderr, "<3>WSL (87 - Relay) ERROR: CreateProcessCommon:818: execvpe(%s) failed: No such file or directory\n", args[0])
		os.Exit(1)
	}
}

func change(folder string, work func(*linux)) (now linux) {
	file := filepath.Join(folder, "linux.json")
	defer lockFile(file)()
	b, _ := os.ReadFile(file)
	json.Unmarshal(b, &now)
	work(&now)
	b, _ = json.Marshal(now)
	os.WriteFile(file, b, 0o600)
	return now
}

// withLinux 是裝了一個 WSL 的 Windows，裡面有 docker。這台電腦自己沒有裝 docker。
func withLinux(t *testing.T, root string, start linux, crates ...crate) (k *kit, now func(func(*linux)) linux, inside string) {
	t.Helper()
	folder, says := engines(t)
	says("docker", "")
	says("podman", "fail")
	b, err := os.ReadFile(filepath.Join(folder, engineFile("docker")))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "wsl.exe"), b, 0o755); err != nil {
		t.Fatal(err)
	}
	inside = filepath.Join(folder, "linux")
	all := map[string]*crate{}
	for _, c := range crates {
		all[c.Name] = &c
	}
	b, _ = json.Marshal(all)
	put(t, filepath.Join(inside, "crates.json"), string(b))
	now = func(work func(*linux)) linux { return change(folder, work) }
	now(func(l *linux) { *l = start })
	t.Cleanup(func() { // 假的 wsl.exe 結束之前還會寫一次檔，等它寫完才能刪資料夾
		for range 500 {
			if now(look).Held == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Error("停止之後，讓 WSL 開著的程式要結束")
	})
	k = serve(t, root, func(o *control.Options) {
		o.Engines, o.OnlyContainers, o.Container = []string{"no-such-engine"}, "shop-", "devdomain"
		o.Linuxes = func() []string { return []string{"Ubuntu"} }
	})
	k.send("PUT", "settings", map[string]string{"checkEvery": "200ms", "askAfter": "0s", "containerEvery": "2s"})
	return k, now, inside
}

func look(*linux) {}

// 群組的 container 在 WSL 裡：看狀態不能把它叫醒，啟動群組時才打開，而且要一直開著。
func TestGroupInsideWSL(t *testing.T) {
	root, main, _ := shop(t)
	k, now, inside := withLinux(t, root, linux{Slow: 2}, crate{Name: "shop-db", Image: "postgres:18", State: "exited", Status: "Exited (0) 2 hours ago"})
	g := k.supplied("網站", k.addShop(main), registry.Need{Engine: "docker@Ubuntu", Name: "shop-db"})
	k.until("關著的就是沒有在跑", 5*time.Second, func() bool { return k.supply("shop-db").State == "stopped" })
	time.Sleep(2500 * time.Millisecond)
	if l := now(look); l.Up || l.Asks != 0 {
		t.Fatalf("只是看狀態，不能把 WSL 叫醒：%+v", l)
	}

	k.send("POST", "group/"+g+"/start", nil)
	k.until("開好", 20*time.Second, k.running("shop", "web"))
	b, _ := os.ReadFile(filepath.Join(inside, "did.txt"))
	if string(b) != "start shop-db\n" {
		t.Errorf("執行了 %q", b)
	}
	k.until("狀態更新", 5*time.Second, func() bool { return k.supply("shop-db").State == "running" })
	k.until("接一條連線，WSL 才不會自己關掉", 5*time.Second, func() bool { return now(look).Held == 1 })

	k.send("POST", "container/stop", map[string]string{"engine": "docker@Ubuntu", "name": "shop-db"})
	k.until("沒有東西在跑就放開", 5*time.Second, func() bool { return now(look).Held == 0 })
	// 平常 2 秒問一次。停掉那一刻可能有一次還在路上，所以量的是之後會不會再問
	k.until("沒有東西在跑就不再問，WSL 才關得掉", 25*time.Second, func() bool {
		before := now(look).Asks
		time.Sleep(4500 * time.Millisecond)
		return now(look).Asks == before
	})
	now(func(l *linux) { l.Up = false }) // 自己關掉了
	k.until("關掉之後還是沒有在跑", 5*time.Second, func() bool { return k.supply("shop-db").State == "stopped" })
}

func TestContainersInsideWSL(t *testing.T) {
	k, now, inside := withLinux(t, t.TempDir(), linux{}, crate{Name: "shop-web", Image: "nginx", State: "running", Status: "Up 1 hour"})
	var got struct {
		Containers []registry.Crate
		Engines    []string
		Asleep     []string
	}
	if err := k.ask("GET", "containers", nil, &got); err != nil || len(got.Containers) != 0 || strings.Join(got.Asleep, ",") != "Ubuntu" || now(look).Up {
		t.Errorf("關著的只說是哪一個，不能打開：%+v %v", got, err)
	}
	k.want(0, []string{"container"}, "WSL Ubuntu 未執行")
	if now(look).Up {
		t.Error("列出來不能打開")
	}
	k.want(0, []string{"container", "logs", "shop-web@Ubuntu"}, "log of shop-web") // 寫明是哪一個就是要用
	if err := k.ask("GET", "containers?wake=Ubuntu", nil, &got); err != nil || len(got.Containers) != 1 || got.Containers[0].Engine != "docker@Ubuntu" || len(got.Asleep) != 0 || strings.Join(got.Engines, ",") != "docker@Ubuntu" {
		t.Errorf("使用者要看才打開，得到 %+v %v", got, err)
	}
	if err := k.ask("GET", "containers?wake=other", nil, nil); err == nil {
		t.Error("沒有裝的不能打開")
	}
	if l := now(look); l.Held != 0 {
		t.Error("只是看看，不用讓它一直開著")
	}

	// 裡面的網站也自動有網域
	web := website(t, "web")
	put(t, filepath.Join(inside, "docker.txt"), ran("id-shop-web", "shop-web", portOn(web.Listener.Addr(), 80), "shop", "web"))
	k.watch(true, nil)
	k.until("出現", 8*time.Second, func() bool { return k.containers() == "web.shop.localhost true" })
	if text := k.get("web.shop.localhost", "/a"); text != "web web.shop.localhost/a" {
		t.Errorf("打開得到 %q", text)
	}
	k.until("有網站在跑就讓它開著", 5*time.Second, func() bool { return now(look).Held == 1 })
	k.want(0, []string{"container"}, "shop-web@Ubuntu", "● 執行中")
	k.want(0, []string{"container", "logs", "shop-web@Ubuntu"}, "log of shop-web")

	put(t, filepath.Join(inside, "docker.txt"), "")
	k.until("使用者自己關掉的，不能又把它打開", 20*time.Second, func() bool { // 關掉那一刻可能有一次還在路上
		now(func(l *linux) { l.Up = false })
		time.Sleep(3 * time.Second)
		return !now(look).Up
	})
	k.until("關掉之後網域說沒有在跑", 8*time.Second, func() bool { return k.containers() == "web.shop.localhost false" })
}

// compose 檔在 Windows 的資料夾，要換成裡面看到的位置。
func TestComposeInsideWSL(t *testing.T) {
	root, main, _ := shop(t)
	k, _, inside := withLinux(t, root, linux{Up: true})
	file := filepath.Join(main, "compose.yaml")
	put(t, file, "services: {}")
	g := k.supplied("網站", k.addShop(main), registry.Need{Engine: "docker@Ubuntu", File: file})
	k.send("POST", "group/"+g+"/start", nil)
	k.until("開好", 20*time.Second, k.running("shop", "web"))
	b, _ := os.ReadFile(filepath.Join(inside, "did.txt"))
	if want := "compose -f " + inLinux(file) + " up -d\n"; string(b) != want {
		t.Errorf("得到 %q，要的是 %q", b, want)
	}
	for _, bad := range []string{"docker@", "docker@--shutdown", "docker@Ubuntu;x"} {
		if err := k.ask("POST", "group", registry.Group{Name: "別的", Containers: []registry.Supply{{Need: registry.Need{Engine: bad, Name: "shop-db"}}}}, nil); err == nil {
			t.Errorf("%q 不能存", bad)
		}
	}
}

func inLinux(file string) string { return wsl.Path(file) }

func engineFile(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
