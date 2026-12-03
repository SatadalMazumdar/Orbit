// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"errors"
	"path/filepath"
)

// OpenTailscaleApp starts tailscale-ipn.exe (the tray app, next to the CLI).
func OpenTailscaleApp(cli string) error {
	if cli == "" {
		return errors.New("Tailscale isn't installed")
	}
	gui := filepath.Join(filepath.Dir(cli), "tailscale-ipn.exe")
	if !isFile(gui) {
		return errors.New("tailscale-ipn.exe not found next to " + cli)
	}
	return RunDetached(gui, nil)
}
