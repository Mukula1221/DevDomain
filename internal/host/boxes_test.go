package host

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/events"
	"devdomain/internal/host/control"
	"devdomain/internal/host/view"
)

// fakeEngine 是假的 docker 和 podman，印出測試寫在檔案裡的內容。
func fakeEngine() {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	b, err := os.ReadFile(strings.TrimSuffix(exe, ".exe") + ".txt")
	switch text := string(b); {
	case err != nil || text == "fail":
		fmt.Fprintln(os.Stderr, "Cannot connect to the Docker daemon")
		os.Exit(1)
	case text == "hang":
		time.Sleep(time.Minute)
	default:
		fmt.Print(text)
	}
}

// engines 放好假的指令，回傳怎麼換掉它們印的內容。
func engines(t *testing.T) (folder string, says func(name, text string)) {
	t.Helper()
	folder = t.TempDir()
	own, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	for _, name := range []string{"docker", "podman"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if _, err := own.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(filepath.Join(folder, name), os.O_CREATE|os.O_WRONLY, 0o755)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(f, own); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
	return folder, func(name, text string) {
		t.Helper()
		file := filepath.Join(folder, name+".txt")
		if err := os.WriteFile(file+".new", []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(file+".new", file); err != nil { // 不能讓正在讀的看到寫一半的
			t.Fatal(err)
		}
	}
}

// ran 是 docker ps 的一行。labels 依序是 compose 的 project、service，和 devdomain 的 domain、port。
func ran(id, name, ports string, labels ...string) string {
	f := [11]string{id, name, "nginx:alpine", ports, "", "", "False"}
	for i, at := range []int{4, 5, 7, 8} {
		if i < len(labels) {
			f[at] = labels[i]
		}
	}
	b, _ := json.Marshal(f)
	return string(b) + "\n"
}

func portOn(address net.Addr, inside int) string {
	return fmt.Sprintf("0.0.0.0:%d->%d/tcp", address.(*net.TCPAddr).Port, inside)
}

func website(t *testing.T, says string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, says, " ", r.Host, r.URL.Path)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// mute 是連得上、但是馬上斷線的 port，container 裡的程式還沒好時就是這樣。ready 之後才開始回答。
func mute(t *testing.T) (l net.Listener, asked *atomic.Int32, ready func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	asked = &atomic.Int32{}
	var up atomic.Bool
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			asked.Add(1)
			if up.Load() {
				c.Read(make([]byte, 1024)) // 還沒讀就關掉的話，Windows 會連回答一起丟掉
				io.WriteString(c, "HTTP/1.1 400 Bad Request\r\nContent-Length: 2\r\nConnection: close\r\n\r\nup")
			}
			c.Close()
		}
	}()
	return l, asked, func() { up.Store(true) }
}

func withContainers(t *testing.T) (*kit, func(name, text string)) {
	t.Helper()
	_, says := engines(t)
	says("docker", "")
	says("podman", "fail") // 沒有開
	k := serve(t, t.TempDir(), func(o *control.Options) {
		o.Engines, o.OnlyContainers, o.Container = []string{"docker", "podman", "no-such-engine"}, "shop-,blog,devdomain", "devdomain"
	})
	return k, says
}

func (k *kit) watch(on bool, more map[string]any) {
	k.t.Helper()
	s := map[string]any{"askAfter": "0s", "containers": on, "containerEvery": "2s"}
	for name, value := range more {
		s[name] = value
	}
	k.send("PUT", "settings", s)
}

func (k *kit) containers() string {
	var out []string
	for _, c := range k.state().Containers {
		out = append(out, fmt.Sprintf("%s %v", c.Domain, c.Running))
	}
	return strings.Join(out, ", ")
}

func TestContainersComeAndGo(t *testing.T) {
	k, says := withContainers(t)
	web, blog := website(t, "web"), website(t, "blog")
	db, asked, _ := mute(t)
	webRow := ran("1", "shop-web-1", portOn(web.Listener.Addr(), 80), "shop", "web")
	says("docker", webRow+ran("2", "shop-db-1", portOn(db.Addr(), 5432), "shop", "db")+ran("3", "devdomain", portOn(web.Listener.Addr(), 8900))+ran("4", "other", portOn(blog.Listener.Addr(), 80)))
	time.Sleep(300 * time.Millisecond)
	if got := k.containers(); got != "" {
		t.Errorf("預設不打開，得到 %s", got)
	}
	k.watch(true, nil)
	k.until("出現", 5*time.Second, func() bool { return k.containers() == "web.shop.localhost true" })
	if got := k.get("web.shop.localhost", "/a"); got != "web web.shop.localhost/a" {
		t.Errorf("打開得到 %q", got)
	}
	c := k.state().Containers[0]
	if c.Name != "shop-web-1" || c.Image != "nginx:alpine" || c.Engine != "docker" || c.Inside != 80 || c.Port != web.Listener.Addr().(*net.TCPAddr).Port {
		t.Errorf("得到 %+v", c)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("資料庫被連了 %d 次", n)
	}

	k.want(0, []string{"server"}, "container：", "shop-web-1", "● 執行中", fmt.Sprint(c.Port), "https://web.shop.localhost")

	// 有人打開還不認得的網域時馬上再看一次。podman 剛剛失敗過，還是會再試
	says("podman", ran("5", "blog", portOn(blog.Listener.Addr(), 3000)))
	k.until("剛開好的", 5*time.Second, func() bool { return strings.HasPrefix(k.get("blog.localhost", "/"), "blog ") })

	says("docker", "")
	k.until("停止", 5*time.Second, func() bool { return k.containers() == "blog.localhost true, web.shop.localhost false" })
	if page, text := k.open("web.shop.localhost"); page != "container" || !strings.Contains(text, "未執行") {
		t.Errorf("停掉的網域得到 %s %q", page, text)
	}
	says("docker", strings.Replace(webRow, `"1"`, `"9"`, 1)) // docker compose up 重新建立
	k.until("換成新的那一個", 5*time.Second, func() bool { return k.containers() == "blog.localhost true, web.shop.localhost true" })
	says("docker", "")
	k.watch(true, map[string]any{"containerKeep": "0s"})
	k.until("停掉就不留", 5*time.Second, func() bool { return k.containers() == "blog.localhost true" })

	// 不在清單上之後，畫面沒有地方可以關掉分享，要自己停
	k.as(events.Web, "POST", "share", view.ShareRequest{Of: view.ContainerKey + "blog.localhost", Domains: []view.ShareDomain{{Host: "blog.localhost"}}, For: time.Hour, Address: "127.0.0.1"})
	if n := len(k.state().Shares); n != 1 {
		t.Fatalf("分享了 %d 個", n)
	}
	k.watch(false, nil)
	k.until("關掉設定", 2*time.Second, func() bool { return k.containers() == "" })
	k.until("停止分享", 2*time.Second, func() bool { return len(k.state().Shares) == 0 })
}

func TestContainerNotReadyYet(t *testing.T) {
	k, says := withContainers(t)
	l, asked, ready := mute(t)
	says("docker", ran("1", "blog", portOn(l.Addr(), 80)))
	k.watch(true, nil)
	k.until("問過了", 5*time.Second, func() bool { return asked.Load() > 0 })
	if got := k.containers(); got != "" {
		t.Errorf("還不知道是不是網站，不能列出來：%s", got)
	}
	ready()
	k.until("好了之後要出現", 10*time.Second, func() bool { return k.containers() == "blog.localhost true" })
	before := asked.Load()
	time.Sleep(2500 * time.Millisecond)
	if now := asked.Load(); now != before {
		t.Errorf("知道是網站之後又問了 %d 次", now-before)
	}
}

// 使用者用標籤指定了，連不是網站的 port 也要說明原因，不能默默不見。
func TestContainerLabels(t *testing.T) {
	k, says := withContainers(t)
	first, second := website(t, "first"), website(t, "second")
	both := portOn(first.Listener.Addr(), 80) + ", " + portOn(second.Listener.Addr(), 8080)
	says("docker", ran("1", "shop-a", both, "", "", "tool", "8080")+ran("2", "shop-b", both, "", "", "a.b.c", "")+ran("3", "shop-c", both, "", "", "", "99"))
	k.watch(true, nil)
	k.until("出現", 5*time.Second, func() bool { return k.containers() == "shop-b.localhost true,  true, tool.localhost true" })
	if a, b := k.get("tool.localhost", "/"), k.get("shop-b.localhost", "/"); a != "second tool.localhost/" || b != "first shop-b.localhost/" {
		t.Errorf("得到 %q %q", a, b)
	}
	notes := map[string]string{}
	for _, c := range k.state().Containers {
		notes[c.Name] = c.Note
	}
	if notes["shop-a"] != "" || !strings.Contains(notes["shop-b"], "a.b.c") || !strings.Contains(notes["shop-c"], "99") {
		t.Errorf("說明是 %v", notes)
	}
}

// 電腦忙的時候 docker 可能很久才回答，不能因為這樣就說全部停了。
func TestEngineDoesNotAnswer(t *testing.T) {
	k, says := withContainers(t)
	web := website(t, "web")
	says("docker", ran("1", "blog", portOn(web.Listener.Addr(), 80)))
	k.watch(true, map[string]any{"containerWait": "1s"})
	k.until("出現", 5*time.Second, func() bool { return k.containers() == "blog.localhost true" })
	says("docker", "hang")
	time.Sleep(2500 * time.Millisecond) // 剛好一次沒有回答
	if got := k.containers(); got != "blog.localhost true" {
		t.Errorf("一次沒有回答，得到 %s", got)
	}
	k.until("一直沒有回答就當作停了", 8*time.Second, func() bool { return k.containers() == "blog.localhost false" })
}

func TestContainersNeedAName(t *testing.T) {
	a := &agent{o: control.Options{Only: "/w", Engines: []string{"docker"}}}
	if got := a.engines(); got != nil {
		t.Errorf("整體測試時沒有說要認哪些，不能去看使用者的：%v", got)
	}
	a.o.OnlyContainers = "dd-"
	if got := a.engines(); len(got) != 1 {
		t.Errorf("得到 %v", got)
	}
}
