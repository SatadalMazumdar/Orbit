// SPDX-License-Identifier: GPL-3.0-or-later

package model

import "time"

// Left-behind alerts on every device (PROTOCOL 32).
const MsgLeftBehindAlert = "left_behind" // to "*": LeftBehindAlertBody

// LeftBehindAlertBody: On = a device (or accessory) was left behind, sent by the phone that noticed; !On = dismissed
// ("It's with me / I know where") on some device, ID "*" = every alert. SnoozeUntil (with !On) silences new alerts on
// every device until then (the global snooze for going in and out of range).
type LeftBehindAlertBody struct {
	ID          string     `json:"id"`
	On          bool       `json:"on"`
	Item        string     `json:"item,omitempty"`  // what was left: "Galaxy Buds", "Pixel 8"
	Kind        string     `json:"kind,omitempty"`  // phone | accessory
	Owner       string     `json:"owner,omitempty"` // the phone that noticed (device id)
	OwnerName   string     `json:"ownerName,omitempty"`
	Place       string     `json:"place,omitempty"` // where it was last seen, human readable
	Why         string     `json:"why,omitempty"`   // the signals that decided it: "Left home Wi-Fi without Galaxy Buds · 350 m away" (4.1.7)
	Lat         *float64   `json:"lat,omitempty"`
	Lon         *float64   `json:"lon,omitempty"`
	At          time.Time  `json:"at"`
	By          string     `json:"by,omitempty"` // !On: who dismissed it (device name)
	SnoozeUntil *time.Time `json:"snoozeUntil,omitempty"`
}
