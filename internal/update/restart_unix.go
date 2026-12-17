//go:build !windows

package update

import (
	"os"
	"syscall"
)

// Restart replaces the current process with a fresh run of exe and the same arguments.
func Restart(exe string) error { return syscall.Exec(exe, os.Args, os.Environ()) }
