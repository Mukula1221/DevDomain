// Package host 是在使用者電腦上跑的 devdomain-host：認出開發 server，讓網域自動接上。
package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"devdomain/internal/fsutil"
	"devdomain/internal/host/gate"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/scan"
)

type Options struct {
	Dir       string // 放設定、token 和記錄的資料夾
	Version   string
	Only      string // 只認這個資料夾底下的專案，給整體測試用，才不會碰到正在用的 server
	Port      int
	HTTPSPort int
	UIPort    int // 管理畫面，cmd 版沒有，是 0
	Listen    []string
}

// OptionsFromEnv 讀環境變數。沒有指定資料夾時，用執行檔所在的資料夾。
func OptionsFromEnv(version string) (Options, error) {
	o := Options{Version: version, Dir: os.Getenv("DEVDOMAIN_HOST_DIR"), Only: os.Getenv("DEVDOMAIN_HOST_ONLY"), Listen: []string{"127.0.0.1"}}
	if o.Dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return o, err
		}
		o.Dir = filepath.Dir(exe)
	}
	if v := os.Getenv("DEVDOMAIN_HOST_LISTEN"); v != "" {
		o.Listen = strings.Split(v, ",")
	}
	for _, x := range []struct {
		name     string
		fallback int
		into     *int
	}{{"DEVDOMAIN_HOST_PORT", 8901, &o.Port}, {"DEVDOMAIN_HTTPS_PORT", 443, &o.HTTPSPort}, {"DEVDOMAIN_UI_PORT", 0, &o.UIPort}} {
		*x.into = x.fallback
		if v := os.Getenv(x.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				return o, fmt.Errorf("%s=%s 不是正確的 port", x.name, v)
			}
			*x.into = n
		}
	}
	return o, nil
}

func (o Options) path(name string) string { return filepath.Join(o.Dir, name) }

// command 是在這台電腦上執行 devdomain 的寫法，任何資料夾都能用。用斜線是因為 Git Bash 會吃掉反斜線。
func (o Options) command() string {
	name := "devdomain.sh"
	if runtime.GOOS == "windows" {
		name = "devdomain.cmd"
	}
	file := filepath.Join(filepath.Dir(o.Dir), name)
	if _, err := os.Stat(file); err != nil {
		return "devdomain" // host 放在別的地方，用安裝時加的指令
	}
	if file = filepath.ToSlash(file); strings.Contains(file, " ") {
		return `"` + file + `"`
	}
	return file
}

// readToken 讀指令和管理程式要帶的密碼。第一次會自動產生。
func (o Options) readToken(create bool) (string, error) {
	b, err := os.ReadFile(o.path("token"))
	token := strings.TrimSpace(string(b))
	if err == nil && token != "" {
		return token, nil
	}
	if !create || (err != nil && !errors.Is(err, fs.ErrNotExist)) {
		return "", err
	}
	token = rand.Text()
	return token, fsutil.WriteFile(o.path("token"), []byte(token+"\n"), 0o600)
}

// info 記著背景的程式開在哪個 port，指令才找得到。
type info struct {
	Port int `json:"port"`
}

func (o Options) infoFile() string { return o.path("running.json") }

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, time.Now().Format("01/02 15:04:05 ")+format+"\n", args...)
}

// Serve 會一直執行到 ctx 結束，或有人從 API 叫它停。
func Serve(ctx context.Context, o Options) error {
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return err
	}
	var listeners []net.Listener
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	for _, host := range o.Listen {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(o.Port)))
		if err != nil {
			return fmt.Errorf("port %d 開不起來，可能已經有一個在跑：%w", o.Port, err)
		}
		listeners = append(listeners, l)
	}
	token, err := o.readToken(true)
	if err != nil {
		return fmt.Errorf("token 讀不到：%w", err)
	}
	reg, err := registry.Open(o.path("projects.json"))
	if err != nil {
		return err
	}
	g := gate.New(reg, o.HTTPSPort)
	a := newAgent(ctx, o, reg, g)
	// 開始回應之前就要寫好，不然別人連得到，卻不知道開在哪個 port
	b, err := json.Marshal(info{o.Port})
	if err != nil {
		return err
	}
	if err := fsutil.WriteFile(o.infoFile(), b, 0o600); err != nil {
		return err
	}
	server := &http.Server{Handler: a.handler(token, quit), ReadHeaderTimeout: time.Minute}
	for _, l := range listeners {
		go server.Serve(l)
	}
	logf("devdomain-host %s 開在 port %d", o.Version, o.Port)
	if scan.Elevated() {
		logf("目前是用系統管理員身分在跑")
	}
	c := showIcon(ctx, o)
	go c.watch(a.ended)
	a.run()
	a.runner.Close() // 這些 server 沒有視窗，留著會找不到地方關
	c.icon.Close()
	// 先放掉 port、把連線收乾淨，開發 server 才不會收到斷線錯誤
	g.Close()
	os.Remove(o.infoFile()) // 要在放掉 port 之前。放掉之後新的可能已經開起來，會刪到它的
	shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if server.Shutdown(shutdown) != nil {
		server.Close()
	}
	logf("已經停止")
	return nil
}
