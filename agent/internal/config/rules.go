// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "slices"

// Smart triggers (PROTOCOL 26): rules this PC runs by itself. The server package validates them (PUT /api/rules)
// and runs them; this file only holds their shape.

// MaxRules caps config "rules".
const MaxRules = 32

// Rule: when Trigger happens and every Condition holds, run Actions in order.
type Rule struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Enabled    bool            `json:"enabled"`
	Trigger    RuleTrigger     `json:"trigger"`
	Conditions []RuleCondition `json:"conditions"`
	Actions    []RuleAction    `json:"actions"`
}

// RuleTrigger types (PROTOCOL 26.1).
const (
	TrigLeaveHome    = "leave_home"
	TrigArriveHome   = "arrive_home"
	TrigActiveOn     = "active_on"
	TrigBatteryBelow = "battery_below"
	TrigBatteryFull  = "battery_full"
	TrigAccConnect   = "accessory_connected"
	TrigAccDrop      = "accessory_disconnected"
	TrigTime         = "time"
)

// RuleTrigger is what starts a rule. Fields not used by Type stay empty.
type RuleTrigger struct {
	Type      string `json:"type"`
	Device    string `json:"device,omitempty"`    // a phone (home), a device or accessory id (battery, accessory); "" = any
	Kind      string `json:"kind,omitempty"`      // accessory kind (earbuds, headphones, …); "" = any
	Percent   int    `json:"percent,omitempty"`   // battery threshold
	IdleMin   int    `json:"idleMin,omitempty"`   // active_on: minutes without input before it (default 5)
	At        string `json:"at,omitempty"`        // time: "HH:MM", this PC's local time
	Days      []int  `json:"days,omitempty"`      // time: 0 = Sunday … 6; empty = every day
	WindowMin int    `json:"windowMin,omitempty"` // time: keep waiting this long for the conditions (0 = that minute only)
}

// RuleCondition types.
const (
	CondPCIdle  = "pc_idle" // this PC has had no input for Min minutes
	CondBetween = "between" // this PC's local time is in [From, To) (may cross midnight)
)

type RuleCondition struct {
	Type string `json:"type"`
	Min  int    `json:"min,omitempty"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// RuleAction types.
const (
	ActDevice      = "device"             // a scene step: DeviceID ("*pc" = every PC) + Action (+ DelaySec, Value)
	ActScene       = "scene"              // SceneID
	ActIslandAlert = "island_alert"       // Text on this PC's island
	ActPauseMedia  = "pause_media"        // Target "this" | "all" (every PC)
	ActNotifsHere  = "notifications_here" // only this PC toasts mirrored notifications
	ActLeftBehind  = "left_behind_alerts" // On, to DeviceID (a phone) or "" = every phone
	AllPCs         = "*pc"
	PauseThis      = "this"
	PauseAll       = "all"
)

type RuleAction struct {
	Type     string `json:"type"`
	DeviceID string `json:"deviceId,omitempty"`
	Action   string `json:"action,omitempty"`
	DelaySec int    `json:"delaySec,omitempty"`
	Value    *int   `json:"value,omitempty"`
	SceneID  string `json:"sceneId,omitempty"`
	Text     string `json:"text,omitempty"`
	Target   string `json:"target,omitempty"`
	On       *bool  `json:"on,omitempty"`
}

// CloneRules deep-copies a rule list.
func CloneRules(in []Rule) []Rule {
	if in == nil {
		return nil
	}
	out := make([]Rule, len(in))
	for i, r := range in {
		r.Trigger.Days = slices.Clone(r.Trigger.Days)
		r.Conditions = slices.Clone(r.Conditions)
		r.Actions = slices.Clone(r.Actions)
		for j, a := range r.Actions {
			if a.Value != nil {
				v := *a.Value
				r.Actions[j].Value = &v
			}
			if a.On != nil {
				v := *a.On
				r.Actions[j].On = &v
			}
		}
		out[i] = r
	}
	return out
}
