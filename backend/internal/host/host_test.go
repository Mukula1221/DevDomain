package host

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"devdomain/internal/host/command"
	"devdomain/internal/host/control"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/view"
	"devdomain/internal/testkit/freeport"
)

// 測試執行檔重新啟動自己，當成真的開發 server。
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "hold" {
		os.Exit(runner.Hold(os.Args[2:]))
	}
	if len(os.Args) == 2 && os.Args[1] == "serve" { // Start 會把自己放到背景，測試時的自己就是測試執行檔
		o, err := control.OptionsFromEnv("0.0.0")
		if err == nil {
			err = Serve(context.Background(), o)
		}
		if err != nil {
			panic(err)
		}
		return
	}
	if len(os.Args) > 1 && slices.Contains([]string{"ps", "inspect", "start", "stop", "restart", "logs", "compose", "rm", "volume", "network", "exec", "stats"}, os.Args[1]) {
		fakeEngine()
		return
	}
	if len(os.Args) > 1 && slices.Contains([]string{"-d", "-l"}, os.Args[1]) {
		fakeWSL()
		return
	}
	mode := os.Getenv("HOST_HELPER")
	if mode == "" {
		os.Exit(m.Run())
	}
	if mode == "many" { // 像是 npm run dev 一次開好幾個程式，每個都有自己的 port
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "HOST_HELPER=http", "HOST_LABEL=extra")
		if err := child.Start(); err != nil {
			panic(err)
		}
		extra, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("EXTRA_PORT")) // 自己也多開一個，號碼比較小
		if err != nil {
			panic(err)
		}
		go http.Serve(extra, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "extra") }))
		time.Sleep(500 * time.Millisecond) // 真正的 server 比較晚開好
	}
	for gate := os.Getenv("HOST_GATE"); gate != ""; time.Sleep(50 * time.Millisecond) { // 有這個檔案才開好
		if _, err := os.Stat(gate); err == nil {
			break
		}
	}
	port := "0"
	if mode == "given" || mode == "many" { // 開在 DevDomain 給的 port
		port = os.Getenv("PORT")
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		panic(err)
	}
	fmt.Println(l.Addr().(*net.TCPAddr).Port)
	switch mode {
	case "http", "given", "many":
		panic(http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/port" {
				fmt.Fprint(w, l.Addr().(*net.TCPAddr).Port)
				return
			}
			fmt.Fprint(w, os.Getenv("HOST_LABEL"), " ", r.URL.Path)
		})))
	case "tcp":
		for {
			c, err := l.Accept()
			if err != nil {
				panic(err)
			}
			fmt.Fprint(c, "hello\n")
			c.Close()
		}
	case "once": // 像測試用的假主機，只接一個連線就結束
		c, err := l.Accept()
		if err != nil {
			panic(err)
		}
		fmt.Fprint(c, "hello\n")
		c.Close()
	}
}

type child struct {
	pid, port int
	kill      func()
}

func launch(t *testing.T, mode, dir, label string) child {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env, cmd.Dir = append(os.Environ(), "HOST_HELPER="+mode, "HOST_LABEL="+label), dir
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	c := child{pid: cmd.Process.Pid, kill: func() { cmd.Process.Kill(); <-exited }}
	t.Cleanup(c.kill)
	line, err := bufio.NewReader(out).ReadString('\n')
	go func() { cmd.Wait(); close(exited) }()
	if err != nil {
		t.Fatal(err)
	}
	if c.port, err = strconv.Atoi(strings.TrimSpace(line)); err != nil {
		t.Fatal(err)
	}
	return c
}

// shop 是有一個 worktree 的專案，前端和後端各一個資料夾。
func shop(t *testing.T) (root, main, branch string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, branch = filepath.Join(root, "shop"), filepath.Join(root, "shop.worktrees", "fix-cart")
	for file, body := range map[string]string{
		"shop/.git/HEAD":                           "ref: refs/heads/develop\n",
		"shop/web/package.json":                    `{"dependencies":{"vite":"8"}}`,
		"shop/api/Shop.Api.csproj":                 "",
		"shop/.git/worktrees/fix-cart/HEAD":        "ref: refs/heads/fix/cart\n",
		"shop/.git/worktrees/fix-cart/gitdir":      filepath.ToSlash(root) + "/shop.worktrees/fix-cart/.git\n",
		"shop.worktrees/fix-cart/.git":             "gitdir: ../../shop/.git/worktrees/fix-cart\n",
		"shop.worktrees/fix-cart/web/package.json": `{"dependencies":{"vite":"8"}}`,
	} {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, main, branch
}

type kit struct {
	t *testing.T
	o control.Options

	unseen string // happened 不列出這個身分做的事
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// alive 是程式還在不在。不能用 scan.Started，在 macOS 上不會真的去查。
func alive(pid int) bool { _, err := scan.Inspect(pid); return err == nil }

var httpsPort = 443

func serve(t *testing.T, only string, change ...func(*control.Options)) *kit {
	t.Helper()
	k := &kit{t: t, o: control.Options{Dir: t.TempDir(), Version: "0.0.0", Only: only, Port: freeport.Pick(t), HTTPSPort: httpsPort, UIPort: 8900, Listen: []string{"127.0.0.1"}}}
	for _, f := range change {
		f(&k.o)
	}
	// 新的 port 要等多久才去問，有另外的測試。其他測試不用等
	if err := os.WriteFile(k.o.Path("projects.json"), []byte(`{"schema":1,"settings":{"askAfter":"0s"},"projects":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stop := k.boot()
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
	return k
}

const bootWait = 5 * time.Second

// boot 打開 DevDomain，等到可以用。回傳的用來關掉，等它收乾淨。
// 打不開時要說得出原因：提早結束的是什麼錯誤，一直沒有回應的卡在哪裡。
func (k *kit) boot() (stop func() error) {
	k.t.Helper()
	ctx, cancel := context.WithCancel(k.t.Context())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, k.o) }()
	// 卡在開好 port、還不會回答的時候，問一次就會一直等，所以詢問也要有時間限制
	asking, enough := context.WithTimeout(ctx, bootWait)
	defer enough()
	var why error
	for asking.Err() == nil {
		if _, why = control.Local(k.o).State(asking); why == nil {
			return func() error { cancel(); return <-done }
		}
		select {
		case err := <-done:
			cancel()
			k.t.Fatalf("DevDomain 打開之後馬上結束：%v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	stacks := make([]byte, 1<<20)
	stacks = stacks[:runtime.Stack(stacks, true)]
	cancel()
	k.t.Fatalf("DevDomain 打開 %v 之後沒有回應：%v\n%s", bootWait, why, stacks)
	return nil
}

func (k *kit) until(what string, within time.Duration, ok func() bool) {
	k.t.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	k.t.Fatalf("等不到%s", what)
}

func (k *kit) state() view.State {
	k.t.Helper()
	s, err := control.Local(k.o).State(k.t.Context())
	if err != nil {
		k.t.Fatal(err)
	}
	return s
}

func (k *kit) get(host, path string) string {
	k.t.Helper()
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(k.o.Port)+path, nil)
	req.Host = host
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		k.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return strings.TrimSpace(string(b))
}

func (k *kit) run(args ...string) (code int, out, failed string) {
	var a, b bytes.Buffer
	code = command.Run(args, k.o, strings.NewReader(""), &a, &b)
	return code, a.String(), b.String()
}

func TestDetect(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	c := launch(t, "http", filepath.Join(main, "web"), "front")
	k.until("專案出現", 4*time.Second, func() bool { return k.get("shop.localhost", "/a") == "front /a" })
	s := k.state()
	if len(s.Projects) != 1 || s.Projects[0].Name != "shop" || s.Projects[0].Copies[0].Branch != "develop" || s.Version != "0.0.0" {
		t.Errorf("狀態不對：%+v", s)
	}
	// 檢查間隔拉長，確定是馬上發現 server 結束，不是等到下一次檢查
	if err := control.Local(k.o).Call(t.Context(), "PUT", "settings", map[string]string{"checkEvery": "1m", "rememberAfter": "0s"}, nil); err != nil {
		t.Fatal(err)
	}
	c.kill()
	k.until("專案停掉", time.Second, func() bool { return strings.Contains(k.get("shop.localhost", "/"), "未執行") })
}

func TestNotHTTP(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	launch(t, "tcp", filepath.Join(main, "web"), "")
	launch(t, "http", filepath.Join(main, "api"), "back")
	k.until("後端出現", 4*time.Second, func() bool { return len(k.state().Projects) == 1 })
	time.Sleep(300 * time.Millisecond)
	if servers := k.state().Projects[0].Servers; len(servers) != 1 || servers[0].Path != "api" {
		t.Errorf("不是網站的 port 不能列出來：%+v", servers)
	}
}

// 測試用的假主機、等瀏覽器登入的工具，常常只接一次連線。先被 DevDomain 連走的話，真正要連的就連不進去。
func TestNewPortIsLeftAlone(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	k.send("PUT", "settings", map[string]string{"checkEvery": "200ms", "askAfter": "1m"})
	c := launch(t, "once", filepath.Join(main, "web"), "")
	time.Sleep(time.Second) // 讓 DevDomain 至少檢查過一次
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(c.port), time.Second)
	if err != nil {
		t.Fatalf("唯一一次連線被用掉了：%v", err)
	}
	defer conn.Close()
	if b, _ := io.ReadAll(conn); string(b) != "hello\n" {
		t.Errorf("得到 %q", b)
	}
}

// 測試常常會開假的主機，不是網站。已經在清單上的、用 devdomain run 開的照舊。
func TestTestServersAreIgnored(t *testing.T) {
	root, main, _ := shop(t)
	folder := filepath.Join(main, "tests", "Fake")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "Fake.csproj"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	k := serve(t, root)
	k.send("PUT", "settings", map[string]string{"rememberAfter": "0s", "checkEvery": "200ms", "askAfter": "0s"})
	fake := launch(t, "once", folder, "")
	launch(t, "http", filepath.Join(main, "web"), "front")
	k.until("前端出現", 5*time.Second, func() bool { return len(k.state().Projects) == 1 })
	time.Sleep(500 * time.Millisecond)
	if servers := k.shop().Servers; len(servers) != 1 || servers[0].Path != "web" {
		t.Errorf("測試程式不能列出來：%+v", servers)
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(fake.port), time.Second)
	if err != nil {
		t.Fatalf("連都不能去連，唯一一次連線被用掉了：%v", err)
	}
	conn.Close()

	given := launch(t, "http", folder, "fake")
	k.send("POST", "attach", map[string]any{"pid": given.pid, "port": given.port, "folder": folder})
	k.until("自己指定的要接上", 5*time.Second, func() bool { return len(k.shop().Servers) == 2 })
	given.kill()
	k.until("停止", 5*time.Second, func() bool { return !strings.Contains(k.states(), "Fake") })
	launch(t, "http", folder, "fake")
	k.until("已經在清單上的照舊", 5*time.Second, func() bool { return strings.Contains(k.states(), "main/tests/Fake=running") })
}

func TestNewPortAppearsOnceItStays(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	// 檢查間隔拉長，確定是時間到了自己去問，不是等到下一次檢查。存設定會馬上檢查一次
	settings := map[string]string{"checkEvery": "1m", "askAfter": "1s"}
	k.send("PUT", "settings", settings)
	before := time.Now()
	launch(t, "http", filepath.Join(main, "web"), "front")
	k.send("PUT", "settings", settings)
	k.until("專案出現", 5*time.Second, func() bool { return k.get("shop.localhost", "/") == "front /" })
	if waited := time.Since(before); waited < time.Second {
		t.Errorf("才開了 %v 就去問了", waited)
	}
}

func TestControlNeedsToken(t *testing.T) {
	k := serve(t, t.TempDir())
	for _, token := range []string{"", "wrong"} {
		req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(k.o.Port)+control.Path+"state", nil)
		if token != "" {
			req.Header.Set(control.TokenHeader, token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("token 是 %q 時得到 %d", token, res.StatusCode)
		}
	}
}

// 自己新增的網域由 Caddy 說要接到哪裡。沒有帶 token 的不能算數，不然惡意網站可以借這裡連到任何 port。
func TestToNeedsToken(t *testing.T) {
	k := serve(t, t.TempDir())
	secret := launch(t, "http", t.TempDir(), "secret")
	token, err := k.o.ReadToken(false)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(token string) string {
		t.Helper()
		req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(k.o.Port)+"/x", nil)
		req.Host = "evil.test"
		req.Header.Set(control.ToHeader, control.To{Port: secret.port}.String())
		req.Header.Set(control.TokenHeader, token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	for _, wrong := range []string{"", "wrong"} {
		if got := ask(wrong); strings.Contains(got, "secret") {
			t.Errorf("token 是 %q 卻連得到：%q", wrong, got)
		}
	}
	if got := ask(token); got != "secret /x" {
		t.Errorf("Caddy 送來的要接過去，得到 %q", got)
	}
	var got control.Reach
	if err := control.Local(k.o).Call(t.Context(), "POST", "reach", control.Reach{Ports: []int{secret.port, freeport.Pick(t)}}, &got); err != nil || len(got.Ports) != 1 || got.Ports[0] != secret.port {
		t.Errorf("連得到的是 %v %v", got, err)
	}
}

func TestStop(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	// 一出現就記住，停掉之後才看得到還有沒有列著
	if err := control.Local(k.o).Call(t.Context(), "PUT", "settings", map[string]string{"rememberAfter": "0s", "askAfter": "0s"}, nil); err != nil {
		t.Fatal(err)
	}
	c := launch(t, "http", filepath.Join(main, "web"), "front")
	k.until("專案出現", 4*time.Second, func() bool { return len(k.state().Projects) == 1 })
	var body struct{ Message string }
	if err := control.Local(k.o).Call(t.Context(), "POST", "stop", map[string]any{"pid": os.Getpid()}, &body); err == nil {
		t.Fatal("不在清單上的程式不能停")
	}
	if err := control.Local(k.o).Call(t.Context(), "POST", "stop", map[string]any{"project": k.state().Projects[0].ID, "copy": "main"}, nil); err != nil {
		t.Fatal(err)
	}
	if n := len(k.state().Projects[0].Copies); n != 0 {
		t.Errorf("停掉之後還列著 %d 份", n)
	}
	if conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(c.port), time.Second); err == nil {
		conn.Close()
		t.Error("server 還在跑")
	}
}

func TestCommand(t *testing.T) {
	root, main, branch := shop(t)
	k := serve(t, root)
	front := launch(t, "http", filepath.Join(main, "web"), "main")
	launch(t, "http", filepath.Join(main, "api"), "api")
	k.until("主資料夾出現", 4*time.Second, func() bool {
		return k.get("api.shop.localhost", "/") == "api /" && k.get("shop.localhost", "/") == "main /"
	})
	launch(t, "http", filepath.Join(branch, "web"), "branch")
	k.until("分支出現", 4*time.Second, func() bool { return k.get("shop-fix-cart.localhost", "/") == "branch /" })

	code, out, _ := k.run("server")
	for _, want := range []string{"shop", "● 主資料夾", "○ fix-cart", "develop", "fix/cart", "web " + strconv.Itoa(front.port) + "、api ", "https://shop.localhost", "https://shop-fix-cart.localhost"} {
		if !strings.Contains(out, want) {
			t.Errorf("沒有印出 %q：\n%s", want, out)
		}
	}
	if code != 0 {
		t.Errorf("結束代碼是 %d", code)
	}
	if code, out, failed := k.run("server", "use", "shop", "fix-cart"); code != 0 || !strings.Contains(out, "已切換到 fix-cart。") {
		t.Errorf("切換沒有成功：%d %s %s", code, out, failed)
	}
	if got := k.get("shop.localhost", "/"); got != "branch /" {
		t.Errorf("切換之後接到 %q", got)
	}
	if code, _, _ := k.run("server", "use", "shop"); code != 0 || k.get("shop.localhost", "/") != "main /" {
		t.Error("不寫分支要換回主資料夾")
	}
	for want, args := range map[string][]string{
		"主資料夾、fix-cart": {"server", "use", "shop", "nope"},
		"目前有：shop":      {"server", "use", "nope"},
		"用法：":           {"server", "nope"},
		"redirect":      {"server", "edit", "shop", "nope=1"},
		"port 必須介於":     {"server", "edit", "shop", "port=0"},
	} {
		if code, _, failed := k.run(args...); code == 0 || !strings.Contains(failed, want) {
			t.Errorf("%v 要說明 %q，得到 %d %q", args, want, code, failed)
		}
	}
	port := strconv.Itoa(freeport.Pick(t))
	if code, _, failed := k.run("server", "edit", "shop", "name=store", "redirect=on", "api.name=backend", "api.port="+port); code != 0 {
		t.Fatalf("改不了設定：%s", failed)
	}
	p := k.state().Projects[0]
	if p.Name != "store" || !p.Redirect || k.get("backend.store.localhost", "/") != "api /" {
		t.Errorf("設定沒有改到：%+v", p.Project)
	}
	if _, out, _ := k.run("server", "edit", "store"); !strings.Contains(out, "backend.port") || !strings.Contains(out, port) {
		t.Errorf("不寫參數要列出目前的值：\n%s", out)
	}
	if code, _, failed := k.run("server", "edit", "store", "backend.env=A=1", "backend.env=B=x=y", "backend.env=A="); code != 0 || k.state().Projects[0].Servers[1].Env != "B=x=y" {
		t.Errorf("環境變數一次改一個：%d %s %+v", code, failed, k.state().Projects[0].Servers[1])
	}
	if code, _, failed := k.run("server", "edit", "store", "env=JAVA_HOME"); code == 0 || !strings.Contains(failed, "env=名稱=內容") {
		t.Errorf("寫錯要說明怎麼寫：%d %s", code, failed)
	}
	if code, _, failed := k.run("server", "stop", "store", "fix-cart"); code == 0 || !strings.Contains(failed, "未停止") {
		t.Errorf("沒有回答 y 就不能停：%d %s", code, failed)
	}
	if code, _, failed := k.run("server", "stop", "store", "fix-cart", "--yes"); code != 0 {
		t.Errorf("停不掉：%s", failed)
	}
	if n := len(k.state().Projects[0].Copies); n != 1 {
		t.Errorf("還有 %d 份在跑，要剩 1 份", n)
	}
	if code, _, failed := k.run("server", "rm", "store"); code == 0 || !strings.Contains(failed, "執行中") {
		t.Errorf("還在跑的移除了也會馬上出現，要說明：%d %s", code, failed)
	}
	k.run("server", "stop", "store", "--yes")
	if code, _, failed := k.run("server", "rm", "store"); code != 0 || len(k.state().Projects) != 0 {
		t.Errorf("沒有移除：%d %s", code, failed)
	}
}

func TestCommandWhenNotRunning(t *testing.T) {
	k := &kit{t: t, o: control.Options{Dir: t.TempDir(), Port: freeport.Pick(t)}}
	if code, _, failed := k.run("server"); code == 0 || !strings.Contains(failed, "devdomain up") {
		t.Errorf("要說明怎麼開起來：%d %q", code, failed)
	}
}

func TestShownCommand(t *testing.T) {
	for command, want := range map[string]string{
		`"C:\Program Files\dotnet\dotnet.exe" Shop.dll --urls http://127.0.0.1:5000`: "dotnet Shop.dll --urls http://127.0.0.1:5000",
		"/usr/bin/dotnet Shop.dll --Db:Password=abc --port 1":                        "dotnet Shop.dll --Db:Password=*** --port 1",
		"dotnet x.dll --api-key abc":                                                 "dotnet x.dll --api-key ***",
		"dotnet":                                                                     "dotnet",
	} {
		if got := shown(scan.Process{Name: "dotnet", Command: command}); got != want {
			t.Errorf("得到 %q，要的是 %q", got, want)
		}
	}
}

func TestStartInBackground(t *testing.T) {
	dir, port := t.TempDir(), freeport.Pick(t)
	options := func(httpsPort int, uiPort string) control.Options {
		t.Setenv("DEVDOMAIN_HOST_DIR", dir)
		t.Setenv("DEVDOMAIN_HOST_ONLY", dir)
		t.Setenv("DEVDOMAIN_HOST_PORT", strconv.Itoa(port))
		t.Setenv("DEVDOMAIN_HTTPS_PORT", strconv.Itoa(httpsPort))
		t.Setenv("DEVDOMAIN_UI_PORT", uiPort)
		o, err := control.OptionsFromEnv("0.0.0")
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	o := options(443, "8900")
	t.Cleanup(func() {
		if err := Stop(o); err != nil {
			t.Error(err)
		}
	})
	started := func() int64 {
		t.Helper()
		s, err := control.Local(o).State(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return s.Started
	}
	if err := Start(o); err != nil {
		t.Fatal(err)
	}
	first := started()
	if err := Start(o); err != nil || started() != first {
		t.Errorf("已經在跑就不用再開一次：%v", err)
	}
	if err := Start(options(8443, "8900")); err != nil || started() == first {
		t.Errorf("換了 port 要重開才會生效：%v", err)
	}
	second := started()
	if err := Start(options(8443, "")); err != nil || started() == second { // 換成 cmd 版，沒有管理畫面
		t.Errorf("管理畫面不一樣也要重開，不然小圖示會打開舊的：%v", err)
	}
	for _, wait := range []time.Duration{0, 1200 * time.Millisecond} { // 馬上就要有，舊的收尾比較慢也不能刪到新的
		time.Sleep(wait)
		if _, err := os.Stat(o.InfoFile()); err != nil {
			t.Errorf("記著開在哪個 port 的檔案不見了，之後會找不到它：%v", err)
		}
	}
	port = freeport.Pick(t)
	o = options(8443, "")
	if err := Start(o); err != nil || control.Local(o).Address != "127.0.0.1:"+strconv.Itoa(port) {
		t.Errorf("自己的 port 換了也要重開：%v %s", err, control.Local(o).Address)
	}
}

func TestOneAtATime(t *testing.T) {
	k := serve(t, t.TempDir())
	if err := Serve(t.Context(), k.o); err == nil {
		t.Error("同一個 port 開了兩次")
	}
	if b, err := os.ReadFile(filepath.Join(k.o.Dir, "token")); err != nil || len(strings.TrimSpace(string(b))) < 20 {
		t.Errorf("token 太短或不見了：%q %v", b, err)
	}
	if b, err := json.Marshal(k.state()); err != nil || strings.Contains(string(b), "null") {
		t.Errorf("空的清單要是 []，網頁才不用另外處理：%s", b)
	}
}
