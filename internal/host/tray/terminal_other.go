//go:build !windows

package tray

import (
	"os"
	"os/exec"
	"runtime"
)

// terminals 是 Linux 常見的終端機，和後面要接指令的寫法。第一個是 Debian 和 Ubuntu 讓使用者自己選的。
var terminals = [][]string{{"x-terminal-emulator", "-e"}, {"gnome-terminal", "--"}, {"konsole", "-e"}, {"ptyxis", "--"}, {"xfce4-terminal", "-x"}, {"kitty"}, {"alacritty", "-e"}, {"wezterm", "start", "--"}, {"foot"}, {"xterm", "-e"}}

// Terminal 開一個終端機執行 command。檔案放在 folder，name 會變成檔名，只能有英數字和 . _ - @。
func Terminal(folder, name string, command []string) error {
	if runtime.GOOS == "darwin" {
		file, err := script(folder, name+".command", "#!/bin/sh\nexec "+quoted(command, "'")+"\n")
		if err != nil {
			return err
		}
		return Open(file)
	}
	if distro := os.Getenv("WSL_DISTRO_NAME"); distro != "" { // 終端機在 Windows 上
		file, err := script(folder, name+".cmd", batch(name, append([]string{"wsl.exe", "-d", distro, "--cd", "/", "--exec"}, command...)))
		if err != nil {
			return err
		}
		return Open(file)
	}
	for _, t := range terminals {
		program, err := exec.LookPath(t[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(program, append(t[1:], command...)...)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	return noTerminal(command)
}
