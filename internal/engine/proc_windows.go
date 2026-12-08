//go:build windows

package engine

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

const createNoWindow = 0x08000000

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// startGroup: on Windows the tree is killed with taskkill /T.
func startGroup(cmd *exec.Cmd) { hideWindow(cmd) }

func killTree(pid int) {
	if pid <= 0 {
		return
	}
	c := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
	hideWindow(c)
	c.Run()
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	c := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH")
	hideWindow(c)
	out, err := c.Output()
	return err == nil && strings.Contains(string(out), strconv.Itoa(pid))
}
