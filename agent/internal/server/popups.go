// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"slices"
	"strings"
	"time"

	"orbit/internal/config"
)

// PROTOCOL 33: a mirrored phone notification always lands in Orbit's Notifications; only the important ones also
// pop up as a system notification (Windows toast, macOS banner), so the system's own list stays this PC's.

// catMessage and catCall are Android's Notification.CATEGORY_MESSAGE and CATEGORY_CALL.
const (
	catMessage = "msg"
	catCall    = "call"
)

// importantCategories are Android notification categories that pop up in "important": calls, messages, alarms,
// reminders and calendar events.
var importantCategories = map[string]bool{catCall: true, "missed_call": true, catMessage: true, "alarm": true,
	"reminder": true, "event": true}

// smsApps are the phones' text message apps: in "In Orbit only" their notifications are texts, which still pop up
// (the user's exception), also when the phone doesn't share its SMS with Orbit. The dashboard's SMS_APPS matches.
var smsApps = map[string]bool{"com.google.android.apps.messaging": true, "com.samsung.android.messaging": true,
	"com.android.mms": true, "com.android.messaging": true}

// popsUp: a phone notification of pkg with this category and text also pops up as a system notification. In the
// quiet hours and during a pause (popups.quiet) only a call and a one-time code do. In "In Orbit only"
// (popups.inOrbitOnly) only a text, a call, a one-time code and the allowed apps do, whatever the mode.
func (s *Server) popsUp(pkg, category, text string) bool {
	p := s.cfg.Get().Popups
	if p.Quiet.Active(s.opt.Now()) && category != catCall && otpCode(text) == "" {
		return false
	}
	if p.InOrbitOnly {
		return pkg == focusSMS || smsApps[pkg] || category == catCall || otpCode(text) != "" || slices.Contains(p.Apps, pkg)
	}
	switch p.Policy() {
	case config.PopupsAll:
		return true
	case config.PopupsNone:
		return false
	}
	return importantCategories[category] || slices.Contains(p.Apps, pkg) || otpCode(text) != ""
}

// keptInOrbit: "In Orbit only" keeps pkg's notifications off the island too (an order's card, PROTOCOL 38); an
// allowed app still gets it. The one-time-code card (27.2) is not affected: a code still pops up.
func (s *Server) keptInOrbit(pkg string) bool {
	p := s.cfg.Get().Popups
	return p.InOrbitOnly && !slices.Contains(p.Apps, pkg)
}

// popupsPut is "popups" in PUT /api/config (PROTOCOL 33). Absent members stay as they are; "quiet" replaces the
// hours and the pause together (no "until" = not paused).
type popupsPut struct {
	Mode        *string       `json:"mode"`
	Apps        *[]string     `json:"apps"`
	Quiet       *config.Quiet `json:"quiet"`
	InOrbitOnly *bool         `json:"inOrbitOnly"`
}

// check validates; it returns the 400 message ("" = fine). now is local time: a pause ends at most 7 days from it.
func (p *popupsPut) check(now time.Time) string {
	if p == nil {
		return ""
	}
	if p.Quiet != nil {
		if msg := config.ValidQuiet(*p.Quiet, now); msg != "" {
			return "popups.quiet: " + msg
		}
	}
	if p.Mode != nil && !slices.Contains([]string{config.PopupsImportant, config.PopupsAll, config.PopupsNone}, *p.Mode) {
		return `popups.mode must be "important", "all" or "none"`
	}
	if p.Apps != nil {
		apps := *p.Apps
		if len(apps) > config.MaxPopupApps {
			return "popups.apps: at most 64 apps"
		}
		for i, a := range apps {
			if apps[i] = strings.TrimSpace(a); !config.ValidFocusApp(apps[i]) {
				return "popups.apps: invalid app package"
			}
		}
	}
	return ""
}

func (p *popupsPut) apply(c *config.Popups, now time.Time) {
	if p == nil {
		return
	}
	if p.Quiet != nil {
		c.Quiet = p.Quiet.Normal(now)
	}
	if p.Mode != nil {
		c.Mode = *p.Mode
	}
	if p.InOrbitOnly != nil {
		c.InOrbitOnly = *p.InOrbitOnly
	}
	if p.Apps != nil {
		var apps []string
		for _, a := range *p.Apps {
			if !slices.Contains(apps, a) {
				apps = append(apps, a)
			}
		}
		c.Apps = apps
	}
}
