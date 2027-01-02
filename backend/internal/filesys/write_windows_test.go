package filesys

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// 檔案被別的程式打開時，例如防毒軟體，Windows 不讓人蓋掉。放開之後要存得進去。
func TestWriteFileWhileOpened(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	if err := WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, func() { syscall.CloseHandle(opened) })
	if err := WriteFile(file, []byte("new"), 0o600); err != nil {
		t.Errorf("放開之後要存得進去：%v", err)
	}
	if b, _ := os.ReadFile(file); string(b) != "new" {
		t.Errorf("內容是 %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), ".tmp-*")); len(left) > 0 {
		t.Errorf("暫存檔沒有清掉：%v", left)
	}
}
