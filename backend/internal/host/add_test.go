package host

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/testkit/freeport"
)

// 沒有先自己開過，直接加進來就能啟動。
func TestAddCommand(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	web, port := filepath.Join(main, "web"), freeport.Pick(t)

	k.want(2, []string{"server", "add"}, "請指定資料夾", "用法")
	k.want(1, []string{"server", "add", filepath.Join(root, "nope")}, "找不到這個資料夾")
	k.want(1, []string{"server", "add", web, "color=red"}, "沒有「color=red」這個參數", "command")
	k.want(1, []string{"server", "add", web}, "無法判斷啟動方式")
	if n := len(k.state().Projects); n != 0 {
		t.Fatalf("沒加成功，清單上卻有 %d 個", n)
	}

	k.want(0, []string{"server", "add", web, "command=" + self("added"), "name=my-shop", "port=" + strconv.Itoa(port)}, "已加入 my-shop", "https://my-shop.localhost", "devdomain server start my-shop")
	if s := k.shop().Servers; len(s) != 1 || s[0].Path != "web" || s[0].Port != port {
		t.Errorf("得到 %+v", s)
	}
	k.want(0, []string{"server", "start", "my-shop"}, "已就緒")
	if got := k.get("my-shop.localhost", "/a"); got != "added /a" {
		t.Errorf("網域要接得到，得到 %q", got)
	}
}

func TestAddAPI(t *testing.T) {
	root, main, _ := shop(t)
	k := serve(t, root)
	call := func(action string, body, into any) error {
		return control.Local(k.o).Call(t.Context(), "POST", action, body, into)
	}
	var seen registry.Proposal
	if err := call("inspect", map[string]string{"folder": filepath.Join(main, "web")}, &seen); err != nil || seen.Name != "shop" || seen.Server != "web" || seen.Inside == nil {
		t.Errorf("得到 %+v %v", seen, err)
	}
	if err := call("inspect", map[string]string{"folder": "web"}, nil); err == nil || !strings.Contains(err.Error(), "完整路徑") {
		t.Errorf("要說明哪裡不對，得到 %v", err)
	}
	add := func(folder string) (added registry.Added) {
		t.Helper()
		if err := call("project", map[string]any{"folder": filepath.Join(main, folder), "command": self(folder)}, &added); err != nil {
			t.Fatal(err)
		}
		return added
	}
	if got := add("web"); got != (registry.Added{Project: k.shop().ID, Server: "web", Copy: "main", Domain: "shop", New: true}) {
		t.Errorf("得到 %+v", got)
	}
	if got := add("api"); got.New || got.Domain != "api.shop" {
		t.Errorf("第二個是加進同一個專案，得到 %+v", got)
	}
	var picked control.Picked
	if err := call("pick", struct{}{}, &picked); err != nil || picked.Folder != root { // 測試時不跳視窗，直接回答測試用的資料夾
		t.Errorf("得到 %+v %v", picked, err)
	}
}
