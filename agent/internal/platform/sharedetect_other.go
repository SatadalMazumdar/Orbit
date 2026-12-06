// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// ScreenShareApp: other systems don't look for screen sharing in other apps yet (PROTOCOL 48); privacy mode still
// turns on by itself while a paired device views this screen through Orbit.
func ScreenShareApp() string { return "" }
