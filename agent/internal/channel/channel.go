// SPDX-License-Identifier: GPL-3.0-or-later

// Package channel says how this build of Orbit is distributed, fixed at compile time by the `store` build tag:
//
//	go build ./cmd/orbit               the direct download (GitHub Releases): Orbit.exe installs, updates and
//	                                   uninstalls itself (platform.Install, package update)
//	go build -tags store ./cmd/orbit   the Microsoft Store package (MSIX, docs/WINDOWS-STORE.md): Windows installs,
//	                                   updates and removes it, so the self-installer, the Run-key autostart, the
//	                                   firewall UAC prompt and updates over your own devices are compiled out
package channel
