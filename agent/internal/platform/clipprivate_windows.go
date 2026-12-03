// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SetClipboardPrivate sets text like SetClipboardText but marked private, the way password managers do (PROTOCOL
// 27.2): ExcludeClipboardContentFromMonitorProcessing, CanIncludeInClipboardHistory = 0 and
// CanUploadToCloudClipboard = 0, so clipboard watchers (Orbit's sync and history, Windows clipboard history and
// cloud clipboard) leave it alone. "" just empties the clipboard.
func SetClipboardPrivate(text string) error {
	u, err := windows.UTF16FromString(strings.ReplaceAll(text, "\x00", ""))
	if err != nil {
		return err
	}
	f := clipFormats()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()
	if r, _, e := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard: %w", e)
	}
	if text == "" {
		return nil
	}
	// The markers go first: a watcher woken by the text then already sees them.
	zero := []byte{0, 0, 0, 0}
	for _, m := range []struct {
		format uintptr
		data   []byte
	}{{f.exclude, zero[:1]}, {f.history, zero}, {f.cloud, zero}} {
		if m.format != 0 {
			if err := setClipData(m.format, m.data); err != nil {
				return err
			}
		}
	}
	return setClipData(cfUnicodeText, unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2))
}

// setClipData hands a copy of data to the open clipboard as format.
func setClipData(format uintptr, data []byte) error {
	h, _, e := procGlobalAlloc.Call(gmemMoveable, uintptr(max(len(data), 1)))
	if h == 0 {
		return fmt.Errorf("GlobalAlloc: %w", e)
	}
	p, _, e := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("GlobalLock: %w", e)
	}
	copy(unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(data)), data)
	procGlobalUnlock.Call(h)
	if r, _, e := procSetClipboardData.Call(format, h); r == 0 {
		procGlobalFree.Call(h) // still ours: the system only takes ownership on success
		return fmt.Errorf("SetClipboardData: %w", e)
	}
	return nil
}
