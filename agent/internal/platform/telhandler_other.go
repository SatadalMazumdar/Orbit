// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// tel: links are a Windows feature (telhandler_windows.go).

func RegisterTelHandler(exePath string) error { return nil }
func UnregisterTelHandler() error             { return nil }
