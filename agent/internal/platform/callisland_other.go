// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin

package platform

// The call island is Windows-only (callpopup_windows.go).

func SetIslandHost(h *IslandHost)        {}
func ShowIsland(calls []IslandCall) bool { return false }
func ShowDial(number string) error       { return ErrUnsupported }
