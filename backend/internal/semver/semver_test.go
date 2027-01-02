package semver

import "testing"

func TestNewer(t *testing.T) {
	order := []string{"v2.9.1", "v2.10.0", "v2.10.2", "v2.11.9", "v3.0.0"}
	for i := range order {
		for j := range order {
			if Newer(order[i], order[j]) != (i > j) {
				t.Errorf("Newer(%s, %s) 不對", order[i], order[j])
			}
		}
	}
	for _, bad := range []string{"v2.12.0-beta.1", "2.12.0", "", "v2.12", "v2.12.0/../x", "dev"} {
		if Newer(bad, "v2.0.0") {
			t.Errorf("%q 不是穩定版，不能當成新版", bad)
		}
	}
	if !Newer("0.17.0", "0.16.9") || Newer("0.17.0", "dev") {
		t.Error("沒有 v 的也要能比，自己編的版本不能比")
	}
}
