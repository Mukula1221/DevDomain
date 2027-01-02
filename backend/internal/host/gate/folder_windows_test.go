package gate

import (
	"net/url"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"devdomain/internal/host/control"
)

func shortOf(t *testing.T, long string) string {
	t.Helper()
	from, err := syscall.UTF16PtrFromString(long)
	if err != nil {
		t.Fatal(err)
	}
	var out [512]uint16
	if n, err := syscall.GetShortPathName(from, &out[0], uint32(len(out))); err != nil || n == 0 {
		t.Fatal(err)
	}
	return filepath.Base(syscall.UTF16ToString(out[:]))
}

// Windows 可以用好幾種寫法打開同一個檔案，點開頭的每一種都不能給看。
func TestFolderOtherNames(t *testing.T) {
	root := files(t, map[string]string{"sub/.env": "密碼在這裡", ".secret-folder/config": "密碼在這裡", "報表~1.txt": "內容", "a.txt": "a"})
	k := open(t, 443)
	get := func(path string) (int, string) {
		t.Helper()
		res, body := send(t, "GET", k.data.URL+path, "docs.localhost", control.ToHeader, control.To{Folder: root, Browse: true}.String())
		return res.StatusCode, body
	}
	paths := []string{`/sub%5c.env`, "/sub/.env::$DATA", "/sub/.ENV", "/sub/.env.", "/sub/.env%20", "/a.txt::$DATA", "/a.txt:x", "/C:/Windows/win.ini", "/NUL", "/sub/CON"}
	if short := shortOf(t, filepath.Join(root, ".secret-folder")); strings.Contains(short, "~") {
		paths = append(paths, "/"+short+"/config", "/"+strings.ToLower(short)+"/config")
	} else {
		t.Log("這個磁碟沒有短檔名，少測一種寫法")
	}
	for _, path := range paths {
		if status, body := get(path); status != 404 || strings.Contains(body, "密碼在這裡") {
			t.Errorf("%s 得到 %d %q", path, status, body)
		}
	}
	if status, body := get("/" + url.PathEscape("報表~1.txt")); status != 200 || body != "內容" {
		t.Errorf("本來就有 ~1 的檔名要能看，得到 %d %q", status, body)
	}
}
