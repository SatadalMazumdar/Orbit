// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !store

package channel

// Store is true in the Microsoft Store build (-tags store).
const Store = false

// Name is "direct" (self-installing Orbit.exe) or "store" (MSIX from the Microsoft Store).
const Name = "direct"
