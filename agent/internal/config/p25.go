// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"slices"
	"strings"
)

// Settings of PROTOCOL 25 (meeting reminders, focus). Kept here so config.go only carries the fields.

// Meeting reminder limits (minutes before the start).
const (
	DefaultMeetingLead = 5
	MaxMeetingLead     = 15
	MaxFocusApps       = 64
)

// DeliveriesOn: order tracking on the island is on (the default, PROTOCOL 38).
func (i Island) DeliveriesOn() bool { return i.Deliveries == nil || *i.Deliveries }

// Order card looks (Island.DeliveryStyle).
const (
	DeliveryBar   = "bar"
	DeliverySteps = "steps"
	DeliveryWide  = "wide"
)

// ValidDeliveryStyle: one of the order card's looks ("" = the default, wide).
func ValidDeliveryStyle(s string) bool {
	return s == "" || s == DeliveryBar || s == DeliverySteps || s == DeliveryWide
}

// DeliveryLook is the order card's look (wide by default).
func (i Island) DeliveryLook() string {
	if i.DeliveryStyle == "" || !ValidDeliveryStyle(i.DeliveryStyle) {
		return DeliveryWide
	}
	return i.DeliveryStyle
}

// TimerPillOn: the timer pill shows while a timer runs or focus is on (the default; docs/SYNC.md 2d).
func (i Island) TimerPillOn() bool { return i.TimerPill == nil || *i.TimerPill }

// MeetingsOn: meeting reminders are on (the default).
func (i Island) MeetingsOn() bool { return i.Meetings == nil || *i.Meetings }

// Lead is how many minutes before a meeting its card shows.
func (i Island) Lead() int {
	if i.MeetingLead < 1 || i.MeetingLead > MaxMeetingLead {
		return DefaultMeetingLead
	}
	return i.MeetingLead
}

// FocusPrefs is "Allowed during focus": the apps whose mirrored notifications still show on this PC, and which
// calls still pop up (PROTOCOL 25.3). Zero value = no apps, starred contacts, repeat callers on.
type FocusPrefs struct {
	AllowApps     []string `json:"allowApps,omitempty"`
	Calls         string   `json:"calls,omitempty"`         // all | starred | none; "" = starred
	RepeatCallers *bool    `json:"repeatCallers,omitempty"` // a second call within 3 min gets through; nil = on
}

// Repeat: "Repeat callers" is on (the default).
func (f FocusPrefs) Repeat() bool { return f.RepeatCallers == nil || *f.RepeatCallers }

// CallPolicy is Calls with its default.
func (f FocusPrefs) CallPolicy() string {
	switch f.Calls {
	case "all", "none":
		return f.Calls
	}
	return "starred"
}

// ValidFocusApp: an Android package name (or "sms", the phones' text messages).
func ValidFocusApp(pkg string) bool {
	return pkg != "" && len(pkg) <= 128 && !strings.ContainsFunc(pkg, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_')
	})
}

func (f FocusPrefs) clone() FocusPrefs {
	f.AllowApps, f.RepeatCallers = slices.Clone(f.AllowApps), cloneBool(f.RepeatCallers)
	return f
}

func cloneBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}
