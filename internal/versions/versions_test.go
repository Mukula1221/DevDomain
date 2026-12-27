package versions

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeCaddy(version string) string {
	return "#!/bin/sh\n[ \"$1\" = version ] && echo '" + version + " h1:test='\n"
}

func archive(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range [][2]string{{"LICENSE", "x"}, {name, content}} {
		if err := tw.WriteHeader(&tar.Header{Name: f[0], Mode: 0o644, Size: int64(len(f[1])), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeGitHub 模擬 GitHub 的發布頁。
type fakeGitHub struct {
	latest   string
	files    map[string][]byte
	cutAfter int // 大於 0 時，壓縮檔送到一半就斷線
}

func (g *fakeGitHub) publish(t *testing.T, version, inner, content string) {
	t.Helper()
	if g.files == nil {
		g.files = map[string][]byte{}
	}
	plain := strings.TrimPrefix(version, "v")
	tgz := archive(t, inner, content)
	name := fmt.Sprintf("caddy_%s_linux_amd64.tar.gz", plain)
	g.latest = version
	g.files[version+"/"+name] = tgz
	g.files[version+"/caddy_"+plain+"_checksums.txt"] = fmt.Appendf(nil, "%x  other.zip\n%x  %s\n", sha512.Sum512(nil), sha512.Sum512(tgz), name)
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/latest" {
		if g.latest == "" {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		http.Redirect(w, r, "/tag/"+g.latest, http.StatusFound)
		return
	}
	b, ok := g.files[strings.TrimPrefix(r.URL.Path, "/download/")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(b)))
	if g.cutAfter > 0 && strings.HasSuffix(r.URL.Path, ".tar.gz") {
		w.Write(b[:g.cutAfter])
		panic(http.ErrAbortHandler)
	}
	w.Write(b)
}

func setup(t *testing.T, g *fakeGitHub, bundled string) (*Manager, string) {
	t.Helper()
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	seed := filepath.Join(t.TempDir(), "caddy")
	if err := os.WriteFile(seed, []byte(fakeCaddy(bundled)), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	m, err := Open(dir, seed, Source{HTTP: srv.Client(), LatestURL: srv.URL + "/latest", DownloadURL: srv.URL + "/download", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	return m, dir
}

func first(t *testing.T, m *Manager) string {
	t.Helper()
	if err := m.EnsureFirst(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	bin, v := m.Active()
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("執行檔不在：%v", err)
	}
	return v
}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, "bin", ".tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestNewer(t *testing.T) {
	order := []string{"v2.9.1", "v2.10.0", "v2.10.2", "v2.11.9", "v3.0.0"}
	for i := range order {
		for j := range order {
			if Newer(order[i], order[j]) != (i > j) {
				t.Errorf("Newer(%s, %s) 不對", order[i], order[j])
			}
		}
	}
	for _, bad := range []string{"v2.12.0-beta.1", "2.12.0", "", "v2.12", "v2.12.0/../x"} {
		if Newer(bad, "v2.0.0") {
			t.Errorf("%q 不是穩定版，不能當成新版", bad)
		}
	}
}

func TestFirstStartUsesLatestStable(t *testing.T) {
	g := &fakeGitHub{}
	g.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.12.0"))
	m, dir := setup(t, g, "v2.11.9")
	if v := first(t, m); v != "v2.12.0" {
		t.Errorf("得到 %s", v)
	}
	if s := m.Status(); s.Newer || s.Previous != "" || s.Current != "v2.12.0" {
		t.Errorf("得到 %+v", s)
	}
	if l := leftovers(t, dir); len(l) > 0 {
		t.Errorf("留下暫存檔 %v", l)
	}
}

func TestFirstStartFallsBackToBundled(t *testing.T) {
	broken := &fakeGitHub{}
	broken.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.12.0"))
	broken.cutAfter = 20
	same := &fakeGitHub{}
	same.publish(t, "v2.11.9", "caddy", "不會被下載")
	for name, g := range map[string]*fakeGitHub{"查不到": {}, "下載中斷": broken, "已經是最新": same} {
		t.Run(name, func(t *testing.T) {
			m, dir := setup(t, g, "v2.11.9")
			if v := first(t, m); v != "v2.11.9" {
				t.Errorf("得到 %s", v)
			}
			if l := leftovers(t, dir); len(l) > 0 {
				t.Errorf("留下暫存檔 %v", l)
			}
		})
	}
}

func TestLaterStartsKeepTheChosenVersion(t *testing.T) {
	g := &fakeGitHub{latest: "v2.11.9"}
	m, dir := setup(t, g, "v2.11.9")
	first(t, m)
	g.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.12.0"))

	again, err := Open(dir, m.seed, m.source)
	if err != nil {
		t.Fatal(err)
	}
	if v := first(t, again); v != "v2.11.9" {
		t.Errorf("使用者沒有要更新，卻變成 %s", v)
	}
}

func TestMissingBinaryIsRepaired(t *testing.T) {
	m, dir := setup(t, &fakeGitHub{latest: "v2.11.9"}, "v2.11.9")
	first(t, m)
	if err := os.RemoveAll(filepath.Join(dir, "bin", "v2.11.9")); err != nil {
		t.Fatal(err)
	}
	if v := first(t, m); v != "v2.11.9" {
		t.Errorf("得到 %s", v)
	}
}

func TestCheckSkipAndNotice(t *testing.T) {
	g := &fakeGitHub{latest: "v2.11.9"}
	m, _ := setup(t, g, "v2.11.9")
	first(t, m)
	g.latest = "v2.12.0"
	s, err := m.Check(t.Context())
	if err != nil || !s.Newer || s.Latest != "v2.12.0" || s.Skipped || s.CheckedAt.IsZero() || !strings.HasSuffix(s.NotesURL, "v2.12.0") {
		t.Fatalf("得到 %+v, %v", s, err)
	}
	if err := m.Skip("v2.12.0"); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(); !s.Newer || !s.Skipped {
		t.Errorf("略過之後得到 %+v", s)
	}
	g.latest = "v2.12.1"
	if s, _ := m.Check(t.Context()); s.Skipped || !s.Newer {
		t.Errorf("再下一版要重新通知，得到 %+v", s)
	}
	g.latest = ""
	s, err = m.Check(t.Context())
	if err == nil || s.CheckError == "" || s.Latest != "v2.12.1" || s.Current != "v2.11.9" {
		t.Errorf("查不到時要保留上次的結果，得到 %+v, %v", s, err)
	}
}

func TestInstallRejectsBadDownloads(t *testing.T) {
	cases := map[string]func(g *fakeGitHub){
		"檢查碼不對": func(g *fakeGitHub) {
			g.files["v2.12.0/caddy_2.12.0_linux_amd64.tar.gz"] = archive(t, "caddy", fakeCaddy("v2.12.0")+"# 被改過")
		},
		"下載中斷":       func(g *fakeGitHub) { g.cutAfter = 30 },
		"沒有 caddy":   func(g *fakeGitHub) { g.publish(t, "v2.12.0", "other", "x") },
		"版本跟檔名不一樣":   func(g *fakeGitHub) { g.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.0.0")) },
		"沒有檢查碼的檔案":   func(g *fakeGitHub) { delete(g.files, "v2.12.0/caddy_2.12.0_checksums.txt") },
		"檢查碼裡沒有這個檔案": func(g *fakeGitHub) { g.files["v2.12.0/caddy_2.12.0_checksums.txt"] = []byte("abc  other\n") },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			g := &fakeGitHub{latest: "v2.11.9"}
			m, dir := setup(t, g, "v2.11.9")
			first(t, m)
			g.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.12.0"))
			breakIt(g)
			if err := m.Install(t.Context(), "v2.12.0", nil); err == nil {
				t.Fatal("應該報錯")
			}
			if _, v := m.Active(); v != "v2.11.9" {
				t.Errorf("版本變成 %s", v)
			}
			if err := m.Switch("v2.12.0"); err == nil {
				t.Error("沒裝好的版本不能切換")
			}
			if l := leftovers(t, dir); len(l) > 0 {
				t.Errorf("留下暫存檔 %v", l)
			}
		})
	}
	m, _ := setup(t, &fakeGitHub{latest: "v2.11.9"}, "v2.11.9")
	if err := m.Install(t.Context(), "../../evil", nil); err == nil {
		t.Error("奇怪的版本號要擋掉")
	}
}

func TestUpdateConfirmAndRollback(t *testing.T) {
	g := &fakeGitHub{latest: "v2.11.9"}
	m, dir := setup(t, g, "v2.11.9")
	first(t, m)
	var last, total int64
	for _, v := range []string{"v2.12.0", "v2.13.0"} {
		g.publish(t, v, "caddy", fakeCaddy(v))
		if err := m.Install(t.Context(), v, func(d, n int64) { last, total = d, n }); err != nil {
			t.Fatal(err)
		}
		if err := m.Switch(v); err != nil {
			t.Fatal(err)
		}
		if !m.OnTrial() {
			t.Error("剛切換完要等確認")
		}
		if err := m.Confirm(); err != nil {
			t.Fatal(err)
		}
	}
	if last != total || total == 0 {
		t.Errorf("進度 %d/%d", last, total)
	}
	if s := m.Status(); s.Current != "v2.13.0" || s.Previous != "v2.12.0" || m.OnTrial() {
		t.Errorf("得到 %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "bin", "v2.11.9")); !errors.Is(err, os.ErrNotExist) {
		t.Error("只留目前和上一版，更舊的要刪掉")
	}
	if err := m.Switch("v2.12.0"); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(); s.Current != "v2.12.0" || s.Previous != "v2.13.0" {
		t.Errorf("換回上一版得到 %+v", s)
	}
}

func TestFailedTrialGoesBack(t *testing.T) {
	g := &fakeGitHub{latest: "v2.11.9"}
	m, _ := setup(t, g, "v2.11.9")
	first(t, m)
	g.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.12.0"))
	if err := errors.Join(m.Install(t.Context(), "v2.12.0", nil), m.Switch("v2.12.0"), m.Revert()); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(); s.Current != "v2.11.9" || s.Previous != "" || m.OnTrial() {
		t.Errorf("得到 %+v", s)
	}
}

// cmd 版換成 Caddy 之後沒有人看守，只能靠下一次啟動的時間判斷新版是不是一直當掉。
func TestBeforeExecNoticesCrashLoop(t *testing.T) {
	g := &fakeGitHub{latest: "v2.11.9"}
	m, _ := setup(t, g, "v2.11.9")
	first(t, m)
	g.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.12.0"))
	clock := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }

	if err := errors.Join(m.Install(t.Context(), "v2.12.0", nil), m.Switch("v2.12.0")); err != nil {
		t.Fatal(err)
	}
	if reverted, err := m.BeforeExec(); reverted || err != nil {
		t.Fatalf("第一次啟動新版：%v %v", reverted, err)
	}
	clock = clock.Add(5 * time.Second)
	if reverted, err := m.BeforeExec(); !reverted || err != nil {
		t.Fatalf("五秒內又重開，應該退回：%v %v", reverted, err)
	}
	if _, v := m.Active(); v != "v2.11.9" {
		t.Errorf("得到 %s", v)
	}

	if err := m.Switch("v2.12.0"); err != nil {
		t.Fatal(err)
	}
	m.BeforeExec()
	if err := m.Settle(); err != nil || !m.OnTrial() {
		t.Errorf("剛啟動還不能確定沒問題：%v", err)
	}
	clock = clock.Add(10 * time.Minute)
	if reverted, _ := m.BeforeExec(); reverted || m.OnTrial() {
		t.Error("跑了十分鐘才重開，應該當成沒問題")
	}
}

func TestSettleConfirmsAfterAWhile(t *testing.T) {
	g := &fakeGitHub{latest: "v2.11.9"}
	m, _ := setup(t, g, "v2.11.9")
	first(t, m)
	g.publish(t, "v2.12.0", "caddy", fakeCaddy("v2.12.0"))
	clock := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	if err := errors.Join(m.Install(t.Context(), "v2.12.0", nil), m.Switch("v2.12.0")); err != nil {
		t.Fatal(err)
	}
	m.BeforeExec()
	clock = clock.Add(time.Minute)
	if err := m.Settle(); err != nil || m.OnTrial() {
		t.Errorf("跑了一分鐘要當成沒問題：%v", err)
	}
	if s := m.Status(); s.Current != "v2.12.0" || s.Previous != "v2.11.9" {
		t.Errorf("得到 %+v", s)
	}
}
