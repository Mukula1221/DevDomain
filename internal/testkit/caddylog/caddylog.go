// Package caddylog 產生跟 Caddy 寫的一樣的連線記錄。只給測試使用。
package caddylog

import (
	"encoding/json"
	"maps"
	"os"
	"testing"
	"time"
)

// Line 是一筆連線，寫法跟 internal/caddy/caddyfile 產生的設定一樣。more 是要多寫或換掉的欄位，request 裡面的寫成 request.uri。
func Line(at time.Time, host, uri string, status int, millis float64, more map[string]any) string {
	request := map[string]any{"remote_ip": "10.88.0.1", "remote_port": "50538", "client_ip": "10.88.0.1", "proto": "HTTP/2.0", "method": "GET", "host": host, "uri": uri}
	line := map[string]any{
		"level": "info", "ts": float64(at.UnixNano()) / 1e9, "logger": "http.log.access.log0", "msg": "handled request", "request": request,
		"bytes_read": 0, "user_id": "", "duration": millis / 1000, "size": 100, "status": status, "dd_id": "13eb8fa6-109f-4fbc-9290-15d73ef6afc3", "dd_tls": "tls1.3",
	}
	for name, value := range maps.All(more) {
		if inside, ok := cutRequest(name); ok {
			request[inside] = value
		} else {
			line[name] = value
		}
	}
	b, err := json.Marshal(line)
	if err != nil {
		panic(err) // 只有測試會用，寫錯就是測試寫錯
	}
	return string(b) + "\n"
}

func cutRequest(name string) (string, bool) {
	const prefix = "request."
	if len(name) > len(prefix) && name[:len(prefix)] == prefix {
		return name[len(prefix):], true
	}
	return "", false
}

// Append 接在記錄檔後面。
func Append(t testing.TB, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, line := range lines {
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
}
