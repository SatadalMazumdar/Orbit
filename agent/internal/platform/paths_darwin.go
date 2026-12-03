// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
)

func Hostname() string {
	if n := computerName(); n != "" {
		return n
	}
	h, _ := os.Hostname()
	return h
}

// ConfigDir is ~/Library/Application Support/Orbit; DataDir (logs, web view data, shell state) is its "data" folder.
func ConfigDir() string {
	return ensure(filepath.Join(home(), "Library", "Application Support", "Orbit"))
}
func DataDir() string {
	return ensure(filepath.Join(home(), "Library", "Application Support", "Orbit", "data"))
}
func DownloadsDir() string { return ensure(filepath.Join(home(), "Downloads", "Orbit")) }
func DocumentsDir() string { return filepath.Join(home(), "Documents") }

func home() string           { h, _ := os.UserHomeDir(); return h }
func ensure(p string) string { _ = os.MkdirAll(p, 0o700); return p }
