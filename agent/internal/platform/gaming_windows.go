// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import "unsafe"

// GameRunning: a full-screen game or app has the screen (SHQueryUserNotificationState: QUNS_BUSY or
// QUNS_RUNNING_D3D_FULL_SCREEN; a presentation doesn't count). Gaming mode's automatic switch (docs/NOTES.md 6).
func GameRunning() bool {
	if procSHQueryUserNotificationState.Find() != nil {
		return false
	}
	var st uint32
	hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&st)))
	return hr == 0 && (st == 2 || st == 3)
}
