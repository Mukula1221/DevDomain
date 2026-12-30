package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"devdomain/internal/reply"
	"devdomain/internal/semver"
	"devdomain/lang"
)

// connect 送出把這台電腦接上來的腳本：/connect.ps1 給 Windows，/connect.sh 給 macOS 和 Linux。
// 只用 docker run 開的時候，container 看不到電腦上的程式和資料夾。執行腳本會裝上同一版，沿用原本的設定。
func (s *Server) connect(name, blank, filled string) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, _ *http.Request) error {
		b, err := os.ReadFile(filepath.Join(s.Engine.InstallDir, name))
		if err != nil {
			return err
		}
		if !semver.Stable(s.Version) {
			return reply.Because(http.StatusNotFound, lang.T("目前為自行編譯的版本，沒有可安裝的發布檔案"))
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, strings.Replace(string(b), blank, strings.Replace(filled, "{version}", s.Version, 1), 1))
		return nil
	}
}
