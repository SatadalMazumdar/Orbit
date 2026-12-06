// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// InputDesktopChanged reports whether the input desktop differs from the calling thread's (Windows only).
func InputDesktopChanged() bool { return false }

// FollowInputDesktop moves the calling (locked) thread to the input desktop; true when it switched (Windows only).
func FollowInputDesktop() bool { return false }
