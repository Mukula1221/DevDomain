package engine

import (
	"path/filepath"
	"testing"
)

func TestPublicTargets(t *testing.T) {
	for target, want := range map[string]bool{
		"": false, "devdomain": false, "localhost:5000": false, "127.0.0.1:80": false, "[::1]:80": false, "192.168.1.5:80": false, "10.0.0.3:443": false, "nas:80": false, "shop-api:8080": false, "db.internal:80": false, "nas.local:80": false,
		"api.example.com:443": true, "EXAMPLE.com:80": true, "8.8.8.8:443": true, "[2001:4860:4860::8888]:443": true, "example.com.:443": true, "localhost.example.com:443": true,
	} {
		if got := public(target); got != want {
			t.Errorf("%q 得到 %v", target, got)
		}
	}
}

func TestBenchToken(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	first, err := benchToken(file)
	if err != nil || len(first) < 20 {
		t.Fatalf("得到 %q %v", first, err)
	}
	if again, err := benchToken(file); err != nil || again != first {
		t.Errorf("別的程式要拿到同一個：%q %v", again, err)
	}
	if other, _ := benchToken(filepath.Join(t.TempDir(), "token")); other == first {
		t.Error("每一套要不一樣")
	}
}
