// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The input desktop (PROTOCOL 48.4): Windows shows UAC prompts and the sign-in screen on the secure desktop
// ("Winlogon"), a separate desktop that capture and SendInput only reach from a thread attached to it. The elevated
// screen helper (SYSTEM) follows it; the normal Orbit can't open it.

var (
	procGetThreadDesktop = user32.NewProc("GetThreadDesktop") // OpenInputDesktop, CloseDesktop: screenshots_windows.go
	procSetThreadDesktop = user32.NewProc("SetThreadDesktop")
)

const (
	uoiName             = 2
	desktopReadObjects  = 0x0001
	desktopFollowAccess = 0x01FF | 0x000F0000 // DESKTOP_ALL_ACCESS (SetThreadDesktop, GDI capture and input)
)

// threadDesk is the desktop handle each thread was moved to (closed when it moves on).
var threadDesk struct {
	sync.Mutex
	m map[uint32]uintptr
}

func deskName(h uintptr) string {
	var buf [128]uint16
	var n uint32
	r, _, _ := procGetUserObjectInformationW.Call(h, uoiName, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func threadDeskName() string {
	h, _, _ := procGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	if h == 0 {
		return ""
	}
	return deskName(h) // GetThreadDesktop's handle isn't closed
}

// InputDesktopChanged reports whether the input desktop differs from the calling thread's.
func InputDesktopChanged() bool {
	in, _, _ := procOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if in == 0 {
		return false // not allowed to see it (not the helper): nothing to follow
	}
	defer procCloseDesktop.Call(in)
	name := deskName(in)
	return name != "" && !strings.EqualFold(name, threadDeskName())
}

// FollowInputDesktop moves the calling (locked) thread to the input desktop; true when it switched. It fails (false)
// while the thread owns windows or hooks, and for processes that may not open the secure desktop.
func FollowInputDesktop() bool {
	in, _, _ := procOpenInputDesktop.Call(0, 0, desktopFollowAccess)
	if in == 0 {
		return false
	}
	name := deskName(in)
	if name == "" || strings.EqualFold(name, threadDeskName()) {
		procCloseDesktop.Call(in)
		return false
	}
	if r, _, _ := procSetThreadDesktop.Call(in); r == 0 {
		procCloseDesktop.Call(in)
		return false
	}
	tid := windows.GetCurrentThreadId()
	threadDesk.Lock()
	if threadDesk.m == nil {
		threadDesk.m = map[uint32]uintptr{}
	}
	old := threadDesk.m[tid]
	threadDesk.m[tid] = in
	threadDesk.Unlock()
	if old != 0 {
		procCloseDesktop.Call(old)
	}
	return true
}
