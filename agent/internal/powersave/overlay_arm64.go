// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && arm64

package powersave

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// overlayArgs passes a GUID by value: on ARM64 a 16-byte struct travels in two general registers (x0, x1).
func overlayArgs(g *windows.GUID) []uintptr {
	w := (*[2]uint64)(unsafe.Pointer(g))
	return []uintptr{uintptr(w[0]), uintptr(w[1])}
}
