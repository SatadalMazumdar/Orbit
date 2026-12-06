// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "golang.org/x/sys/windows"

// ScreenShareApp names the app sharing this screen now ("Zoom", "Google Chrome"), "" when none seems to: the
// visible top-level windows' titles and programs, through shareApp (PROTOCOL 48). Orbit's own windows don't count.
func ScreenShareApp() string {
	hwnds, err := topWindows()
	if err != nil {
		return ""
	}
	self := windows.GetCurrentProcessId()
	for _, h := range hwnds {
		if vis, _, _ := procIsWindowVisible.Call(h); vis == 0 || cloaked(h) {
			continue
		}
		pid := windowPID(h)
		if pid == self {
			continue
		}
		title := WindowTitle(uint64(h))
		if title == "" {
			continue
		}
		if app := shareApp(title, processPath(pid)); app != "" {
			return app
		}
	}
	return ""
}
