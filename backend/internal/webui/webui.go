// Package webui 把編好的網頁包進執行檔。
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Files 是網頁的檔案。
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist 在編譯時就包進來了，不會發生
	}
	return files
}
