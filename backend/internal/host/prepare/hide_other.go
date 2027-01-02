//go:build !windows

package prepare

import "os/exec"

func hide(*exec.Cmd) {}
