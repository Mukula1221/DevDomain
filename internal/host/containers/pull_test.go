package containers

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// feed 一行一行交進去，回傳要寫進 log 的。
func feed(t *testing.T, p *Pulls, text string) (said []string) {
	t.Helper()
	for line := range strings.Lines(text) {
		say, ok := p.Read(strings.TrimSpace(line))
		if !ok {
			t.Errorf("看不懂 %s", line)
		}
		if say != "" {
			said = append(said, say)
		}
	}
	return said
}

func TestPulls(t *testing.T) {
	p := &Pulls{}
	// 照 podman 實際印的
	said := feed(t, p, `{"id":"Image postgres:18","status":"Working","text":"Pulling"}
		{"id":"Image redis:8","status":"Working","text":"Pulling"}
		{"id":"4f4fb700ef54","parent_id":"Image postgres:18","status":"Done","text":"Already exists","details":"0B","percent":100}
		{"id":"0ae20e089cfd","parent_id":"Image postgres:18","status":"Working","text":"Pulling fs layer","details":"0B"}
		{"id":"17a39c0ba978","parent_id":"Image postgres:18","status":"Working","text":"Pulling fs layer","details":"0B"}
		{"id":"0ae20e089cfd","parent_id":"Image postgres:18","status":"Working","text":"Downloading","details":"50B","current":50,"total":100,"percent":50}`)
	if want := []string{"Image postgres:18 Pulling", "Image redis:8 Pulling"}; !slices.Equal(said, want) {
		t.Errorf("log 是 %q", said)
	}
	if got, want := p.List(), []Pull{{Name: "postgres:18", Done: 50, Total: 100, Part: 0.5}, {Name: "redis:8"}}; !slices.Equal(got, want) {
		t.Errorf("得到 %+v", got)
	}

	// 後面才知道還有一層很大的，進度條不能往回走
	feed(t, p, `{"id":"17a39c0ba978","parent_id":"Image postgres:18","status":"Working","text":"Downloading","current":100,"total":900,"percent":11}
		{"id":"0ae20e089cfd","parent_id":"Image postgres:18","status":"Done","text":"Download complete","details":"0B","percent":100}`)
	if got, want := p.List()[0], (Pull{Name: "postgres:18", Done: 200, Total: 1000, Part: 0.5}); got != want {
		t.Errorf("得到 %+v", got)
	}

	// docker 下載完還會解壓縮，那時的數字不是下載了多少
	feed(t, p, `{"id":"17a39c0ba978","parent_id":"Image postgres:18","status":"Working","text":"Extracting","current":10,"total":900,"percent":1}
		{"id":"Image postgres:18","status":"Done","text":"Pulled"}`)
	if got, want := p.List()[0], (Pull{Name: "postgres:18", Done: 1000, Total: 1000, Part: 1, Ended: true}); got != want {
		t.Errorf("得到 %+v", got)
	}
	for _, line := range []string{"postgres Pulling", "", "[1/2] FROM node", `{"level":"warning"`, `{"a":1}`} {
		if _, ok := p.Read(line); ok {
			t.Errorf("%q 不是進度", line)
		}
	}
}

func TestPullsSayWhichFailed(t *testing.T) {
	p := &Pulls{}
	said := feed(t, p, `{"id":"Image postgres:99","status":"Working","text":"Pulling"}
		{"id":"Image postgres:99","status":"Error","text":"Error","details":"manifest unknown: manifest unknown"}
		{"error":true,"message":"Error response from daemon: manifest unknown: manifest unknown\nError response from daemon: manifest unknown"}`)
	if got, want := said[len(said)-1], "postgres:99: manifest unknown: manifest unknown"; got != want {
		t.Errorf("原因是 %q", got)
	}
	if got := feed(t, &Pulls{}, `{"error":true,"message":"no configuration file provided: not found\nsecond"}`); !slices.Equal(got, []string{"no configuration file provided: not found"}) {
		t.Errorf("得到 %q", got)
	}
	// 換 container 時也用同一種格式
	if got := feed(t, &Pulls{}, `{"id":"Container shop-db-1","status":"Done","text":"Started"}`); !slices.Equal(got, []string{"Container shop-db-1 Started"}) {
		t.Errorf("得到 %q", got)
	}
}

func TestWatched(t *testing.T) {
	t.Setenv("WSLENV", "TERM/u")
	if got := Watched("podman", []string{"A=1"}); !slices.Equal(got, []string{"A=1", "COMPOSE_PROGRESS=json"}) {
		t.Errorf("得到 %q", got)
	}
	if got := Watched("docker@Ubuntu", nil); !slices.Equal(got, []string{"COMPOSE_PROGRESS=json", "WSLENV=COMPOSE_PROGRESS/u:TERM/u"}) {
		t.Errorf("得到 %q", got)
	}
	if !Unwatchable(`unsupported --progress value "json"`) || Unwatchable("manifest unknown") {
		t.Error("判斷錯了")
	}
}

// compose 說的是英文和環境變數的名稱，看不懂。
func TestRemoteRefused(t *testing.T) {
	for _, said := range []string{"\x1b[0mgit remote resource is disabled by \"COMPOSE_EXPERIMENTAL_GIT_REMOTE\"\nError: executing docker-compose: exit status 1\n", `OCI remote resource is disabled by "COMPOSE_EXPERIMENTAL_OCI_REMOTE"`} {
		if got := failure(errors.New("exit status 1"), said); got != ErrRemote {
			t.Errorf("%q 得到 %v", said, got)
		}
	}
}

func TestOffline(t *testing.T) {
	const git, oci = "COMPOSE_EXPERIMENTAL_GIT_REMOTE", "COMPOSE_EXPERIMENTAL_OCI_REMOTE"
	t.Setenv(git, "")
	t.Setenv(oci, "")
	t.Setenv("WSLENV", "TERM/u")
	// 檔案裡的變數也可能叫這個名稱，後面的才算
	if got := offline("podman", []string{git + "=true"}); !slices.Equal(got, []string{git + "=true", git + "=false", oci + "=false"}) {
		t.Errorf("得到 %q", got)
	}
	if got := offline("docker@Ubuntu", nil); !slices.Equal(got, []string{git + "=false", oci + "=false", "WSLENV=" + git + "/u:" + oci + "/u:TERM/u"}) {
		t.Errorf("得到 %q", got)
	}
	t.Setenv(git, "true")
	if got := offline("podman", nil); !slices.Equal(got, []string{oci + "=false"}) {
		t.Errorf("電腦上自己設定要下載的，照設定的，得到 %q", got)
	}
}
