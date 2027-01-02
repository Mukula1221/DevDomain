package host

import (
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/config"
	"devdomain/internal/edge"
	"devdomain/internal/edge/mailbox"
	"devdomain/internal/host/control"
	"devdomain/internal/host/runner"
	"devdomain/internal/host/scan"
	"devdomain/internal/host/view"
	"devdomain/lang"
)

// openEdge 準備轉送和收信。上次收到的設定會馬上恢復，不用等 container 開好。
func (a *agent) openEdge() error {
	hosts := []string{"127.0.0.1", "::1"}
	for _, h := range a.o.Listen { // 直接在 Linux 上裝 Docker 時，有些 server 只開在橋接網路的位址
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	a.mail = make(chan []mailbox.Letter)
	e, err := edge.New(edge.Options{
		Dir: a.o.Dir, Save: true, Listen: hosts[:2], Hosts: func() []string { return hosts }, Who: a.holder,
		SSH: func(args []string) *exec.Cmd { return leashed(exe, args) },
		Arrived: func(list []mailbox.Letter) {
			select {
			case a.mail <- list: // 圖示還沒放好時會先等一下
			case <-a.ctx.Done():
			}
		},
	})
	if err != nil {
		return err
	}
	a.edge = e
	a.registry.Holder = e.Holds
	return nil
}

// deliver 在收到信時跳通知，直到 ctx 結束。
func (c *corner) deliver(mail <-chan []mailbox.Letter) {
	for {
		select {
		case <-c.ctx.Done():
			return
		case list := <-mail:
			c.delivered(list)
		}
	}
}

func (c *corner) delivered(list []mailbox.Letter) {
	subject := func(l mailbox.Letter) *lang.Text {
		if l.Subject == "" {
			return lang.T("無標題")
		}
		return lang.Raw(l.Subject)
	}
	path, last := "/mail", list[len(list)-1]
	title, text := c.say("收到{n}封信件", len(list)), view.Join(list, subject).In(c.own())
	if len(list) == 1 {
		path += "/" + strconv.Itoa(last.ID)
		title, text = subject(last).In(c.own()), c.say("寄給{to}", lang.Join(last.To))
	}
	if c.o.UIPort == 0 {
		c.icon.Notify(title, text+"\n"+c.say("檢視內容：{command}", "devdomain mail show "+strconv.Itoa(last.ID)), nil)
		return
	}
	c.icon.Notify(title, text, func() { c.open(c.page() + path) })
}

// leashed 用這台電腦的 ssh。金鑰、設定檔、認得哪些主機，都跟使用者自己打指令一樣。
func leashed(exe string, args []string) *exec.Cmd {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return &exec.Cmd{Path: "ssh", Err: exec.ErrNotFound}
	}
	cmd := exec.Command(exe, append([]string{"leash", ssh}, args...)...)
	runner.Hide(cmd)
	return cmd
}

// serveEdge 把轉送和信件的 API 掛上去。外面已經檢查過 token 了。
func (a *agent) serveEdge(api *http.ServeMux) {
	h := http.StripPrefix(strings.TrimSuffix(control.Path, "/"), a.edge.Handler(a.speaks))
	for _, path := range edge.Paths {
		api.HandleFunc(control.Path+path, func(w http.ResponseWriter, r *http.Request) {
			a.remember(r)
			h.ServeHTTP(w, r)
		})
	}
}

// publishers 是替 container 對外開 port 的程式。
var publishers = regexp.MustCompile(`(?i)^(gvproxy|wslrelay|com\.docker\.|docker-proxy|vpnkit|podman|rootlessport|slirp4netns|pasta)`)

func programName(name string) *lang.Text {
	switch {
	case name == "":
		return lang.T("其他程式")
	case publishers.MatchString(name):
		return lang.T("container（{name}）", name)
	}
	return lang.Raw(name)
}

// reachesLocalhost 是開在這個位址的，連 localhost 會不會連到。
func reachesLocalhost(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsUnspecified()
}

// holder 是誰開著這個 port，沒有人是 nil。
func (a *agent) holder(protocol string, port int) *lang.Text {
	if protocol != config.UDP { // WSL 用鏡像網路時，Windows 的清單裡沒有 container 開的 port
		if name := a.registry.ContainerOn(port); name != nil {
			return name
		}
	}
	look := scan.Sockets
	if protocol == config.UDP {
		look = scan.Datagrams
	}
	sockets, err := look()
	if err != nil {
		return nil // 查不到就直接開開看，開不起來時一樣會說
	}
	for _, s := range sockets {
		if int(s.Addr.Port()) != port || !reachesLocalhost(s.Addr.Addr()) {
			continue
		}
		if s.PID == os.Getpid() { // 已經替某個專案拿著了
			if name := a.registry.UsualOf(port); name != "" {
				return lang.T("專案{name}｜佔用 port 的", name)
			}
			continue
		}
		p, _ := scan.Inspect(s.PID) // 別的使用者開的查不到名稱
		return programName(p.Name)
	}
	return nil
}
