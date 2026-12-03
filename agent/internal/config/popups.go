// SPDX-License-Identifier: GPL-3.0-or-later

package config

// Popups decides which mirrored phone notifications also pop up as system notifications (Windows toasts, macOS
// banners). Every one of them still lands in Orbit's own Notifications, so they are managed there (PROTOCOL 33).
// Zero value = important only.
type Popups struct {
	Mode string `json:"mode,omitempty"` // important | all | none; "" = important
	// Apps always pop up (Android packages, "sms"): in "important", and as the allowlist of InOrbitOnly.
	Apps []string `json:"apps,omitempty"`
	// InOrbitOnly: "Notifications from other devices: In Orbit only". Mode no longer applies: a phone's notifications
	// stay in Orbit's Notifications except Apps, texts, calls and one-time codes (PROTOCOL 33).
	InOrbitOnly bool `json:"inOrbitOnly,omitempty"`
	// Quiet: daily hours and a pause when nothing pops up, except a one-time code and a call.
	Quiet Quiet `json:"quiet,omitzero"`
}

// Popup modes (PROTOCOL 33).
const (
	PopupsImportant = "important"
	PopupsAll       = "all"
	PopupsNone      = "none"
	MaxPopupApps    = 64
)

// Policy is Mode with its default.
func (p Popups) Policy() string {
	switch p.Mode {
	case PopupsAll, PopupsNone:
		return p.Mode
	}
	return PopupsImportant
}
