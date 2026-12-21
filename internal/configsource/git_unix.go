//go:build unix

package configsource

import (
	"os/exec"
	"syscall"
)

// isolate runs cmd in a new session. Without a controlling terminal, ssh
// fails on an unknown host key or a locked key instead of prompting on
// /dev/tty (which would hang a `plumb serve` started from a terminal). At
// the deadline the whole process group is killed, ssh and remote helpers
// included, not just git.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
