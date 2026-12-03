// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import "unsafe"

// What the call island (callpopup_windows.go) and the media island (mediaisland_windows.go) share on Windows.

// islandPrefsChanged: both islands re-read their settings (SetIslandPrefs).
func islandPrefsChanged() {
	mediaPrefsChanged()
	callIslandPrefsChanged()
}

// captureAffinity is the display affinity for island.inShare: none (in screen shares and recordings), or excluded
// from capture (WDA_EXCLUDEFROMCAPTURE, Windows 10 2004+).
func captureAffinity(inShare bool) uintptr {
	if inShare {
		return 0 // WDA_NONE
	}
	return wdaExcludeCapture
}

// mediaShare sets the media island's display affinity for island.inShare when it changed (window thread).
func mediaShare(inShare bool) {
	if a := int(captureAffinity(inShare)); mw.hwnd != 0 && mw.share != a {
		procSetWindowDisplayAffinity.Call(mw.hwnd, uintptr(a)) // best effort
		mw.share = a
	}
}

// fullScreenBusy: a full-screen app, game or presentation runs (SHQueryUserNotificationState: QUNS_BUSY,
// QUNS_RUNNING_D3D_FULL_SCREEN, QUNS_PRESENTATION_MODE). The islands then don't peek, show their bar or watch the
// edge (docs/SYNC.md 2a).
func fullScreenBusy() bool {
	if procSHQueryUserNotificationState.Find() != nil {
		return false
	}
	var st uint32
	hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&st)))
	return hr == 0 && st >= 2 && st <= 4
}
