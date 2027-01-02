//go:build unix

package runner

import "testing"

func TestExitCode(t *testing.T) {
	for command, want := range map[string]int{"exit 7": 7, "kill -9 $$": 137, "kill -TERM $$": 143} {
		cmd := Shell(command)
		cmd.Run()
		if got := ExitCode(cmd.ProcessState); got != want {
			t.Errorf("%s：得到 %d，要的是 %d", command, got, want)
		}
	}
}
