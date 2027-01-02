package cli

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/host/control"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
	"devdomain/internal/testkit/freeport"
	"devdomain/lang"
)

// openEdge 用真的 Edge 當成電腦上的 devdomain-host。
func openEdge(t *testing.T) (*shell, *edge.Edge) {
	s := open(t, nil)
	e, err := edge.New(edge.Options{Dir: t.TempDir(), Listen: []string{"127.0.0.1"}, Retry: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	mux := http.NewServeMux()
	mux.HandleFunc(control.Path+"state", func(w http.ResponseWriter, _ *http.Request) { reply.JSON(w, 200, view.State{Version: "0.0.0"}) })
	h := http.StripPrefix(strings.TrimSuffix(control.Path, "/"), e.Handler(func(r *http.Request) lang.Code { return lang.Code(r.Header.Get(control.LangHeader)) }))
	for _, path := range edge.Paths {
		mux.Handle(control.Path+path, h)
	}
	host := httptest.NewServer(mux)
	t.Cleanup(host.Close)
	s.app.Engine.HostPort, s.app.Engine.HostToken = testkit.PortOf(t, host.URL), "secret"
	return s, e
}

// echo 收到什麼就送回什麼。
func echo(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(c, "hi")
			c.Close()
		}
	}()
	return strings.Replace(l.Addr().String(), "127.0.0.1", "localhost", 1)
}

func TestPortCommands(t *testing.T) {
	s, e := openEdge(t)
	contains(t, s.ok("port"), "尚無 port 轉送", "devdomain port add")
	db, port := echo(t), fmt.Sprint(freeport.Pick(t))
	contains(t, s.ok("port", "add", port, db, "name=測試資料庫", "dialTimeout=2s"), "已新增測試資料庫", "localhost:"+port, db)
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+port, time.Second)
	if err != nil {
		t.Fatalf("新增完就要連得到：%v", err)
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 2)
	c.Read(buf)
	c.Close()
	if string(buf) != "hi" {
		t.Errorf("得到 %q", buf)
	}
	contains(t, s.ok("port"), "● 正常", "localhost:"+port, db, "測試資料庫")

	contains(t, s.ok("port", "edit", port), "dialTimeout", "2s", "可用的值：first、round_robin、random、least_conn、ip_hash", "可用的值：off、on、postgres")
	contains(t, s.ok("port", "edit", "測試資料庫", "delay=5ms", "targets="+db+",db.internal:5432"), "已修改測試資料庫")
	f, err := s.app.Engine.Forward(port)
	if err != nil || f.Options.Delay != "5ms" || len(f.Targets) != 2 {
		t.Errorf("得到 %+v %v", f, err)
	}
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if d, _ := e.Forward(f.ID); len(d.Recent) > 0 && !d.Recent[0].Open {
			break
		} else if time.Now().After(end) {
			t.Fatal("沒有記下連線")
		}
	}
	contains(t, s.ok("port", "show", port), "測試資料庫", "目標", "db.internal:5432", "最近的連線", "127.0.0.1:", "2 B")

	s.ok("port", "pause", port)
	contains(t, s.ok("port"), "○ 已暫停")
	if _, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 300*time.Millisecond); err == nil {
		t.Error("暫停之後不能還連得到")
	}
	contains(t, s.ok("port", "start", port), "已啟動測試資料庫")
	contains(t, s.ok("port", "rm", port), "已刪除測試資料庫", "restore 2")
	contains(t, s.ok("port"), "尚無 port 轉送")
}

// 匯入的檔案可能是別人給的，轉送要看過才開。
func TestImportPorts(t *testing.T) {
	s, _ := openEdge(t)
	port := fmt.Sprint(freeport.Pick(t))
	s.ok("port", "add", port, "db.internal:5432", "name=測試資料庫")
	exported := s.ok("export")
	if _, out, _ := s.run(exported, "import"); !strings.Contains(out, "已匯入 1 筆 port 轉送") || strings.Contains(out, "暫停") {
		t.Errorf("跟現在一樣的照舊：%s", out)
	}
	s.ok("port", "rm", port)
	_, out, _ := s.run(exported, "import", "--add")
	contains(t, out, "已匯入 1 筆 port 轉送", "測試資料庫已暫停", "devdomain port start")
	contains(t, s.ok("port"), "○ 已暫停")
	contains(t, s.ok("port", "start", port), "已啟動測試資料庫")
}

func TestPortMistakes(t *testing.T) {
	s, _ := openEdge(t)
	s.fails(2, "用法：devdomain port", "port", "fly")
	s.fails(2, "請指定 port 和目標", "port", "add", "5433")
	s.fails(2, "請指定 port 或名稱", "port", "rm")
	s.fails(1, "尚無 port 轉送", "port", "rm", "5433")
	s.fails(1, "port 必須是數字", "port", "add", "abc", "db.internal:5432")
	s.fails(1, "目標必須包含 port", "port", "add", "5433", "db.internal")
	port := fmt.Sprint(freeport.Pick(t))
	s.ok("port", "add", port, "db.internal:5432")
	s.fails(1, port+" 已由「localhost:"+port+"」使用", "port", "add", port, "other.internal:5432")
	s.fails(1, "tls 僅接受 off、on、postgres", "port", "edit", port, "tls=maybe")
	s.fails(1, "目前有：localhost:"+port, "port", "pause", "nope")

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	busy := fmt.Sprint(taken.Addr().(*net.TCPAddr).Port)
	contains(t, s.ok("port", "add", busy, "db.internal:5432"), "被其他程式佔用")
	contains(t, s.ok("port"), "○ 無法啟動", "被其他程式佔用")
}

func TestPortWhenHostIsDown(t *testing.T) {
	s, _ := openEdge(t)
	s.app.Engine.HostPort = freeport.Pick(t)
	port := fmt.Sprint(freeport.Pick(t))
	contains(t, s.ok("port", "add", port, "db.internal:5432"), "已新增", "devdomain-host 未執行", "devdomain up")
	contains(t, s.ok("port"), "○ 無法取得狀態", "devdomain-host 未執行")
}

// 每一個參數都要能用指令改，而且改完讀回來是一樣的。
func TestEveryPortParameterCanBeSet(t *testing.T) {
	s, _ := openEdge(t)
	port := fmt.Sprint(freeport.Pick(t))
	s.ok("port", "add", port, "db.internal:5432")
	values := map[string]string{
		"name": "新名字", "protocol": "tcp", "port": port, "targets": "db.internal:5432,localhost:5433", "shares": "localhost:5433=3", "balance": "ip_hash", "retryAfter": "20s", "dialTimeout": "9s", "idleTimeout": "1h", "maxConns": "5",
		"delay": "100ms", "allow": "127.0.0.0/8,10.0.0.0/8", "proxyProtocol": "v2", "tls": "postgres", "certDomain": "db.localhost", "targetTLS": "on", "verifyTarget": "off", "ssh": "me@bastion:2222",
	}
	f, err := s.app.Engine.Forward(port)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"port", "edit", port}
	for _, p := range forwardParams(&f) {
		if _, ok := values[p.name]; !ok {
			t.Errorf("測試漏了參數 %s", p.name)
		}
	}
	for k, v := range values {
		args = append(args, k+"="+v)
	}
	s.ok(args...)
	f, _ = s.app.Engine.Forward(port)
	for _, p := range forwardParams(&f) {
		if p.String() != values[p.name] {
			t.Errorf("%s 讀回來是 %q，要的是 %q", p.name, p.String(), values[p.name])
		}
	}
	var _ config.Forward = f
}
