// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// trayLight: only Windows puts the battery ring in its tray (trayring.go); the light/dark check is Windows' own.
func trayLight() bool { return false }

// windowRingChanged: the dashboard window's icon follows the tray ring on Windows only.
func windowRingChanged() {}
