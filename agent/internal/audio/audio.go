// SPDX-License-Identifier: GPL-3.0-or-later

// Package audio lists audio endpoints grouped by physical device, switches the default and output endpoints,
// changes the volume and carries audio streams (remote mic, phone ↔ PC audio, ringing accessories).
package audio

import (
	"fmt"
	"math"
	"strings"
)

// Device is one audio endpoint.
type Device struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Flow        string `json:"flow"` // render | capture
	Default     bool   `json:"default"`
	DefaultComm bool   `json:"defaultComm"`
}

// Group is one physical device (endpoints sharing a container id).
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Devices []Device `json:"devices"`
}

// PeakLevel is the peak of 16-bit little-endian PCM as 0..1 on a -60..0 dBFS scale (what a level meter shows:
// speech sits around 0.5–0.9, room noise near 0).
func PeakLevel(pcm []byte) float64 {
	peak := 0
	for i := 0; i+1 < len(pcm); i += 2 {
		v := int(int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8))
		if v < 0 {
			v = -v
		}
		peak = max(peak, v)
	}
	if peak == 0 {
		return 0
	}
	db := 20 * math.Log10(float64(peak)/32768)
	return min(max((db+60)/60, 0), 1)
}

// Stream is a running mic capture (StartCapture) or playback (StartPlayback).
type Stream interface {
	Stop()
	Done() <-chan struct{} // closed when the stream ended (Stop, or the device went away)
}

// Player plays 16 kHz mono PCM16 written to it.
type Player interface {
	Stream
	Write(pcm []byte)
}

// Output is a playback device the user can switch to (PROTOCOL 22.3).
type Output struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

// virtualMarks are names of virtual cables / mixers: endpoints that are no "speaker" to pick.
var virtualMarks = []string{"cable input", "cable in ", "vb-audio", "voicemeeter", "virtual audio", "virtual cable",
	"virtual speaker", "steam streaming", "nvidia broadcast", "orbit"}

// pickable reports whether a render endpoint belongs in the output list: no Bluetooth Hands-Free endpoints
// (the phone-call profile, mono 8–16 kHz) and no virtual cables. devnode is its PnP instance id.
func pickable(name, iface, desc, devnode string) bool {
	if strings.HasPrefix(strings.ToUpper(devnode), `BTHHFENUM\`) {
		return false
	}
	all := strings.ToLower(name + " | " + iface + " | " + desc)
	if strings.Contains(all, "hands-free") {
		return false
	}
	for _, m := range virtualMarks {
		if strings.Contains(all, m) {
			return false
		}
	}
	return true
}

// devnodeAddr extracts the Bluetooth address from a BTHENUM instance id
// (`BTHENUM\{0000111F-…}_VID&…\7&4AF2E5&0&0200000000A1_C00000000` → "02:00:00:00:00:A1"), or "".
func devnodeAddr(id string) string {
	i := strings.LastIndex(id, `\`)
	if i < 0 {
		return ""
	}
	last := strings.ToUpper(id[i+1:])
	if j := strings.LastIndex(last, "_C"); j >= 0 {
		last = last[:j]
	}
	if j := strings.LastIndex(last, "&"); j >= 0 {
		last = last[j+1:]
	}
	if len(last) != 12 || strings.Trim(last, "0123456789ABCDEF") != "" {
		return ""
	}
	return fmt.Sprintf("%s:%s:%s:%s:%s:%s", last[0:2], last[2:4], last[4:6], last[6:8], last[8:10], last[10:12])
}
