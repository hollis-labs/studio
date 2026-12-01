//go:build unix && !linux

package stage

import "syscall"

func parentDeath(*syscall.SysProcAttr) {}
