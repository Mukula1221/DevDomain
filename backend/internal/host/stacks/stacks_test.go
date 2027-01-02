package stacks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func put(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"compose.yaml", "compose.override.yaml", "docker-compose.prod.yml", "Dockerfile", "web/Dockerfile.dev", "web/api.dockerfile", "web/deep/Containerfile", "web/deep/more/Dockerfile", "node_modules/x/Dockerfile", ".git/Dockerfile", "Dockerfile.dockerignore", "composer.yaml", "compose.txt"} {
		put(t, filepath.Join(root, name), "x")
	}
	names := func(depth int) (out []string) {
		list, err := Find(root, depth)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range list {
			if want := strings.Contains(strings.ToLower(f.Name), "compose"); f.Dockerfile == want {
				t.Errorf("%s 的種類不對", f.Name)
			}
			out = append(out, f.Name)
		}
		return out
	}
	if got := names(2); !slices.Equal(got, []string{"compose.yaml", "docker-compose.prod.yml", "Dockerfile", "web/Dockerfile.dev", "web/api.dockerfile", "web/deep/Containerfile"}) {
		t.Errorf("得到 %v", got)
	}
	if got := names(1); len(got) != 5 {
		t.Errorf("只往下一層，得到 %v", got)
	}
	if _, err := Find(filepath.Join(root, "nope"), 2); err == nil {
		t.Error("沒有這個資料夾時要說")
	}
}

func TestReadDockerfile(t *testing.T) {
	got := Read(`# syntax=docker/dockerfile:1
ARG NODE_VERSION=26
FROM node:${NODE_VERSION}-alpine AS build
ARG NODE_VERSION
ARG API_URL
RUN npm ci && \
    # 註解
    npm run build
from nginx:alpine as prod
EXPOSE 80 443/tcp 53/udp ${PORT}
expose 80
VOLUME ["/var/cache/nginx", "/data"]
VOLUME /logs $HOME/x
FROM scratch
`)
	want := Dockerfile{Ports: []int{80, 443}, Keep: []string{"/var/cache/nginx", "/data", "/logs"}, Stages: []string{"build", "prod"}, Args: []Arg{{Name: "NODE_VERSION", Default: "26"}, {Name: "API_URL"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到\n%+v\n要的是\n%+v", got, want)
	}
}

func TestNamesIn(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".env")
	put(t, file, "# DB=1\nDB_PASSWORD=secret\nexport TZ = Asia/Taipei\n\nnot a line\n")
	if got := NamesIn(file); !slices.Equal(got, []string{"DB_PASSWORD", "TZ"}) {
		t.Errorf("得到 %v", got)
	}
}

func TestCompose(t *testing.T) {
	b := Build{Name: "shop-web", File: "/work/shop/web/Dockerfile", Context: "/work/shop", Target: "prod", Args: map[string]string{"API_URL": "http://x/$y"},
		Ports: "80, 8080:3000", Env: "# 說明\nNODE_ENV=development\nPRICE=$5 a=b\n", EnvFile: "/work/shop/web/.env", Keep: "/var/lib/data\n./src:/app/src\ncache:/cache:ro\nC:/work/x:/x\n", At: func(p string) string { return "@" + p }}
	text, wrong := b.Compose()
	if len(wrong) > 0 {
		t.Fatal(wrong)
	}
	var got, want any
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal([]byte(`{"name":"shop-web","volumes":{"var_lib_data":{},"cache":{}},"services":{"app":{
		"container_name":"shop-web","labels":{"devdomain.domain":"shop-web"},
		"build":{"context":"@/work/shop","dockerfile":"@/work/shop/web/Dockerfile","target":"prod","args":{"API_URL":"http://x/$$y"}},
		"ports":["127.0.0.1::80","127.0.0.1:8080:3000"],"environment":{"NODE_ENV":"development","PRICE":"$$5 a=b"},"env_file":["@/work/shop/web/.env"],
		"volumes":[{"type":"volume","source":"var_lib_data","target":"/var/lib/data"},{"type":"bind","source":"@/work/shop/src","target":"/app/src"},{"type":"volume","source":"cache","target":"/cache","read_only":true},{"type":"bind","source":"@C:/work/x","target":"/x"}]}}}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到\n%s", text)
	}
}

func TestComposeProblems(t *testing.T) {
	for field, change := range map[string]func(*Build, string){
		"ports": func(b *Build, s string) { b.Ports = s },
		"env":   func(b *Build, s string) { b.Env = s },
		"keep":  func(b *Build, s string) { b.Keep = s },
	} {
		for _, bad := range map[string][]string{"ports": {"abc", "0", "70000", "80:90:100", "80/udp"}, "env": {"NODE ENV=1", "just-a-word", "=x"}, "keep": {"data", "/", "src:app", "a b:/x", "/a:/b:/c"}}[field] {
			b := Build{Name: "x", At: func(p string) string { return p }}
			change(&b, bad)
			if _, wrong := b.Compose(); len(wrong) != 1 || wrong[0].Field != field {
				t.Errorf("%s 填 %q 要說錯誤，得到 %v", field, bad, wrong)
			}
		}
	}
}

func TestValues(t *testing.T) {
	// 用真的 compose 讀過：單引號包的話，最後一個字是 \ 時整個檔案都讀不懂
	if got, want := string(Values(map[string]string{"B": `it's $5 "x"`, "A": "", "C": `C:\new\`})), `A=""`+"\n"+`B="it's \$5 \"x\""`+"\n"+`C="C:\\new\\"`+"\n"; got != want {
		t.Errorf("得到 %q", got)
	}
}
