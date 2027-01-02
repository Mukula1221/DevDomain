package control

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOwnCommand(t *testing.T) {
	name := "devdomain.sh"
	if runtime.GOOS == "windows" {
		name = "devdomain.cmd"
	}
	for _, folder := range []string{"DevDomain", "Dev Domain"} {
		home := filepath.Join(t.TempDir(), folder)
		o := Options{Dir: filepath.Join(home, "host")}
		if got := o.Command(); got != "devdomain" {
			t.Errorf("找不到檔案時用裝好的指令，得到 %s", got)
		}
		if err := os.MkdirAll(o.Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, name), nil, 0o755); err != nil {
			t.Fatal(err)
		}
		want := filepath.ToSlash(filepath.Join(home, name)) // Git Bash 會吃掉反斜線
		if strings.Contains(want, " ") {
			want = `"` + want + `"`
		}
		if got := o.Command(); got != want {
			t.Errorf("得到 %s，要的是 %s", got, want)
		}
	}
}

// self 不是位址，是多開在對外的位址、但只接受自己連進來的。
func TestListenSelf(t *testing.T) {
	t.Setenv("DEVDOMAIN_HOST_DIR", t.TempDir())
	t.Setenv("DEVDOMAIN_HOST_LISTEN", "127.0.0.1,self")
	o, err := OptionsFromEnv("0.0.0")
	if err != nil || len(o.Listen) != 1 || o.Listen[0] != "127.0.0.1" || !o.Outward {
		t.Errorf("得到 %v %v %v", o.Listen, o.Outward, err)
	}
}
