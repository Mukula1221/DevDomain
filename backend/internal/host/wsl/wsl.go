// Package wsl 連到 Windows 上的 WSL，執行裡面的 docker 和 podman。
// 裡面的寫成 docker@Ubuntu，後面是 WSL 的名稱。沒有 @ 的是這台電腦自己的。
package wsl

import (
	"bytes"
	"cmp"
	"context"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// program 用名稱就好，Windows 會放在一定找得到的地方。
const program = "wsl.exe"

// Programs 是裡面會去問的指令。
var Programs = []string{"docker", "podman"}

var engine = regexp.MustCompile(`^(docker|podman)(?:@([A-Za-z0-9_][A-Za-z0-9._-]*))?$`)

// Valid 是寫法對不對。名稱會變成指令的參數。
func Valid(name string) bool { return engine.MatchString(name) }

// Split 拆成指令和在哪個 WSL 裡，不在 WSL 裡的 distro 是空白。
func Split(name string) (command, distro string) {
	command, distro, _ = strings.Cut(name, "@")
	return command, distro
}

// Join 跟 Split 相反。
func Join(command, distro string) string {
	if distro == "" {
		return command
	}
	return command + "@" + distro
}

// File 是拿來當檔名的名稱，在 WSL 裡的後面寫是哪一個。
func File(name, engine string) string {
	_, distro := Split(engine)
	return Join(name, distro)
}

// Engines 是某個 WSL 裡的每個指令。
func Engines(distro string) (out []string) {
	for _, p := range Programs {
		out = append(out, Join(p, distro))
	}
	return out
}

// Command 是執行這台電腦或某個 WSL 裡的 docker、podman。
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	command, args := Args(name, args...)
	cmd := exec.CommandContext(ctx, command, args...)
	if command == program {
		cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	}
	return cmd
}

// Args 是要執行的程式和參數。在 WSL 裡的不經過 shell，參數不會被改掉。
func Args(name string, args ...string) (string, []string) {
	command, distro := Split(name)
	if distro == "" {
		return command, args
	}
	return program, append([]string{"-d", distro, "--cd", "/", "--exec", command}, args...)
}

// NotFound 是 WSL 裡沒有這個程式。
func NotFound(said string) bool { return strings.Contains(said, "execvpe(") }

var drive = regexp.MustCompile(`^([A-Za-z]):[\\/]`)

// share 是 Windows 看到的 WSL 裡面，例如 \\wsl.localhost\Ubuntu\home。
var share = regexp.MustCompile(`(?i)^[\\/]{2}wsl(?:\.localhost|\$)[\\/][^\\/]+`)

// Path 把 C:\work 換成裡面看到的 /mnt/c/work。已經是裡面的寫法就不變。
func Path(windows string) string {
	if inside := share.FindString(windows); inside != "" {
		return "/" + strings.TrimPrefix(strings.ReplaceAll(windows[len(inside):], `\`, "/"), "/")
	}
	m := drive.FindStringSubmatch(windows)
	if m == nil {
		return windows
	}
	return "/mnt/" + strings.ToLower(m[1]) + "/" + strings.ReplaceAll(windows[len(m[0]):], `\`, "/")
}

var mounted = regexp.MustCompile(`^/mnt/([a-z])(/.*)?$`)

// Local 跟 Path 相反，是從 Windows 打開裡面某個檔案要用的位置。distro 空白或已經是 Windows 的寫法就不變。
func Local(distro, path string) string {
	if distro == "" || !strings.HasPrefix(path, "/") {
		return path
	}
	if m := mounted.FindStringSubmatch(path); m != nil {
		return strings.ToUpper(m[1]) + `:` + strings.ReplaceAll(cmp.Or(m[2], "/"), "/", `\`)
	}
	return `\\wsl.localhost\` + distro + strings.ReplaceAll(path, "/", `\`)
}

// others 是別的軟體自己用的，裡面的 container 用這台電腦的 docker 或 podman 就看得到。
var others = []string{"docker-desktop", "rancher-desktop", "podman-"}

func ours(distro string) bool {
	return distro != "" && Valid(Join("docker", distro)) && !slices.ContainsFunc(others, func(prefix string) bool { return strings.HasPrefix(distro, prefix) })
}

// Running 是裡面哪幾個開著。只問系統，不會把它們叫醒。
func Running(ctx context.Context, installed []string, hide func(*exec.Cmd)) []string {
	cmd := exec.CommandContext(ctx, program, "-l", "-q", "--running")
	cmd.Env = append(os.Environ(), "WSL_UTF8=1")
	hide(cmd)
	out, _ := cmd.Output() // 都沒有開的時候結束代碼不是 0
	var up []string
	for line := range strings.Lines(plain(out)) { // 可能夾雜警告，只認得裝過的
		if name := strings.TrimSpace(line); slices.Contains(installed, name) {
			up = append(up, name)
		}
	}
	return up
}

// plain 看懂 wsl.exe 印的。舊版不認得 WSL_UTF8，一律印 UTF-16。
func plain(b []byte) string {
	if utf8.Valid(b) && !bytes.ContainsRune(b, 0) {
		return string(b)
	}
	return string(bytes.ReplaceAll(b, []byte{0}, nil))
}

// Hold 接一條連線，讓 WSL 不會因為沒有人用而關掉。關掉連線就放開，DevDomain 結束時也會。
func Hold(distro string, hide func(*exec.Cmd)) (io.Closer, <-chan struct{}, error) {
	cmd := exec.Command(program, "-d", distro, "--cd", "/", "--exec", "cat")
	hide(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	ended := make(chan struct{})
	go func() {
		cmd.Wait()
		close(ended)
	}()
	return in, ended, nil
}
