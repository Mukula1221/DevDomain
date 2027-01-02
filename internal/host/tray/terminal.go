package tray

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"devdomain/lang"
	"github.com/Mukula1221/Gokula/filesys"
)

// script 把指令寫成點兩下就會在終端機執行的檔案，回傳檔案的位置。內容一樣就不重寫，可能還有一個正在執行。
func script(folder, name, text string) (string, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	file := filepath.Join(folder, name)
	if old, err := os.ReadFile(file); err == nil && string(old) == text {
		return file, nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return file, filesys.WriteFile(file, []byte(text), 0o700)
}

// batch 是 Windows 用的。進不去時先停住，看得到原因。
func batch(title string, command []string) string {
	return "@echo off\r\ntitle " + title + "\r\n" + quoted(command, `"`) + "\r\nif errorlevel 125 pause\r\n"
}

func quoted(command []string, mark string) string {
	out := make([]string, len(command))
	for i, part := range command {
		if out[i] = part; strings.ContainsAny(part, " &|<>") {
			out[i] = mark + part + mark
		}
	}
	return strings.Join(out, " ")
}

func noTerminal(command []string) error {
	return lang.T("找不到終端機程式，請自行執行：{command}", quoted(command, "'"))
}
