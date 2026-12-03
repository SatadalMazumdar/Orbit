// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && amd64

package powersave

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// overlayArgs passes a GUID by value: the x64 calling convention passes a 16-byte struct as a pointer to a copy.
func overlayArgs(g *windows.GUID) []uintptr {
	return []uintptr{uintptr(unsafe.Pointer(g))}
}
