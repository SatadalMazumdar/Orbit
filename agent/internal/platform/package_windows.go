// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Package identity. The Microsoft Store build runs as an MSIX package (docs/WINDOWS-STORE.md): Windows gives the
// process the package's AppUserModelID, so toasts, the Jump List and the taskbar use that one, and nothing is
// registered by hand (writes to HKCU and new files in AppData are private to a packaged app anyway). A direct
// download is never packaged; it keeps the explicit AppID "Orbit".

var procGetCurrentApplicationUserModelID = kernel32.NewProc("GetCurrentApplicationUserModelId")

// packageAUMID is the packaged app's AppUserModelID ("<package family name>!Orbit"), "" when not packaged.
var packageAUMID = sync.OnceValue(func() string {
	if procGetCurrentApplicationUserModelID.Find() != nil {
		return "" // Windows before 8
	}
	const errorInsufficientBuffer = 122 // APPMODEL_ERROR_NO_APPLICATION (15703): not packaged
	n := uint32(0)
	r, _, _ := procGetCurrentApplicationUserModelID.Call(uintptr(unsafe.Pointer(&n)), 0)
	if r != errorInsufficientBuffer || n == 0 || n > 1024 {
		return ""
	}
	buf := make([]uint16, n)
	if r, _, _ := procGetCurrentApplicationUserModelID.Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
})

// Packaged reports whether this process runs with package identity (the Microsoft Store build, installed).
func Packaged() bool { return packageAUMID() != "" }

// AppUserModelID is the id toasts, the Jump List and the windows use: the package's when packaged, else AppID.
func AppUserModelID() string {
	if id := packageAUMID(); id != "" {
		return id
	}
	return AppID
}

// launchExe is the exe shell entries (Jump List tasks) start: the packaged app through its execution alias
// (%LOCALAPPDATA%\Microsoft\WindowsApps\orbit.exe, which starts it with package identity; the exe under
// WindowsApps changes path with every update), else this exe.
func launchExe() (string, error) {
	if Packaged() {
		alias := filepath.Join(localAppData(), "Microsoft", "WindowsApps", "orbit.exe")
		if _, err := os.Lstat(alias); err == nil { // an app execution alias is a reparse point
			return alias, nil
		}
	}
	return os.Executable()
}
