package runner

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"devdomain/lang"
)

// 啟動不到這段時間就要停的話，直接關掉。server 還沒有東西要收尾，
// 而且 Windows 送 Ctrl+C 給剛開起來的程式時，可能會不見，甚至卡住好幾秒。
const brief = 2 * time.Second

// Hold 包在一個 server 外面，參數是最多等多久、要執行的指令。第二個是 -- 的話，後面是程式和它的參數，不經過 shell。
//
// 只有跟 server 在同一個主控台的程式才送得出 Ctrl+C，所以要多這一層。
// 標準輸入由 devdomain-host 拿著，關掉就是要停。devdomain-host 當掉時也會關掉，server 不會留在背景。
func Hold(args []string) int {
	direct := len(args) > 2 && args[1] == "--"
	if len(args) != 2 && !direct {
		return 2
	}
	wait, err := time.ParseDuration(args[0])
	if err != nil {
		fmt.Println(err)
		return 2
	}
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM) // 自己也會收到 Ctrl+C，不能跟著停
	ownConsole()
	cmd := Shell(args[1])
	if direct {
		cmd = exec.Command(args[2], args[3:]...)
	}
	alone(cmd)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	stdin, err := cmd.StdinPipe() // 一直開著。有些前端工具讀到標準輸入結束，就會自己關掉
	if err != nil {
		fmt.Println(err)
		return 1
	}
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		fmt.Println(lang.T("無法啟動：{why}", err).In(lang.Console()))
		return 1
	}
	exited, asked := make(chan struct{}), make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	go func() { io.Copy(io.Discard, os.Stdin); close(asked) }()
	select {
	case <-exited:
	case <-asked:
	}
	// 指令結束了，底下的程式可能還在收尾，所以都要等
	remains := func() bool {
		select {
		case <-exited:
			return left(cmd)
		default:
			return true
		}
	}
	if remains() && time.Since(begin) > brief {
		interrupt(cmd)
		stdin.Close()
		for end := time.Now().Add(wait); remains() && time.Now().Before(end); {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if remains() {
		kill(cmd)
	}
	<-exited
	return ExitCode(cmd.ProcessState)
}
