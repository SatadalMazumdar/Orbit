// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// COM ids of the shell's ShellLink object (Start menu shortcut, "Send to" entries, pinned shortcuts).

var (
	procCoCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

	clsidShellLink  = mustGUID("{00021401-0000-0000-C000-000000000046}")
	iidIShellLinkW  = mustGUID("{000214F9-0000-0000-C000-000000000046}")
	iidIPersistFile = mustGUID("{0000010B-0000-0000-C000-000000000046}")
)

const (
	slotShellLinkSetDescription = 7 // IShellLinkW
	slotShellLinkSetWorkingDir  = 9
	slotShellLinkSetIcon        = 17
	slotShellLinkSetPath        = 20
	slotPersistFileSave         = 6 // IPersistFile
)

func shortcutPath() string {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
	if err != nil || dir == "" {
		dir = filepath.Join(knownFolder("APPDATA", windows.FOLDERID_RoamingAppData), "Microsoft", "Windows", "Start Menu", "Programs")
	}
	return filepath.Join(dir, appName+".lnk")
}
