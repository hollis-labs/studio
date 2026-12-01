//go:build unix

package stage

import (
	"os/exec"
	"syscall"
)

func ownGroup(cmd *exec.Cmd) error {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	parentDeath(cmd.SysProcAttr)
	return nil
}

// signalGroup signals the process group pgid (never pgid 0 or 1, never this process's own).
func signalGroup(pgid int, kill bool) error {
	if pgid <= 1 || pgid == syscall.Getpgrp() {
		return syscall.EINVAL
	}
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(-pgid, sig)
}

// groupAlive reports whether any process is left in the group pgid.
func groupAlive(pgid int) bool {
	if pgid <= 1 {
		return false
	}
	return syscall.Kill(-pgid, 0) == nil
}
