//go:build unix

package app

import (
	"os/exec"
	"syscall"
)

// ownGroup runs cmd in its own process group, so stopping a preview also
// stops the programs it started (npm starts node, which starts more).
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
