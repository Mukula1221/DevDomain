package engine

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/host/control"
	"devdomain/internal/hostaddr"
	"devdomain/internal/release"
	"devdomain/internal/reply"
)

func portOf(t *testing.T, address string) int {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func sites(targets ...[]string) (c config.Config) {
	c = config.Default()
	for _, list := range targets {
		s := config.NewSite()
		s.Targets = list
		c.Sites = append(c.Sites, s)
	}
	config.Normalize(&c)
	return c
}

// 能請 devdomain-host 連的就問它，其他的 container 自己連。
// container 連不到、devdomain-host 說有開的，是伺服器開在 container 到不了的位址，不是還沒開。
// asking 是只會問 devdomain-host 的引擎，沒有 Caddy。
func asking(t *testing.T, port int) *Engine {
	t.Helper()
	dir := t.TempDir()
	return &Engine{Options: Options{DataDir: dir, HostOverride: "127.0.0.1", HostPort: port, HostToken: "secret"}, Release: release.Watch(release.Source{}, "dev", filepath.Join(dir, "release.json"))}
}

func TestReach(t *testing.T) {
	var asked []int
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b control.Reach
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil || r.Header.Get(control.TokenHeader) != "secret" || r.URL.Path != control.Path+"reach" {
			t.Errorf("問法不對：%v %s %v", err, r.URL.Path, r.Header)
		}
		asked = b.Ports
		if !slices.Equal(b.Folders, []string{`C:\gone`, `C:\work`}) {
			t.Errorf("要問電腦上的資料夾，問了 %v", b.Folders)
		}
		reply.JSON(w, http.StatusOK, control.Reach{Ports: []int{5173, 5997}, Folders: []string{`C:\work`}}) // 只開在 ::1，container 自己連不到
	}))
	open, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	direct := open.Addr().(*net.TCPAddr).Port
	e := asking(t, portOf(t, program.URL))
	c := sites([]string{"5173"}, []string{"5999"}, []string{strconv.Itoa(direct), "5998", "5997"}, []string{"https://localhost:" + strconv.Itoa(direct)})
	c.Sites = append(c.Sites, config.NewSite())
	c.Sites[4].Paused, c.Sites[4].Targets = true, []string{"localhost:1"}
	for _, folder := range []string{`C:\work`, `C:\gone`, "docs"} { // docs 在 sites 裡面，container 自己讀得到
		s := config.NewSite()
		s.Type, s.Folder = config.TypeFiles, folder
		c.Sites = append(c.Sites, s)
	}

	got := e.Reach(t.Context(), c)
	want := map[string]string{"localhost:5173": hostaddr.Reachable, "localhost:5999": hostaddr.Refused, "localhost:" + strconv.Itoa(direct): hostaddr.Reachable, "localhost:5998": hostaddr.Refused, "localhost:5997": hostaddr.Hidden, `C:\work`: hostaddr.Reachable, `C:\gone`: hostaddr.Gone}
	for target, state := range want {
		if got[target] != state {
			t.Errorf("%s 得到 %q，要的是 %q", target, got[target], state)
		}
	}
	slices.Sort(asked)
	if ports := slices.Sorted(slices.Values([]int{5173, 5997, 5998, 5999, direct})); len(got) != len(want) || !slices.Equal(asked, ports) {
		t.Errorf("得到 %v，問了 %v，要的是 %v", got, asked, ports)
	}

	program.Close()
	if got := e.Reach(t.Context(), sites([]string{strconv.Itoa(direct)}, []string{"5173"})); got["localhost:"+strconv.Itoa(direct)] != hostaddr.Reachable || got["localhost:5173"] != hostaddr.Refused {
		t.Errorf("devdomain-host 沒開時自己連：%v", got)
	}
}

// devdomain-host 卡住時不能一直等，不然畫面上的狀態就不會再更新。
func TestReachStuck(t *testing.T) {
	askLimit = 100 * time.Millisecond
	defer func() { askLimit = 4 * time.Second }()
	release := make(chan struct{})
	stuck := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer stuck.Close()
	defer close(release)
	e := asking(t, portOf(t, stuck.URL))
	began := time.Now()
	e.Reach(context.Background(), sites([]string{"5999"}))
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("等了 %s", took)
	}
}
