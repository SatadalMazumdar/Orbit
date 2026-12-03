// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin

package platform

// The media island is Windows and macOS only (mediaisland_windows.go, mediaisland_darwin.go).

func SetMediaIslandHost(h *MediaIslandHost)                 {}
func ShowMediaIsland(item *MediaIslandItem, pos *IslandPos) {}
func CloseMediaIsland()                                     {}
func islandPrefsChanged()                                   {}
