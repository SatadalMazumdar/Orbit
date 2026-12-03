// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin

package platform

// SystemAccent: no system accent here.
func SystemAccent() (uint32, bool) { return 0, false }

func themeChanged() {}
