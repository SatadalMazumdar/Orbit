// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin

package platform

// No quick launcher on this platform (launcher.go).

var LauncherKeys []LauncherKey

func SetLauncherHotkey(id string, onPress func()) (string, error) {
	if id == "" {
		return "", nil
	}
	return "", ErrUnsupported
}

func OpenLauncher(launch func() string) bool { return false }
func HideLauncher()                          {}
func SizeLauncher(h int)                     {}
func HoldLauncher(on bool)                   {}
func FreeLauncher()                          {}
