// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package platform

// SystemAccent is macOS' accent colour as 0xRRGGBB.
func SystemAccent() (uint32, bool) { return mxAccent(true), true }

// themeChanged: the Mac islands read the theme when they draw next.
func themeChanged() {}
