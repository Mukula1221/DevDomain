package containers

import (
	"slices"
	"testing"
)

func TestUsages(t *testing.T) {
	// 前兩行是 podman 的寫法，再來是 docker 的，最後是剛停掉和看不懂的
	got := usages("docker", "shop-db-1|0.02%|40.87MB / 16.48GB\nshop-web-1|112.5%|1.5GB / 16.48GB\r\nshop-cache-1|0.00%|2.5MiB / 15.5GiB\nold|--|-- / --\n\nwarning: x\n")
	want := []Usage{
		{"docker", "shop-db-1", 0.02, 40870000, 16480000000},
		{"docker", "shop-web-1", 112.5, 1500000000, 16480000000},
		{"docker", "shop-cache-1", 0, 2621440, 16642998272},
	}
	if !slices.Equal(got, want) {
		t.Errorf("得到 %+v", got)
	}
}
