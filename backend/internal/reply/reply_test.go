package reply

import (
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"syscall"
	"testing"
)

// 磁碟全滿時什麼都存不進去，原本的訊息是英文，還帶著檔案的路徑。
func TestFullDiskIsExplained(t *testing.T) {
	err := fmt.Errorf("save: %w", &fs.PathError{Op: "write", Path: "/data/devdomain/.tmp-1", Err: syscall.ENOSPC})
	status, body, known := Fail(err)
	if status != http.StatusInternalServerError || known {
		t.Errorf("還是要寫進 log：%d %v", status, known)
	}
	if got := body.Said("en").Message; got != "There is no space left on the disk" || strings.Contains(body.Message, "/data") {
		t.Errorf("得到 %q %q", got, body.Message)
	}
}
