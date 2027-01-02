package wsl

import "testing"

// 沒有裝 WSL 的電腦也要能跑。
func TestInstalled(t *testing.T) {
	names := Installed()
	t.Log(names)
	for _, name := range names {
		if !ours(name) {
			t.Errorf("%q 不該列", name)
		}
	}
}
