package host

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devdomain/internal/host/control"
)

// WSL 搭配 Docker Desktop 時，docker 說的位址在另一台虛擬機裡，不能因為這樣就整個開不起來。
func TestListenSkipsOtherMachines(t *testing.T) {
	k := serve(t, t.TempDir(), func(o *control.Options) { o.Listen = []string{"127.0.0.1", "203.0.113.7"} })
	if len(k.state().Projects) != 0 {
		t.Error("要連得到")
	}
}

// 在 macOS 上，DevDomain 關掉的時候常常正在開 ps，那一份還拿著剛關掉的 port。
func TestListenWaitsForRelease(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 開別的程式時不會把 port 帶過去")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	o := control.Options{Port: port, Listen: []string{"127.0.0.1"}}
	began := time.Now()
	if _, err := listen(&o); err == nil || !strings.Contains(err.Error(), strconv.Itoa(port)) {
		t.Errorf("一直有人佔著時要說是哪個 port：%v", err)
	}
	if took := time.Since(began); took > 3*releaseWait {
		t.Errorf("等了 %v 才說", took)
	}
	time.AfterFunc(releaseWait/4, func() { l.Close() })
	out, err := listen(&o)
	if err != nil {
		t.Fatalf("等一下就會放開的，要打得開：%v", err)
	}
	out[0].Close()
}

// 用一般使用者執行的 podman，container 只連得到這台電腦對外的位址。
func TestListenOutward(t *testing.T) {
	ip := outward()
	if ip == nil {
		t.Skip("這台電腦沒有網路")
	}
	k := serve(t, t.TempDir(), func(o *control.Options) { o.Outward = true })
	res, err := http.Get("http://" + net.JoinHostPort(ip.String(), strconv.Itoa(k.o.Port)) + "/")
	if err != nil {
		t.Fatalf("自己連自己要通：%v", err)
	}
	res.Body.Close()
}

func TestOnlySelf(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var allowed atomic.Bool
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }))
	s.Listener.Close()
	s.Listener = onlySelf{l, func(net.IP) bool { return allowed.Load() }}
	s.Start()
	defer s.Close()
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	if _, err := client.Get(s.URL); err == nil {
		t.Error("別台電腦連進來要馬上斷線")
	}
	allowed.Store(true)
	if _, err := client.Get(s.URL); err != nil {
		t.Errorf("擋掉一個之後，自己的還是要通：%v", err)
	}
	if !onThis(net.ParseIP("127.0.0.1")) || onThis(net.ParseIP("203.0.113.7")) {
		t.Error("分不出是不是這台電腦")
	}
}
