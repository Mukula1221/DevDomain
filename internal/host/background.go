package host

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"devdomain/internal/config"
)

const logLimit = 1 << 20

// Start 把自己放到背景，等到可以用才回來。已經有同一版、開在同樣的 port，就不用再開。
func Start(o Options) error {
	same := func(s State) bool {
		return s.Version == o.Version && s.Port == o.Port && s.HTTPSPort == o.HTTPSPort && s.UIPort == o.UIPort
	}
	if s, err := NewClient(o).State(); err == nil {
		if same(s) {
			return nil
		}
		if err := Stop(o); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return err
	}
	file := o.path("devdomain-host.log")
	if info, err := os.Stat(file); err == nil && info.Size() > logLimit {
		os.Remove(file) // 只是用來查問題的，太大就重新開始
	}
	log, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe, "serve")
	cmd.Dir, cmd.Stdout, cmd.Stderr = o.Dir, log, log
	if err := spawn(cmd); err != nil {
		return fmt.Errorf("devdomain-host 開不起來：%w", err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	for deadline := time.After(10 * time.Second); ; {
		if s, err := NewClient(o).State(); err == nil && same(s) {
			return nil
		}
		select {
		case <-exited:
			return fmt.Errorf("devdomain-host 開不起來：%s", lastLine(file))
		case <-deadline:
			return fmt.Errorf("等了 10 秒還沒好，原因可能在 %s", file)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func lastLine(file string) string {
	b, _ := os.ReadFile(file) // 讀不到就沒有原因可以說
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return lines[len(lines)-1]
}

// Stop 請背景的程式結束，等到真的停了才回來。
func Stop(o Options) error {
	client := NewClient(o)
	s, err := client.State()
	if errors.Is(err, ErrDown) {
		return nil
	}
	if err != nil {
		return err
	}
	limit := 5 * time.Second
	if n := s.ours(); n > 0 {
		fmt.Printf("正在停掉從 DevDomain 啟動的 %d 個 server\n", n)
		wait, _ := config.ParseDuration(s.Settings.StopWait) // 舊版沒有這個設定
		limit += wait + 5*time.Second
	}
	if err := client.send("POST", "quit", nil, nil); err != nil {
		return err
	}
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if _, err := client.State(); errors.Is(err, ErrDown) {
			return nil
		}
	}
	return errors.New("devdomain-host 停不下來")
}
