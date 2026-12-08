//go:build !windows

package engine

import (
	"os/exec"
	"syscall"
)

func hideWindow(cmd *exec.Cmd) {}

// startGroup puts Claude Code in its own process group so Stop kills its children too.
func startGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killTree(pid int) {
	if pid > 0 {
		syscall.Kill(-pid, syscall.SIGKILL)
		syscall.Kill(pid, syscall.SIGKILL)
	}
}

func pidAlive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}
