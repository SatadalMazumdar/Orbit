// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin

package platform

// OnJumpTask is the macOS Dock menu hook (dockmenu_darwin.go); unused elsewhere.
var OnJumpTask func(task string)
