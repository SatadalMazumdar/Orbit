// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package server

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"orbit/internal/platform"
)

const createNoWindow = 0x08000000 // CREATE_NO_WINDOW: a console program gets no window

// hideCmd makes a command with output run without a window (PROTOCOL 28.1).
func hideCmd(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// killTree ends the command and everything it started (taskkill /T), falling back to the process alone.
func killTree(c *exec.Cmd) error {
	if c.Process == nil {
		return nil
	}
	dir, err := windows.GetSystemDirectory()
	if err == nil {
		k := platform.HiddenCommand(filepath.Join(dir, "taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid))
		if err = k.Run(); err == nil {
			return nil
		}
	}
	return c.Process.Kill()
}

// listProcs is every process in this Windows session: id, parent, exe name (no command lines).
func listProcs() ([]procInfo, error) {
	var mine uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &mine); err != nil {
		return nil, err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []procInfo
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		var sess uint32
		if e.ProcessID == 0 || windows.ProcessIdToSessionId(e.ProcessID, &sess) != nil || sess != mine {
			continue
		}
		out = append(out, procInfo{PID: int(e.ProcessID), PPID: int(e.ParentProcessID), Name: windows.UTF16ToString(e.ExeFile[:])})
	}
	return out, nil
}
