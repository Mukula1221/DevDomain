package tray

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestTerminalScript(t *testing.T) {
	folder := t.TempDir()
	text := batch("shop-db", []string{"docker", "exec", "-it", "shop-db", "sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"})
	if want := `docker exec -it shop-db sh -c "command -v bash >/dev/null 2>&1 && exec bash || exec sh"`; !strings.Contains(text, "\r\n"+want+"\r\n") {
		t.Errorf("得到\n%s", text)
	}
	file, err := script(folder, "shop-db.cmd", text)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := script(folder, "shop-db.cmd", text); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || time.Since(info.ModTime()) < time.Minute {
		t.Errorf("內容一樣就不要重寫，正在執行的那一個會壞掉：%v %v", info, err)
	}
}
