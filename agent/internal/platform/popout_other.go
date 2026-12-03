// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// OpenPopout: no pop-out window here (the page keeps the viewer in the Orbit window).
func OpenPopout(url string) bool { return false }

// ClosePopout: nothing to close.
func ClosePopout() {}
