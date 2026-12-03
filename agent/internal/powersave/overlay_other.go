// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && !amd64 && !arm64

package powersave

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// overlayArgs passes a GUID by value: x86 stdcall pushes the 16-byte struct onto the stack as four dwords.
func overlayArgs(g *windows.GUID) []uintptr {
	w := (*[4]uint32)(unsafe.Pointer(g))
	return []uintptr{uintptr(w[0]), uintptr(w[1]), uintptr(w[2]), uintptr(w[3])}
}
