// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// GameRunning: full-screen games are only noticed on Windows; elsewhere gaming mode is switched on by hand.
func GameRunning() bool { return false }
