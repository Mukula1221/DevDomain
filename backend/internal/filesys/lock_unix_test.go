//go:build unix

package filesys

import (
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// 開別的程式時，系統會先複製一份自己，開著的檔也帶過去。放開之後馬上要能再拿到。
func TestUnlockWhileStartingPrograms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	stop := make(chan struct{})
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					exec.Command("true").Run()
				}
			}
		})
	}
	defer wait.Wait()
	defer close(stop)
	for i := range 3000 {
		unlock, err := TryLock(path)
		if err != nil {
			t.Fatalf("第 %d 次拿不到：%v", i+1, err)
		}
		unlock()
	}
}
