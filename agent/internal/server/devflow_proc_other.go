// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package server

import (
	"os/exec"
	"syscall"
)

// hideCmd puts a command with output in its own process group, so Stop ends everything it started (PROTOCOL 28.1).
func hideCmd(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killTree ends the command's process group, falling back to the process alone.
func killTree(c *exec.Cmd) error {
	if c.Process == nil {
		return nil
	}
	if err := syscall.Kill(-c.Process.Pid, syscall.SIGKILL); err == nil {
		return nil
	}
	return c.Process.Kill()
}

// listProcs is this user's processes (ps -x): id, parent, program name (no command lines).
func listProcs() ([]procInfo, error) {
	data, err := exec.Command("ps", "-x", "-o", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil, err
	}
	return parsePS(data), nil
}
