// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

// trayLight: the taskbar is light (Settings → Personalization → Colors → Windows mode), so the tray ring draws dark.
func trayLight() bool { return systemLight() }

// windowRingChanged asks the dashboard window (if open) to take the tray's ring as its icon, or its own back.
func windowRingChanged() {
	win.Lock()
	defer win.Unlock()
	if win.hwnd != 0 {
		procPostMessageW.Call(win.hwnd, wmWindowIcons, 0, 0)
	}
}

// ringWindowIcon is the tray's battery ring as an HICON of size px for the dashboard window's taskbar button and
// title bar (0 = no ring now: the exe's icon).
func ringWindowIcon(size int32) uintptr {
	list, light := currentTrayRing()
	if len(list) == 0 || size <= 0 {
		return 0
	}
	return iconFromPixels(int(size), trayRingARGB(list, int(size), light))
}
