package runner

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCutLogs(t *testing.T) {
	root := t.TempDir()
	r := New(func() {})
	if x, err := Used(filepath.Join(root, "還沒有")); err != nil || x.Bytes != 0 {
		t.Errorf("還沒啟動過得到 %+v %v", x, err)
	}
	now := time.Now()
	put := func(name string, ago time.Duration) string {
		t.Helper()
		path := filepath.Join(root, "shop-1", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-ago), now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	day := 24 * time.Hour
	old, recent := put("a.log", 10*day), put("b.log", time.Hour)
	other := put("筆記.txt", 10*day)
	busy := put("c.log", 10*day) // 很久沒有印東西，但是還在跑
	r.jobs = append(r.jobs, &job{log: &logFile{path: busy}})

	if x, err := Used(root); err != nil || x.Bytes != 15 || now.Sub(x.Oldest) < 9*day {
		t.Errorf("得到 %+v %v", x, err)
	}
	there := func(path string) bool { _, err := os.Stat(path); return err == nil }
	asked, err := r.Cut(root, now.Add(-7*day), false)
	if err != nil || asked.Count != 1 || asked.Bytes != 5 || !there(old) {
		t.Fatalf("先問得到 %+v %v", asked, err)
	}
	if done, err := r.Cut(root, now.Add(-7*day), true); err != nil || done != asked || there(old) || !there(recent) || !there(busy) {
		t.Errorf("清掉 %+v %v", done, err)
	}
	if done, err := r.Cut(root, time.Time{}, true); err != nil || done.Count != 1 || there(recent) || !there(busy) || !there(other) {
		t.Errorf("全部清掉時，還在跑的和別的檔案要留著：%+v %v", done, err)
	}
}
