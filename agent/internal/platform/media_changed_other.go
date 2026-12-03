// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin

package platform

// SetMediaChanged is the Mac's hook for a player's playback notification (media_darwin.go); elsewhere nothing
// reports a change by itself, so f never runs.
func SetMediaChanged(f func()) {}
