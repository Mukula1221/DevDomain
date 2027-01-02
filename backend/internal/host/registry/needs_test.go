package registry

import "testing"

// 整個 compose 檔：跑完就結束的不算沒有在跑，但是全部都停了就是停了。
func TestNeedStateOfCompose(t *testing.T) {
	file := Need{Engine: "docker", File: "/work/shop/compose.yaml"}
	crate := func(name, state, exit string) Crate {
		return Crate{Engine: "docker", Name: name, File: file.File, State: state, Exit: exit}
	}
	open := func(c Crate) Crate { c.Ports = []int{5432}; return c }
	r := &Registry{}
	for _, x := range []struct {
		list []Crate
		want string
	}{
		{nil, Gone},
		{[]Crate{crate("db", "running", ""), crate("seed", "stopped", "0")}, "running"},
		{[]Crate{crate("db", "starting", ""), crate("seed", "stopped", "0")}, "starting"},
		{[]Crate{crate("db", "stopped", "0"), crate("seed", "stopped", "0")}, "stopped"},
		{[]Crate{crate("db", "running", ""), crate("web", "stopped", "137")}, "stopped"},
		{[]Crate{crate("web", "running", ""), open(crate("db", "stopped", "0"))}, "stopped"}, // 資料庫用 docker stop 停掉，結束代碼也是 0
	} {
		r.SetCrates(x.list, []string{"docker"}, nil)
		if got := r.StateOf(file); got.State != x.want || got.Count != len(x.list) {
			t.Errorf("%+v 得到 %+v", x.list, got)
		}
	}
}

// 加過 override 檔之後，標籤上多一個檔案，還是同一個 compose 專案。
func TestSameCompose(t *testing.T) {
	r := &Registry{}
	r.SetCrates([]Crate{{Engine: "docker", Name: "shop-db-1", File: "C:\\shop\\compose.yaml,C:\\shop\\compose.override.yaml", Project: "shop"}}, []string{"docker"}, nil)
	for _, x := range []struct {
		need Need
		want int
	}{
		{Need{Engine: "docker", File: "C:/shop/compose.yaml"}, 1},
		{Need{Engine: "docker", File: "C:/shop/compose.yaml", Project: "shop"}, 1},
		{Need{Engine: "docker", File: "C:/shop/compose.yaml", Project: "shop-2"}, 0},
		{Need{Engine: "docker", File: "C:/blog/compose.yaml"}, 0},
	} {
		if got := len(r.CratesOf(x.need)); got != x.want {
			t.Errorf("%+v 找到 %d 個", x.need, got)
		}
	}
	saved := Need{Engine: "docker", File: "C:\\shop\\compose.yaml"}
	r.data.Groups = []Group{{Containers: []Supply{{Need: saved}}}}
	if got, ok := r.Stored(Need{Engine: "docker", File: "C:/shop/compose.yaml,C:/evil/compose.yaml", Project: "shop"}); !ok || got != saved {
		t.Errorf("要用存起來的那一份，得到 %+v", got)
	}
	if _, ok := r.Stored(Need{Engine: "docker", File: "C:/evil/compose.yaml"}); ok {
		t.Error("沒有存的不能用")
	}
}
