package wsl

import (
	"slices"
	"testing"
)

func TestEngineNames(t *testing.T) {
	for name, want := range map[string][2]string{"docker": {"docker", ""}, "podman@Ubuntu-24.04": {"podman", "Ubuntu-24.04"}} {
		command, distro := Split(name)
		if !Valid(name) || [2]string{command, distro} != want || Join(command, distro) != name {
			t.Errorf("%s 拆成 %q %q", name, command, distro)
		}
	}
	for _, bad := range []string{"", "rm", "docker@", "docker@--shutdown", "docker@a b", "docker@a@b", "docker;x"} {
		if Valid(bad) {
			t.Errorf("%q 不能用", bad)
		}
	}
	if p, args := Args("docker", "ps"); p != "docker" || !slices.Equal(args, []string{"ps"}) {
		t.Errorf("得到 %s %v", p, args)
	}
	if p, args := Args("docker@Ubuntu", "ps", "-a"); p != "wsl.exe" || !slices.Equal(args, []string{"-d", "Ubuntu", "--cd", "/", "--exec", "docker", "ps", "-a"}) {
		t.Errorf("得到 %s %v", p, args)
	}
}

func TestPath(t *testing.T) {
	for from, want := range map[string]string{`C:\work\shop\compose.yaml`: "/mnt/c/work/shop/compose.yaml", "D:/a b/x.yml": "/mnt/d/a b/x.yml", "/home/me/compose.yaml": "/home/me/compose.yaml", `\\wsl.localhost\Ubuntu\home\me`: "/home/me", `\\wsl$\Ubuntu\srv\x`: "/srv/x"} {
		if got := Path(from); got != want {
			t.Errorf("%s 得到 %s", from, got)
		}
	}
}

func TestLocal(t *testing.T) {
	for from, want := range map[string]string{"/mnt/c/work/shop": `C:\work\shop`, "/mnt/d": `D:\`, "/home/me/shop": `\\wsl.localhost\Ubuntu\home\me\shop`, "/mnt/data/x": `\\wsl.localhost\Ubuntu\mnt\data\x`, `C:\work`: `C:\work`} {
		if got := Local("Ubuntu", from); got != want {
			t.Errorf("%s 得到 %s", from, got)
		}
	}
	if got := Local("", "/home/me"); got != "/home/me" {
		t.Errorf("不在 WSL 裡的不用換，得到 %s", got)
	}
}

// 別的軟體自己用的不列，用這台電腦的指令就看得到。
func TestOurs(t *testing.T) {
	for name, want := range map[string]bool{"Ubuntu": true, "Debian": true, "docker-desktop": false, "docker-desktop-data": false, "podman-machine-default": false, "podman-net-usermode": false, "rancher-desktop": false, "": false} {
		if ours(name) != want {
			t.Errorf("%q 應該是 %v", name, want)
		}
	}
}

func TestPlain(t *testing.T) {
	if got := plain([]byte("U\x00b\x00u\x00n\x00t\x00u\x00\r\x00\n\x00")); got != "Ubuntu\r\n" {
		t.Errorf("得到 %q", got)
	}
}
