package webtext

import (
	"strings"
	"testing"
)

func TestIs(t *testing.T) {
	for kind, want := range map[string]bool{
		"text/html; charset=utf-8": true, "application/json": true, "application/problem+json": true, "image/svg+xml": true, "text/javascript": true, "application/javascript;charset=UTF-8": true,
		"": false, "image/png": false, "application/octet-stream": false, "font/woff2": false, "application/pdf": false, strings.ToUpper("text/css"): true, "text/html; charset": true,
	} {
		if got := Is(kind); got != want {
			t.Errorf("%q 得到 %v", kind, got)
		}
	}
}
