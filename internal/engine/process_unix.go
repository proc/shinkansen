//go:build unix

package engine

import (
	"os/exec"
	"syscall"
)

// ownGroup starts the engine in a process group of its own, so that killGroup
// reaches everything it started: an engine run through a wrapper script is
// the script's child, and killing the script alone leaves the engine running
// with its threads and hash.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killGroup kills the engine and every process in its group.
func killGroup(cmd *exec.Cmd) {
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}
