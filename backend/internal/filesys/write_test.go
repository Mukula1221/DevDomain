package filesys

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// noneLeft 確認暫存檔都清掉了。
func noneLeft(t *testing.T, folder string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(folder, ".tmp-*"))
	if err != nil || len(left) > 0 {
		t.Errorf("暫存檔沒有清掉：%v %v", left, err)
	}
}

func contains(t *testing.T, file, want string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil || string(b) != want {
		t.Errorf("內容是 %q %v，要的是 %q", b, err, want)
	}
}

func TestWriteFile(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "config.json")
	for _, text := range []string{"old", "new"} {
		if err := WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		contains(t, file, text)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("權限不對：%v %v", info, err)
		}
	}
	noneLeft(t, folder)
}

func TestWriteFileMissingFolder(t *testing.T) {
	err := WriteFile(filepath.Join(t.TempDir(), "missing", "config.json"), nil, 0o600)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("得到 %v", err)
	}
}

func TestWriteFileOntoFolder(t *testing.T) {
	folder := t.TempDir()
	target := filepath.Join(folder, "config.json")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(target, []byte("new"), 0o600); err == nil {
		t.Error("位置是資料夾時要說存不進去")
	}
	noneLeft(t, folder)
}

// 八個一起存、一個一直讀。Windows 不讓人換掉正在被打開的檔案，要等得到空檔。
func TestWriteFileTogether(t *testing.T) {
	const size = 70000
	folder := t.TempDir()
	file := filepath.Join(folder, "config.json")
	if err := WriteFile(file, bytes.Repeat([]byte("z"), size), 0o600); err != nil {
		t.Fatal(err)
	}
	var writers, reader sync.WaitGroup
	stop := make(chan struct{})
	reads := 0
	reader.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			b, err := os.ReadFile(file)
			if err != nil {
				if runtime.GOOS != "windows" {
					t.Errorf("讀不到：%v", err)
				}
				continue
			}
			reads++
			if len(b) != size || bytes.Count(b, b[:1]) != size {
				t.Errorf("讀到不完整的內容，長度 %d", len(b))
				return
			}
		}
	})
	for i := range 8 {
		writers.Go(func() {
			for range 25 {
				if err := WriteFile(file, bytes.Repeat([]byte{'a' + byte(i)}, size), 0o600); err != nil {
					t.Errorf("存不進去：%v", err)
				}
			}
		})
	}
	writers.Wait()
	close(stop)
	reader.Wait()
	if reads == 0 {
		t.Error("一次都沒有讀到，等於沒有測")
	}
	noneLeft(t, folder)
}

func TestWriteFileLink(t *testing.T) {
	folder := t.TempDir()
	target, link := filepath.Join(folder, "target"), filepath.Join(folder, "link")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("這台不能建捷徑：%v", err)
	}
	if err := WriteFile(link, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	contains(t, target, "old")
	contains(t, link, "new")
	if info, err := os.Lstat(link); err != nil || !info.Mode().IsRegular() {
		t.Errorf("要換成一般的檔案：%v %v", info, err)
	}
	noneLeft(t, folder)
}
