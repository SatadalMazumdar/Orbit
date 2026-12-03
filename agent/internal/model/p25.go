// SPDX-License-Identifier: GPL-3.0-or-later

package model

import "time"

// Calendar on the island, timers & Pomodoro, focus (docs/PROTOCOL.md 25).

// Message types (PROTOCOL 25).
const (
	MsgCalendarSync = "calendar_sync" // body CalendarSyncBody, phone → PCs (to "*", never into phones' inboxes)
	MsgTimer        = "timer"         // body Timer (or {id, state: "stopped", at}), to "*"
	MsgFocus        = "focus"         // body FocusBody, to "*"
)

// CalendarEvent is one upcoming event instance from a phone's calendar.
type CalendarEvent struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Location string    `json:"location,omitempty"`
	URL      string    `json:"url,omitempty"` // https only: the meeting link
	Busy     bool      `json:"busy,omitempty"`
}

// CalendarSyncBody is a phone's events of the next 24 h (≤ 100); empty = forget them.
type CalendarSyncBody struct {
	Events []CalendarEvent `json:"events"`
	At     time.Time       `json:"at"`
}

// Timer states.
const (
	TimerRunning = "running"
	TimerPaused  = "paused"
	TimerDone    = "done"
	TimerStopped = "stopped" // only in a timer message: remove it
)

// Timer is a timer or a Pomodoro, the same on every device (PROTOCOL 25.2).
type Timer struct {
	ID       string    `json:"id"`
	Label    string    `json:"label,omitempty"`
	Minutes  int       `json:"minutes"`
	Pomodoro bool      `json:"pomodoro,omitempty"`
	State    string    `json:"state"`
	Phase    int       `json:"phase"`
	Ends     time.Time `json:"ends,omitzero"`
	Left     int64     `json:"left,omitempty"` // ms left in the phase while paused
	By       string    `json:"by,omitempty"`
	At       time.Time `json:"at"`
	Focus    bool      `json:"focus,omitempty"`
}

// Focus call policies (PROTOCOL 25.3).
const (
	FocusCallsAll     = "all"
	FocusCallsStarred = "starred"
	FocusCallsNone    = "none"
)

// FocusBody turns focus on or off on every device; the "allowed during focus" policy travels with it.
type FocusBody struct {
	On            bool      `json:"on"`
	Device        string    `json:"device,omitempty"`
	Timer         string    `json:"timer,omitempty"`
	At            time.Time `json:"at"`
	Calls         string    `json:"calls,omitempty"`
	RepeatCallers *bool     `json:"repeatCallers,omitempty"`
	AllowApps     []string  `json:"allowApps,omitempty"`
}
