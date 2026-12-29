package runner

import (
	"io"
	"os"
	"os/exec"
)

// Leash 執行一個程式，標準輸入關掉就把它停掉。參數是程式和它的參數，不經過 shell。
//
// 給 ssh 用。標準輸入由 devdomain-host 拿著，devdomain-host 當掉時也會關掉，ssh 才不會留在背景佔著連線。
func Leash(args []string) int {
	if len(args) == 0 {
		return 2
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		return 1
	}
	go func() {
		io.Copy(io.Discard, os.Stdin)
		cmd.Process.Kill() // ssh 不用收尾，直接停就好
	}()
	cmd.Wait() // 結束代碼不是 0 也會回傳錯誤，下面看代碼就好
	return ExitCode(cmd.ProcessState)
}
