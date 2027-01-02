package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"devdomain/internal/release"
)

// published 是發布頁上有一版新的。
func published(version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/latest/download/devdomain.json" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(release.Manifest{
			Version: version, Zip: release.File{Name: "x.zip", SHA256: strings.Repeat("a", 64), Size: 1},
			Notes: []release.Note{{Version: version, Date: "2026-12-30", Text: "- 新功能"}},
		})
	})
}

func TestNewReleaseIsShownUntilSkipped(t *testing.T) {
	c := open(t, published("0.2.0"))
	look := func() release.Status {
		var s struct{ Release release.Status }
		c.want(c.send("GET", "/api/state", nil), http.StatusOK, &s)
		return s.Release
	}
	if s := look(); s.Newer || s.Current != "0.1.0" {
		t.Errorf("還沒查過，得到 %+v", s)
	}
	c.want(c.send("POST", "/api/release/check", nil), http.StatusOK, nil)
	if s := look(); !s.Newer || s.Latest != "0.2.0" || len(s.Notes) != 1 {
		t.Errorf("得到 %+v", s)
	}
	if got := c.s.Engine.NewRelease(); got != "0.2.0" {
		t.Errorf("右下角也要知道，得到 %q", got)
	}
	c.want(c.send("POST", "/api/release/skip", map[string]string{"version": "0.2.0"}), http.StatusOK, nil)
	if s := look(); !s.Skipped || c.s.Engine.NewRelease() != "" {
		t.Errorf("略過之後不用再提醒，得到 %+v", s)
	}
	c.want(c.send("POST", "/api/release/nope", nil), http.StatusNotFound, nil)
}

func TestReleaseCheckSaysWhyItFailed(t *testing.T) {
	c := open(t, nil)
	c.want(c.send("POST", "/api/release/check", nil), http.StatusBadGateway, nil)
}

func TestConnectScriptInstallsTheSameVersion(t *testing.T) {
	c := open(t, nil)
	c.s.Version = "0.17.0"
	get := func(path string) string {
		w := c.send("GET", path, nil)
		c.want(w, http.StatusOK, nil)
		return w.Body.String()
	}
	if got := get("/connect.ps1"); !strings.Contains(got, "$version = '0.17.0'") {
		t.Errorf("要裝目前這一版，得到\n%s", got)
	}
	if got := get("/connect.sh"); !strings.Contains(got, "\n  version=0.17.0 #") || !strings.HasPrefix(got, "#!/bin/sh\n") {
		t.Errorf("要裝目前這一版，得到\n%s", got)
	}
	c.want(c.send("GET", "/connect.ps1", nil, "Host", "evil.test"), http.StatusForbidden, nil)
	c.s.Version = "dev"
	c.want(c.send("GET", "/connect.sh", nil), http.StatusNotFound, nil)
}
