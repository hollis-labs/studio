//go:build linux

package stage

import "syscall"

// parentDeath has the child killed if Studio dies without stopping it (a crash): the group
// leader goes, and Chrome's helpers and the instance's children follow it.
func parentDeath(a *syscall.SysProcAttr) { a.Pdeathsig = syscall.SIGKILL }
