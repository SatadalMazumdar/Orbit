// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

// tel: link registration for Install / Uninstall (docs/TRANSPARENCY.md). RegisterTelHandler and
// UnregisterTelHandler (telhandler_windows.go) only add Orbit to the apps Windows offers for tel: links in
// Settings → Default apps; Windows itself asks the user before Orbit becomes the default.
func registerTel(exe string) error { return RegisterTelHandler(exe) }
func unregisterTel() error         { return UnregisterTelHandler() }
