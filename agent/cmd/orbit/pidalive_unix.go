// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package main

import "syscall"

// pidAlive: a process with this id is running.
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM // EPERM: it exists, we just may not signal it
}
