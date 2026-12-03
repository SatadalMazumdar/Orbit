// SPDX-License-Identifier: GPL-3.0-or-later

package model

import "time"

// Smart triggers (PROTOCOL 26): the messages rules listen to and send.
const (
	MsgHomeState      = "home_state"         // phone → "*": HomeStateBody (it came home / left)
	MsgAccessoryState = "accessory_state"    // phone → "*": AccessoryStateBody (an accessory connected / dropped)
	MsgLeftBehind     = "left_behind_alerts" // PC → a phone: LeftBehindBody (master switch of its left-behind alerts)
	MsgRulesHere      = "rules_here"         // PC → PCs: RulesHereBody (this PC takes calls / notifications)
)

// HomeStateBody: Since is when the phone decided (resending keeps it).
type HomeStateBody struct {
	Home  bool      `json:"home"`
	Since time.Time `json:"since"`
}

// AccessoryStateBody: ID is the accessory's id in the phone's report ("bt:…").
type AccessoryStateBody struct {
	ID        string    `json:"id"`
	Name      string    `json:"name,omitempty"`
	Kind      string    `json:"kind,omitempty"`
	Connected bool      `json:"connected"`
	At        time.Time `json:"at"`
}

type LeftBehindBody struct {
	On bool `json:"on"`
}

// RulesHereBody: What is "calls" or "notifications".
type RulesHereBody struct {
	What string    `json:"what"`
	At   time.Time `json:"at"`
}

// RuleRun is one entry of GET /api/rules/log.
type RuleRun struct {
	Time    time.Time `json:"time"`
	RuleID  string    `json:"ruleId"`
	Name    string    `json:"name"`
	Trigger string    `json:"trigger"` // what happened: "Pixel 8 left home"
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
}
