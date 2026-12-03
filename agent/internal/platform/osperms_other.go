// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !windows

package platform

// OSPerms: no OS privacy permissions to show outside macOS and Windows.
func OSPerms() []OSPerm { return nil }

// OpenOSPerm: nothing to open outside macOS and Windows.
func OpenOSPerm(id string) error { return ErrUnsupported }
