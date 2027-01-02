package containers

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseAll(t *testing.T) {
	text := `["a1","shop-db-1","postgres:18","running","Up 4 days (healthy)","0.0.0.0:5433->5432/tcp, :::5433->5432/tcp","shop","db","C:\\work\\shop\\compose.yaml","","False"]
["a2","cache,shop/cache","redis:8","running","Up 2 seconds (health: starting)","6379/tcp","","","","",""]
["a3","old","nginx","exited","Exited (143) 4 months ago","0.0.0.0:8080->80/tcp, 0.0.0.0:8443->443/tcp","","","","",""]
["a4","sick","nginx","running","Up 1 hour (unhealthy)","","","","","",""]
["a5","new","nginx","created","Created","","","","","",""]
["a7","ryuk","testcontainers/ryuk","running","Up","","","","","true",""]
["a8","6f-infra","","running","Up","","","","","",""]
["a9","shop-web-run-1","nginx","exited","Exited (1) 3 seconds ago","","shop","web","C:\\work\\shop\\compose.yaml","","True"]
["b1","crash","nginx","exited","Exited (1) 3 seconds ago","","","","","",""]
["b2","again","nginx","restarting","Restarting (1) 3 seconds ago","","","","","",""]
`
	got, err := parseAll("docker", text)
	if err != nil {
		t.Fatal(err)
	}
	want := []Status{
		{ID: "a1", Engine: "docker", Name: "shop-db-1", Image: "postgres:18", State: Running, Up: 4 * 86400, Ports: []int{5433}, Project: "shop", Service: "db", File: `C:\work\shop\compose.yaml`},
		{ID: "a2", Engine: "docker", Name: "cache", Image: "redis:8", State: Starting, Up: 2, Ports: []int{}},
		{ID: "a3", Engine: "docker", Name: "old", Image: "nginx", State: Stopped, Ports: []int{8080, 8443}, Web: 8080, Exit: "143"},
		{ID: "a4", Engine: "docker", Name: "sick", Image: "nginx", State: Unhealthy, Up: 3600, Ports: []int{}},
		{ID: "a5", Engine: "docker", Name: "new", Image: "nginx", State: Stopped, Ports: []int{}},
		{ID: "b1", Engine: "docker", Name: "crash", Image: "nginx", State: Stopped, Ports: []int{}, Exit: "1", Just: true},
		{ID: "b2", Engine: "docker", Name: "again", Image: "nginx", State: Starting, Up: 1, Ports: []int{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到\n%+v\n要的是\n%+v", got, want)
	}
}

func TestPlan(t *testing.T) {
	got, err := plan(`{"name":"shop","services":{"web":{"build":{"context":"C:\\work\\shop","dockerfile":"web/Dockerfile"},"environment":{"KEY":"secret"}},"db":{"image":"postgres:18","profiles":["tools"]},"api":{"image":"x","build":{"context":"/work/shop/"}}}}`)
	want := []Service{{Name: "api", Image: "x", Builds: true, Build: "/work/shop/Dockerfile", Profiles: []string{}}, {Name: "db", Image: "postgres:18", Profiles: []string{"tools"}}, {Name: "web", Builds: true, Build: `C:\work\shop/web/Dockerfile`, Profiles: []string{}}}
	if err != nil || got.Name != "shop" || !reflect.DeepEqual(got.Services, want) {
		t.Errorf("得到 %+v %v", got, err)
	}
	if got := variables(`{"TZ":{"DefaultValue":"UTC"},"DB":{"Required":true}}`); !slices.Equal(got, []Variable{{"DB", "", true}, {"TZ", "UTC", false}}) {
		t.Errorf("得到 %+v", got)
	}
	if got := variables("NAME  REQUIRED\nDB  true"); len(got) != 0 {
		t.Errorf("舊版印的看不懂，得到 %v", got)
	}
}

func TestImages(t *testing.T) {
	got, err := images(`{"services":{"db":{"image":"postgres","environment":{"KEY":"secret"}},"db2":{"image":"postgres"},"vector":{"image":"pgvector/pgvector:pg18"},"sql":{"image":"mcr.microsoft.com/mssql/server:latest"},"web":{"image":"localhost:5000/shop/web"},"old":{"image":"nginx@sha256:0123"},"api":{"image":"shop-api","build":{"context":"."}}}}`)
	want := []Image{
		{Services: []string{"api"}},
		{Name: "localhost:5000/shop/web", Services: []string{"web"}, Loose: true},
		{Name: "mcr.microsoft.com/mssql/server:latest", Services: []string{"sql"}, Loose: true, Data: true},
		{Name: "nginx@sha256:0123", Services: []string{"old"}},
		{Name: "pgvector/pgvector:pg18", Services: []string{"vector"}, Data: true},
		{Name: "postgres", Services: []string{"db", "db2"}, Loose: true, Data: true},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("得到 %+v %v", got, err)
	}
}

func TestOpening(t *testing.T) {
	got, err := opening(`{"services":{"web":{"environment":{"KEY":"secret"},"ports":[{"target":80,"published":"8080","protocol":"tcp"},{"host_ip":"192.168.1.5","target":81,"published":"8081","protocol":"tcp"},{"host_ip":"127.0.0.1","target":53,"published":"53","protocol":"udp"},{"target":80,"protocol":"tcp"},{"target":4000,"published":"4000-4005","protocol":"tcp"}]},"db":{"ports":[{"target":5432,"published":"5436"}]}}}`)
	// 別的網卡、範圍和沒有指定的不算，docker 會自己挑
	if want := []Open{{5436, "tcp"}, {8080, "tcp"}, {53, "udp"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("得到 %v %v", got, err)
	}
}

func TestLines(t *testing.T) {
	folder := t.TempDir()
	file, env, values := filepath.Join(folder, "compose.yaml"), filepath.Join(folder, ".env"), filepath.Join(t.TempDir(), "x.env")
	ask := func() string {
		program, args := Lines("docker", file, "shop", values, "up", "-d")
		return program + " " + strings.Join(args, " ")
	}
	if err := os.WriteFile(values, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := ask(), "docker compose --env-file "+values+" -f "+file+" -p shop up -d"; got != want {
		t.Errorf("得到 %s", got)
	}
	if err := os.WriteFile(env, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := ask(), "docker compose --env-file "+env+" --env-file "+values+" -f "+file+" -p shop up -d"; got != want {
		t.Errorf("旁邊的 .env 也要讀，填的優先，得到 %s", got)
	}
}

func TestLasted(t *testing.T) {
	for status, want := range map[string]int64{"Up About an hour": 3600, "Up About a minute (healthy)": 60, "Up 3 weeks": 21 * 86400, "Up 45 seconds": 45, "Up Less than a second": 1, "Up": 1} {
		if got := lasted(status); got != want {
			t.Errorf("%q 得到 %d", status, got)
		}
	}
}

func TestMounted(t *testing.T) {
	got, err := mounted(`[{"Type":"volume","Name":"shop_data","Source":"/var/lib/x","Destination":"/var/lib/postgresql/data"},{"Type":"bind","Source":"C:\\work","Destination":"/work"}]
[{"Type":"volume","Name":"shop_data","Destination":"/backup"}]
null
`)
	if err != nil || !reflect.DeepEqual(got, []Volume{{Name: "shop_data", Path: "/var/lib/postgresql/data", Users: []string{}}}) {
		t.Errorf("對應到電腦資料夾的不能列，同一個只列一次，得到 %+v %v", got, err)
	}
}

func TestOverride(t *testing.T) {
	folder := t.TempDir()
	at := func(name string) string { return filepath.Join(folder, name) }
	for _, name := range []string{"compose.yaml", "compose.override.yaml", "docker-compose.override.yml", "dev.yml"} {
		if err := os.WriteFile(at(name), []byte("services: {}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for files, want := range map[string][]string{
		at("compose.yaml"):                          {at("compose.yaml"), at("compose.override.yaml")},
		at("dev.yml"):                               {at("dev.yml")}, // 使用者自己指定的檔案，compose 也不會加
		at("compose.yaml") + "," + at("dev.yml"):    {at("compose.yaml"), at("dev.yml")},
		filepath.Join(folder, "no", "compose.yaml"): {filepath.Join(folder, "no", "compose.yaml")},
	} {
		if got := Files("docker", files); !slices.Equal(got, want) {
			t.Errorf("%s 得到 %v", files, got)
		}
	}
}

func TestBoundPorts(t *testing.T) {
	// docker 停掉的 container 不會列出 port，要另外問
	got, err := bound(`{"id":"a3","ports":{"80/tcp":[{"HostIp":"","HostPort":"8080"}],"443/tcp":[{"HostIp":"127.0.0.1","HostPort":"8443"}],"53/udp":[{"HostIp":"","HostPort":"5353"}]}}
{"id":"a5","ports":null}
`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string][]Port{"a3": {{Inside: 80, Outside: 8080}, {Inside: 443, Outside: 8443}}, "a5": nil}) {
		t.Errorf("得到 %v", got)
	}
}

// podman 的 bug，看 ErrUnreadable。原本的英文看不懂，也不知道等一下就會好。
func TestUnreadable(t *testing.T) {
	said := "Error: failed to obtain logs for Container 'shop-web': unable to open a handle to the library\n"
	if got := failure(errors.New("exit status 125"), said); got != ErrUnreadable {
		t.Errorf("得到 %v", got)
	}
}

func TestReason(t *testing.T) {
	for text, want := range map[string]string{
		"\x1b[4m>>>> Executing external compose provider \"docker-compose\". <<<<\n\n\x1b[0mtime=\"2026\" level=warning msg=\"The \\\"TZ\\\" variable is not set.\"\nrequired variable DB_PASSWORD is missing a value: required\nError: executing docker-compose -f x up -d: exit status 1\n": "required variable DB_PASSWORD is missing a value: required",
		"Error response from daemon: driver failed programming external connectivity: Bind for 0.0.0.0:5432 failed: port is already allocated\nError: failed to start containers: db\n":                                                                                                       "Error response from daemon: driver failed programming external connectivity: Bind for 0.0.0.0:5432 failed: port is already allocated",
		"\n  Error: no container with name or ID \"x\" found: no such container\n": "Error: no container with name or ID \"x\" found: no such container",
		" Network shop_default Created \n Container shop-db-1 Starting \n Container shop-web-1 Starting \n Container shop-db-1 Error response from daemon: cannot bind tcp port 127.0.0.1:5432: address already in use \n Container shop-web-1 interrupted by the failure of Container shop-db-1 \nError response from daemon: cannot bind\n": "Container shop-db-1 Error response from daemon: cannot bind tcp port 127.0.0.1:5432: address already in use", // 前面幾行是進度
		"": "",
	} {
		if got := reason(text); got != want {
			t.Errorf("得到 %q，要的是 %q", got, want)
		}
	}
}
