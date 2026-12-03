// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// OSPerm is one operating-system privacy permission Orbit needs on this computer (macOS: Accessibility, Screen
// Recording; Windows: microphone for desktop apps, notifications) and whether the OS grants it now (Settings → Permissions).
type OSPerm struct {
	ID      string `json:"id"`      // accessibility | screen | mic | notifications
	Label   string `json:"label"`   // as System Settings names it
	Why     string `json:"why"`     // what it enables, one short line
	Granted bool   `json:"granted"` // false: Orbit asks once per run; the user turns it on in System Settings
}
