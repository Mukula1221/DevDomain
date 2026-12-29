package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
	"devdomain/internal/reply"
	"devdomain/internal/testkit"
)

// withProjects 接上假的 devdomain-host，裡面有一個前端在跑、後端沒開的專案。
func withProjects(t *testing.T, s *shell) *registry.ProjectState {
	t.Helper()
	p := registry.ProjectState{
		Project: registry.Project{ID: "ab12cd34", Name: "shop", Servers: []registry.Server{{Path: "web", Front: true, Port: 3000}, {Path: "api", Label: "api", Port: 5000}}},
		Now:     "main", Copies: []registry.Copy{{Key: "main", Servers: []registry.CopyServer{{Path: "web", State: "running", Ports: []int{3000}}}}},
	}
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/state") {
			reply.JSON(w, http.StatusOK, struct{}{})
			return
		}
		reply.JSON(w, http.StatusOK, view.State{State: registry.State{Projects: []registry.ProjectState{p}}})
	}))
	t.Cleanup(program.Close)
	e := s.app.Engine
	e.HostToken, e.HostPort = "secret", testkit.PortOf(t, program.URL)
	return &p
}

func TestSave(t *testing.T) {
	s := open(t, nil)
	s.fails(1, "改用 devdomain up", "save", "shop")
	p := withProjects(t, s)
	port := s.app.Engine.HostPort
	contains(t, s.ok("save", "shop"), "已把 shop 的網域存起來", "https://shop.localhost")
	if got := s.site("shop"); got.Type != config.TypeProject || got.Project != "ab12cd34" || got.Server != "web" || got.Paused {
		t.Errorf("得到 %+v", got)
	}
	s.fails(1, "已經用在", "save", "shop")
	contains(t, s.ok("save", "shop", "my-shop"), "https://my-shop.localhost")
	s.fails(1, "找不到「nope」", "save", "nope")
	s.fails(2, "要寫專案", "save")

	contains(t, s.ok("list"), "● 正常", "專案 shop（web）")
	p.Copies = nil
	contains(t, s.ok("list"), "○ 沒有在跑")
	s.fails(1, "有 2 個目標連不到", "check")
	s.app.Engine.HostPort = 1
	contains(t, s.ok("list"), "○ 看不到狀態")
	if _, out, _ := s.run("", "check"); !strings.Contains(out, "執行 devdomain up") || strings.Contains(out, "server start") {
		t.Errorf("背景程式沒開時，叫使用者啟動專案也沒用：\n%s", out)
	}
	s.app.Engine.HostPort = port
	p.Off = true
	contains(t, s.ok("save", "shop", "off"), "off.localhost")
	if !s.site("off").Paused {
		t.Error("關掉的專案，存起來之後也要是暫停的")
	}
	contains(t, s.ok("edit", "shop"), "domains")
	if out := s.ok("edit", "shop"); strings.Contains(out, "ab12cd34") {
		t.Errorf("編號不是給人看的：\n%s", out)
	}
}

func TestImportAdd(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "shop", "5173")
	s.ok("add", "blog", "5174")
	file := filepath.Join(t.TempDir(), "a.json")
	s.ok("export", file)
	s.ok("rm", "blog")
	contains(t, s.ok("import", "--add", file), "已匯入 1 個網域", "已經有的沒有動：shop.localhost")
	s.fails(1, "都已經有了", "import", "--add", file)
}

// 匯入 nginx 和 Caddy 的設定檔：先列出來，問過才加進來。
func TestImportForeign(t *testing.T) {
	s := open(t, nil)
	s.ok("add", "blog", "5174")
	conf := `server { listen 80; server_name shop.example.com; limit_req zone=one;
	location / { proxy_pass http://localhost:3000; }
	location /api/ { proxy_pass http://localhost:4000/; } }
server { server_name blog.example.com; location / { proxy_pass http://localhost:5000; } }
server { server_name docs.example.com; root /srv/docs; }
server { server_name loop.example.com; location / { proxy_pass http://localhost:` + strconv.Itoa(s.app.Engine.HTTPPort) + `; } }`
	code, out, _ := s.run(conf, "import", "--from", "nginx")
	contains(t, out, "shop.localhost（原本是 shop.example.com）", "  localhost:3000", "  /api → localhost:4000", "第 1 行：這裡沒有這個功能", "limit_req zone=one", "已經有 blog.localhost 了", "會先暫停", "不能加進來：")
	if code != 0 || strings.Contains(s.ok("list"), "shop") {
		t.Errorf("還沒問過就加進來了，結束代碼 %d：\n%s", code, out)
	}
	file := filepath.Join(t.TempDir(), "nginx.conf")
	if err := os.WriteFile(file, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := s.run("n\n", "import", "--from", "nginx", file); !strings.Contains(out, "沒有加進來。") {
		t.Errorf("得到\n%s", out)
	}
	_, out, _ = s.run("y\n", "import", "--from", "nginx", file)
	contains(t, out, "要加進這 2 個網域嗎？", "已匯入 2 個網域", "docs.localhost 先暫停了")
	if got := s.site("shop"); got.Targets[0] != "localhost:3000" || !got.Rules[0].StripPrefix || got.Paused || !s.site("docs").Paused || s.site("blog").Targets[0] != "localhost:5174" {
		t.Errorf("得到 %+v", got)
	}

	code, out, e := s.run("my.example.com {\n\treverse_proxy localhost:3000\n}\n", "import", "--from", "caddy", "--yes")
	if code != 0 || !strings.Contains(out, "已匯入 1 個網域") || s.site("my").Targets[0] != "localhost:3000" {
		t.Errorf("得到 %d\n%s%s", code, out, e)
	}
	if code, _, e := s.run("server {\n listen 80\n}", "import", "--from", "nginx"); code != 1 || !strings.Contains(e, "第 2 行最後少了 ;") {
		t.Errorf("得到 %d %s", code, e)
	}
	if code, _, e := s.run(conf, "import", "--from", "apache"); code != 2 || !strings.Contains(e, "nginx 或 caddy") {
		t.Errorf("得到 %d %s", code, e)
	}
}
