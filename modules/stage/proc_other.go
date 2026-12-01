//go:build !unix

package stage

import "os/exec"

func ownGroup(*exec.Cmd) error    { return errNoProcessGroups }
func signalGroup(int, bool) error { return errNoProcessGroups }
func groupAlive(int) bool         { return false }
