package release

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devdomain/lang"
)

// fakeGitHub 模擬發布頁：latest 會轉到最新的那一版。
type fakeGitHub struct {
	latest string
	files  map[string][]byte
	down   bool
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if name, ok := strings.CutPrefix(r.URL.Path, "/latest/download/"); ok {
		http.Redirect(w, r, "/download/v"+g.latest+"/"+name, http.StatusFound)
		return
	}
	b, ok := g.files[strings.TrimPrefix(r.URL.Path, "/download/")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(b)
}

func (g *fakeGitHub) publish(t *testing.T, version string, zip []byte, edit func(*Manifest)) Manifest {
	t.Helper()
	m := Manifest{
		Version: version, Date: "2026-12-30", Zip: File{"DevDomain-" + version + ".zip", fmt.Sprintf("%x", sha256.Sum256(zip)), int64(len(zip))},
		Image: Image{"ghcr.io/mukula1221/devdomain", "sha256:" + strings.Repeat("a", 64)},
		Notes: []Note{{version, "2026-12-30", "- 新功能"}, {"0.17.0", "2026-12-29", "- 舊的"}},
	}
	if edit != nil {
		edit(&m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if g.files == nil {
		g.files = map[string][]byte{}
	}
	g.latest = version
	g.files["v"+version+"/devdomain.json"] = b
	g.files["v"+version+"/DevDomain-"+version+".zip"] = zip
	return m
}

func serve(t *testing.T, g *fakeGitHub) Source {
	t.Helper()
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return Source{HTTP: srv.Client(), Base: srv.URL}
}

func TestCheckFindsNewerVersionAndWhatChanged(t *testing.T) {
	g := &fakeGitHub{}
	g.publish(t, "0.18.0", []byte("zip"), nil)
	file := filepath.Join(t.TempDir(), "release.json")
	w := Watch(serve(t, g), "0.17.0", file)
	if !w.Due(24 * time.Hour) {
		t.Error("還沒查過，要查")
	}
	s, err := w.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !s.Newer || s.Latest != "0.18.0" || s.Skipped || len(s.Notes) != 1 || s.Notes[0].Version != "0.18.0" || !strings.HasSuffix(s.NotesURL, "/tag/v0.18.0") {
		t.Errorf("得到 %+v", s)
	}
	if w.Due(24*time.Hour) || w.Due(0) {
		t.Error("剛查過，或設成不檢查，都不用再查")
	}
	if err := w.Skip("0.18.0"); err != nil {
		t.Fatal(err)
	}
	if again := Watch(w.Source, "0.17.0", file).Status(); !again.Newer || !again.Skipped {
		t.Errorf("重開之後要記得略過了，得到 %+v", again)
	}
	if up := Watch(w.Source, "0.18.0", file).Status(); up.Newer || up.Skipped || len(up.Notes) != 0 {
		t.Errorf("更新之後就沒有新版了，得到 %+v", up)
	}
}

func TestCheckKeepsLastAnswerWhenGitHubIsDown(t *testing.T) {
	g := &fakeGitHub{}
	g.publish(t, "0.18.0", []byte("zip"), nil)
	w := Watch(serve(t, g), "0.17.0", filepath.Join(t.TempDir(), "release.json"))
	if _, err := w.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	g.down = true
	s, err := w.Check(t.Context())
	if err == nil || !s.Newer || s.CheckError == "" || s.Said(lang.English).CheckError == s.CheckError {
		t.Errorf("要留著上次的結果，也要說為什麼查不到。得到 %+v、%v", s, err)
	}
	if Watch(w.Source, "dev", w.file).Due(time.Hour) {
		t.Error("自己編的版本不用查")
	}
}

func TestManifestMustMakeSense(t *testing.T) {
	for name, edit := range map[string]func(*Manifest){
		"版本號格式錯誤":     func(m *Manifest) { m.Version = "latest" },
		"檔名帶路徑":       func(m *Manifest) { m.Zip.Name = "../x.zip" },
		"檢查碼不對":       func(m *Manifest) { m.Zip.SHA256 = "abc" },
		"沒有大小":        func(m *Manifest) { m.Zip.Size = 0 },
		"image 名稱像選項": func(m *Manifest) { m.Image.Name = "--privileged/x" },
		"image 雜湊不對":  func(m *Manifest) { m.Image.Digest = "latest" },
	} {
		t.Run(name, func(t *testing.T) {
			g := &fakeGitHub{}
			g.publish(t, "0.18.0", []byte("zip"), edit)
			if m, err := serve(t, g).Latest(t.Context()); err == nil {
				t.Errorf("應該要擋下來，得到 %+v", m)
			}
		})
	}
	g := &fakeGitHub{}
	g.publish(t, "0.18.0", []byte("zip"), func(m *Manifest) { m.Image = Image{} })
	if m, err := serve(t, g).Of(t.Context(), "0.18.0"); err != nil || m.Image.Ref() != "" {
		t.Errorf("沒有 image 的也可以更新，會自己建立。得到 %+v、%v", m, err)
	}
	if _, err := serve(t, g).Of(t.Context(), "../0.18.0"); err == nil {
		t.Error("版本號會放進網址，不能亂寫")
	}
}

func TestFetchChecksTheHash(t *testing.T) {
	g := &fakeGitHub{}
	want := []byte(strings.Repeat("zip", 1000))
	m := g.publish(t, "0.18.0", want, nil)
	s, file := serve(t, g), filepath.Join(t.TempDir(), "x.zip")
	var last int64
	if err := s.Fetch(t.Context(), m, file, func(done, total int64) { last = done * 100 / total }); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != string(want) || last != 100 {
		t.Errorf("下載的內容不對：%d bytes、進度 %d、%v", len(b), last, err)
	}
	for name, body := range map[string][]byte{"內容被換過": []byte(strings.Repeat("ZIP", 1000)), "多了東西": append(want, 'x'), "少了一半": want[:10]} {
		g.files["v0.18.0/DevDomain-0.18.0.zip"] = body
		if err := s.Fetch(context.Background(), m, file, nil); err == nil {
			t.Errorf("%s，應該要失敗", name)
		}
		if _, err := os.Stat(file); err == nil {
			t.Errorf("%s，檔案要丟掉", name)
		}
	}
}
