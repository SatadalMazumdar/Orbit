// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"slices"
	"strings"
)

// MeetingWake is "Wake me before meetings" (PROTOCOL 39): a nudge before each meeting from the phones' calendars,
// then a call to the phones when the user hasn't confirmed or is away from this PC. Minutes of 0 turn a step off.
type MeetingWake struct {
	Off       bool     `json:"off,omitempty"`
	Nudge     int      `json:"nudge"`     // minutes before: "Are you ready?" on this PC and the phones
	Call      int      `json:"call"`      // minutes before: a call unless confirmed (and not away)
	Last      int      `json:"last"`      // minutes before: a call if this PC is still idle
	AwayAfter int      `json:"awayAfter"` // minutes without keyboard / mouse input that count as away
	Priority  bool     `json:"priority"`  // calls ring through Silent / Do Not Disturb / Focus
	WorkCall  bool     `json:"workCall"`  // work meetings: no nudge, straight to the call
	WorkWords []string `json:"workWords"` // a meeting whose title, place or link has one of these is work
}

// Limits of the meeting wake-up settings.
const (
	MaxWakeLead    = 120 // minutes
	MaxWakeAway    = 60
	MaxWakeWords   = 30
	MaxWakeWordLen = 40
)

// DefaultWorkWords mark work meetings (besides a Teams, Zoom, Webex or Meet link).
var DefaultWorkWords = []string{"standup", "stand-up", "sync", "review", "interview", "1:1", "1-1", "client", "sprint",
	"retro", "planning", "all hands", "all-hands", "demo", "scrum", "kickoff", "townhall", "office"}

// DefaultMeetingWake: nudge 30 min before, call at 15 unless confirmed, call at 2 if still away, through DND.
func DefaultMeetingWake() MeetingWake {
	return MeetingWake{Nudge: 30, Call: 15, Last: 2, AwayAfter: 5, Priority: true, WorkCall: true,
		WorkWords: slices.Clone(DefaultWorkWords)}
}

// Wake is the effective meeting wake-up settings.
func (c Config) Wake() MeetingWake {
	if c.MeetingWake == nil {
		return DefaultMeetingWake()
	}
	w := *c.MeetingWake
	w.WorkWords = slices.Clone(w.WorkWords)
	if w.AwayAfter <= 0 {
		w.AwayAfter = 5
	}
	return w
}

// Check validates w ("" = fine) and normalises its words.
func (w *MeetingWake) Check() string {
	for _, m := range []int{w.Nudge, w.Call, w.Last} {
		if m < 0 || m > MaxWakeLead {
			return "meetingWake: minutes must be 0..120"
		}
	}
	if w.AwayAfter < 1 || w.AwayAfter > MaxWakeAway {
		return "meetingWake.awayAfter must be 1..60 minutes"
	}
	var words []string
	for _, x := range w.WorkWords {
		x = strings.ToLower(strings.TrimSpace(x))
		if x != "" && len(x) <= MaxWakeWordLen && !slices.Contains(words, x) && len(words) < MaxWakeWords {
			words = append(words, x)
		}
	}
	w.WorkWords = words
	return ""
}
