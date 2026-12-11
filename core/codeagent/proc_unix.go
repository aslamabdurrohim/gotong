//go:build unix

package codeagent

import (
	"os/exec"
	"syscall"
)

// ownGroup runs cmd in its own process group, so stopping a job also stops
// the programs Claude Code started (node workers, shell commands).
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
