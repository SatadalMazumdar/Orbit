// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Do Not Disturb (docs/SYNC.md 4).
//
//	DNDState() (on, ok bool)  this PC's Do Not Disturb as Windows reports it; ok = it could be read
//	DNDSettable() bool        Orbit can switch it (Windows: through the shell's QuietHoursSettings server, see dnd_windows.go)
//	SetDND(on bool) error     ErrUnsupported where DNDSettable is false
