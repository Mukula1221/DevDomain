// Package containers 問使用者電腦上的 docker 和 podman 現在有哪些 container、想要什麼網域。
package containers

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"devdomain/internal/host/project"
	"devdomain/internal/host/runner"
	"devdomain/lang"
)

// Programs 是會去問的指令。
var Programs = []string{"docker", "podman"}

// ErrMissing 是沒有安裝這個指令。
var ErrMissing = errors.New("not installed")

// Port 是 container 對外開的一個 port。
type Port struct {
	Inside  int // container 裡面的
	Outside int
	Hosts   []netip.Addr // 開在這台電腦的哪些位址
}

type Container struct {
	ID, Name, Image string
	Engine          string // docker 或 podman
	Ports           []Port // 照裡面的 port 從小到大

	project, service string // compose 檔裡的名稱
	once             bool   // docker compose run 開的，不是平常那一個
	domain           string // 標籤 devdomain.domain
	port             string // 標籤 devdomain.port
}

// 每個欄位都用 json 印。標籤的內容可能有逗號，用 --format json 的話，docker 會把全部的標籤接成一行，分不開。
// podman 的寫法一樣，欄位的內容也一樣。
const format = `[{{json .ID}},{{json .Names}},{{json .Image}},{{json .Ports}}` +
	`,{{json (.Label "com.docker.compose.project")}},{{json (.Label "com.docker.compose.service")}},{{json (.Label "com.docker.compose.oneoff")}}` +
	`,{{json (.Label "devdomain.domain")}},{{json (.Label "devdomain.port")}},{{json (.Label "devdomain.enable")}},{{json (.Label "org.testcontainers")}}]`

// List 問一個指令現在有哪些在跑的 container。不要的已經拿掉了。
func List(ctx context.Context, program string) ([]Container, error) {
	cmd := exec.CommandContext(ctx, program, "ps", "--no-trunc", "--format", format)
	runner.Hide(cmd)
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, err
	}
	return parse(program, string(out))
}

func parse(program, text string) ([]Container, error) {
	var out []Container
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		var f [11]string
		if err := json.Unmarshal([]byte(line), &f); err != nil {
			return nil, err
		}
		c := Container{ID: f[0], Image: f[2], Engine: program, project: f[4], service: f[5], once: strings.EqualFold(f[6], "true"), domain: f[7], port: strings.TrimSpace(f[8])}
		c.Name, _, _ = strings.Cut(f[1], ",")                         // 用了 docker 的 --link，後面會接著別名
		pause := c.Image == "" && strings.HasSuffix(c.Name, "-infra") // podman 的 pod 用來佔住 port 的，不是使用者開的
		if strings.EqualFold(f[9], "false") || f[10] != "" || pause {
			continue
		}
		c.Ports = ports(f[3])
		out = append(out, c)
	}
	return out, nil
}

// published 是對外開的 port，例如 0.0.0.0:9000-9002->9000-9002/tcp。舊版的 docker 會把 IPv6 寫成 :::80。
var published = regexp.MustCompile(`^(.*):(\d+)(?:-(\d+))?->(\d+)(?:-\d+)?/tcp$`)

// ports 看懂 port 那一欄。沒有對外開的和 udp 的不算。
func ports(text string) (out []Port) {
	for part := range strings.SplitSeq(text, ", ") {
		m := published.FindStringSubmatch(part)
		if m == nil {
			continue
		}
		host, err := netip.ParseAddr(strings.Trim(m[1], "[]"))
		if err != nil {
			continue
		}
		first, _ := strconv.Atoi(m[2]) // 上面已經確認都是數字
		last, _ := strconv.Atoi(m[3])
		inside, _ := strconv.Atoi(m[4])
		for n := first; n <= max(first, last); n++ {
			i := slices.IndexFunc(out, func(p Port) bool { return p.Outside == n })
			if i < 0 {
				out, i = append(out, Port{Inside: inside + n - first, Outside: n}), len(out)
			}
			out[i].Hosts = append(out[i].Hosts, host)
		}
	}
	slices.SortStableFunc(out, func(a, b Port) int { return a.Inside - b.Inside })
	return out
}

// 資料庫和訊息佇列的 port，連過去只會讓它的 log 多一行錯誤。
var notWeb = []int{21, 22, 25, 53, 389, 636, 1433, 1521, 2181, 2379, 2380, 3306, 4222, 5432, 5672, 6379, 6432, 7687, 9042, 9092, 11211, 26257, 27017, 33060}

// Asks 是要去問是不是網站的 port，照順序用第一個是的。使用者用標籤指定了就只有那一個。
func (c Container) Asks() []Port {
	if c.port != "" {
		if i := slices.IndexFunc(c.Ports, func(p Port) bool { return strconv.Itoa(p.Inside) == c.port }); i >= 0 {
			return c.Ports[i : i+1]
		}
		return nil
	}
	return slices.DeleteFunc(slices.Clone(c.Ports), func(p Port) bool { return slices.Contains(notWeb, p.Inside) })
}

var domainRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)?$`)

// Domains 是想要的網域，不含 .localhost，前面的優先。
func (c Container) Domains() (out []string) {
	if c.Chosen() {
		out = append(out, asked(c.domain))
	}
	if c.project != "" && c.service != "" && !c.once {
		out = append(out, project.Slug(c.service)+"."+project.Slug(c.project))
	}
	return append(out, project.Slug(c.Name))
}

// Chosen 是 Domains 的第一個是不是使用者用標籤指定的。
func (c Container) Chosen() bool { return domainRE.MatchString(asked(c.domain)) }

func asked(domain string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".localhost")
}

// Wrong 說明標籤哪裡寫錯，沒有錯是 nil。
func (c Container) Wrong() *lang.Text {
	switch {
	case c.domain != "" && !c.Chosen():
		return lang.T("標籤 devdomain.domain 的「{what}」格式錯誤，格式例如 shop 或 api.shop", c.domain)
	case c.port != "" && len(c.Asks()) == 0:
		return lang.T("標籤 devdomain.port 指定的 {port}未對外開放", c.port)
	}
	return nil
}
