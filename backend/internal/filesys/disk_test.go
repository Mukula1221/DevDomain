package filesys

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"runtime"
	"testing"
)

func checkDisk(t *testing.T, folder string) {
	t.Helper()
	d, err := DiskOf(folder)
	if err != nil || d.Free <= 0 || d.Total < d.Free {
		t.Errorf("得到 %+v %v", d, err)
	}
	if (d.Name != "") != (runtime.GOOS == "windows") {
		t.Errorf("名稱是 %q", d.Name)
	}
}

func TestDiskOf(t *testing.T) { checkDisk(t, t.TempDir()) }

func TestDiskOfRelative(t *testing.T) {
	t.Chdir(t.TempDir())
	checkDisk(t, ".")
}

func TestDiskOfMissing(t *testing.T) {
	if _, err := DiskOf(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("得到 %v", err)
	}
}

// 有人會直接把 Disk 放進自己的 API，名稱改了畫面就讀不到
func TestDiskJSON(t *testing.T) {
	b, err := json.Marshal(Disk{Name: "C:", Free: 1, Total: 2})
	if want := `{"name":"C:","free":1,"total":2}`; err != nil || string(b) != want {
		t.Errorf("得到 %s %v，要的是 %s", b, err, want)
	}
}
