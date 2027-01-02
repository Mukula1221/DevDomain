package filesys

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

const holdEnv = "FILESYS_TEST_HOLD"

// 有這個環境變數時，測試的執行檔當成「另一個程式」用：拿著鎖不放，等人來關掉
func TestMain(m *testing.M) {
	if path := os.Getenv(holdEnv); path != "" {
		if _, err := Lock(path); err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		os.Stdout.WriteString("ready")
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func held(t *testing.T, path, when string) {
	t.Helper()
	unlock, err := TryLock(path)
	if err == nil {
		unlock()
	}
	if !errors.Is(err, ErrLocked) {
		t.Errorf("%s要拿到 ErrLocked，得到 %v", when, err)
	}
}

func TestTryLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json.lock")
	unlock, err := TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	held(t, path, "別人拿著時")
	unlock()
	unlock, err = TryLock(path)
	if err != nil {
		t.Fatalf("放開之後要拿得到：%v", err)
	}
	unlock()
}

func TestLockWaits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json.lock")
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan error)
	go func() {
		unlock, err := Lock(path)
		if err == nil {
			unlock()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("別人還拿著，不能回來：%v", err)
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-got:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("放開之後要拿得到")
	}
}

func TestUnlockTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json.lock")
	first, err := TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	first()
	second, err := TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	first()
	held(t, path, "第一個人多放開一次之後，")
	second()
}

func TestLockMissingFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "config.json.lock")
	for name, lock := range map[string]func(string) (func(), error){"Lock": Lock, "TryLock": TryLock} {
		if _, err := lock(path); !errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrLocked) {
			t.Errorf("%s 得到 %v", name, err)
		}
	}
}

func TestLockOtherProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json.lock")
	other := exec.Command(os.Args[0])
	other.Env = append(os.Environ(), holdEnv+"="+path)
	other.Stderr = os.Stderr
	out, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer other.Wait()
	defer other.Process.Kill()
	if n, err := out.Read(make([]byte, 16)); n == 0 {
		t.Fatalf("另一個程式沒有拿到：%v", err)
	}
	held(t, path, "另一個程式拿著時")

	if err := other.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		unlock, err := TryLock(path)
		if err == nil {
			unlock()
			return
		}
		if time.Now().After(end) {
			t.Fatalf("那個程式當掉之後要拿得到：%v", err)
		}
	}
}

// 說明寫了要另外用一個檔來鎖。沒有照做的話，Windows 上存不進去，但是不能弄壞原本的內容。
func TestLockTheFileItself(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.json")
	if err := WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	unlock, err := TryLock(file)
	if err != nil {
		t.Fatal(err)
	}
	err = WriteFile(file, []byte("new"), 0o600)
	unlock()
	if runtime.GOOS == "windows" {
		if err == nil {
			t.Error("Windows 上存不進去，要回傳錯誤")
		}
		contains(t, file, "old")
		return
	}
	if err != nil {
		t.Error(err)
	}
	contains(t, file, "new")
}

// 有人會把放開的函式丟掉，想一路鎖到程式結束。
func TestLockWithoutKeepingUnlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.lock")
	if _, err := TryLock(path); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
	held(t, path, "沒有放開，回收記憶體之後")
	// Windows 上開著的檔刪不掉，測試用的資料夾會清不乾淨
	holding.Range(func(f, _ any) bool {
		if f := f.(*os.File); f.Name() == path {
			holding.Delete(f)
			f.Close()
		}
		return true
	})
}
