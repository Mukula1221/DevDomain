//go:build unix

package sdk

import "os/exec"

const (
	suffix  = ""
	venvBin = "bin"
)

func hide(*exec.Cmd) {}
