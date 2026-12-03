// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Pure parts of the Bluetooth accessory scan (bluetooth_windows.go): joining PnP rows into one accessory per paired
// device, naming it, and guessing its kind. No Windows calls here, so the tests run everywhere.

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"orbit/internal/model"
)

// btRow is one PnP node of the Bluetooth class: a device node (BTHENUM\DEV_…, BTHLE\DEV_…) or one of its service
// nodes. Properties that the node doesn't carry are zero / nil.
type btRow struct {
	ID         string     `json:"i"`
	Name       string     `json:"n"`
	Battery    *int       `json:"b"`
	Connected  *bool      `json:"c"`
	Class      int64      `json:"k"` // classic Class of Device
	Appearance int64      `json:"a"` // BLE GAP appearance
	LastConn   *time.Time `json:"l"` // Windows' last connected time
	Container  string     `json:"g"` // PnP container id, lowercase "{…}"
}

// btMAC extracts the 12-hex-digit device address from a Bluetooth PnP instance id, e.g.
// BTHENUM\DEV_040000000050\…, BTHLE\DEV_D900000082CA\…, BTHENUM\{0000110E-…}_VID&…\7&4AF2E5&0&10000000D8F0_C00000000,
// BTHLEDEVICE\{0000180F-…}_DEV_VID&023434_PID&0E20_REV&0201_D900000082CA\8&…
func btMAC(instanceID string) string {
	s := strings.ToUpper(instanceID)
	if i := strings.IndexByte(s, '}'); i >= 0 && strings.Contains(s[:i], "{") {
		s = s[i+1:] // the service GUID contains a 12-hex group of its own
	}
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return r == '\\' || r == '&' || r == '_' }) {
		if len(tok) == 12 && strings.Trim(tok, "0123456789ABCDEF") == "" && tok != "000000000000" {
			return tok
		}
	}
	return ""
}

// isDevNode: the device itself (BTHENUM\DEV_… or BTHLE\DEV_…), not one of its service nodes.
func isDevNode(instanceID string) bool {
	return strings.Contains(strings.ToUpper(instanceID), `\DEV_`) && !strings.HasPrefix(strings.ToUpper(instanceID), `BTHLEDEVICE\`)
}

// isBTNode: BTHENUM\…, BTHLE\… or BTHLEDEVICE\… (not the radio or its enumerators).
func isBTNode(instanceID string) bool {
	s := strings.ToUpper(instanceID)
	return strings.HasPrefix(s, `BTHENUM\`) || strings.HasPrefix(s, `BTHLE\`) || strings.HasPrefix(s, `BTHLEDEVICE\`)
}

// btService is the 16-bit Bluetooth SIG UUID of a service node ({0000XXXX-0000-1000-8000-00805F9B34FB}), or 0.
func btService(instanceID string) uint16 {
	s := strings.ToUpper(instanceID)
	i := strings.Index(s, `\{0000`)
	if i < 0 || !strings.HasPrefix(s[i+10:], "-0000-1000-8000-00805F9B34FB}") {
		return 0
	}
	v, err := strconv.ParseUint(s[i+6:i+10], 16, 16)
	if err != nil {
		return 0
	}
	return uint16(v)
}

// svcKind is what a service says about its device: "audio" (A2DP sink / Hands-Free / Headset), "hid", "phone"
// (it offers an audio gateway, phone book or messages), or "".
func svcKind(u uint16) string {
	switch u {
	case 0x110B, 0x110D, 0x111E, 0x1108, 0x1131:
		return "audio"
	case 0x1124, 0x1812:
		return "hid"
	case 0x111F, 0x1112, 0x112F, 0x1132, 0x110A:
		return "phone"
	}
	return ""
}

var btNameSuffixes = []string{" Hands-Free AG", " Hands-Free", " Avrcp Transport", " Stereo", " LE"}

// cleanBTName drops Windows' service suffixes ("… Hands-Free AG", "… Stereo") and the "LE-" / " LE" marks some
// dual-mode devices put on their BLE half.
func cleanBTName(s string) string {
	s = strings.TrimSpace(s)
	for changed := true; changed; {
		changed = false
		for _, suf := range btNameSuffixes {
			if len(s) > len(suf) && strings.EqualFold(s[len(s)-len(suf):], suf) {
				s, changed = strings.TrimSpace(s[:len(s)-len(suf)]), true
			}
		}
		for _, pre := range []string{"LE-", "LE_"} {
			if len(s) > len(pre) && strings.EqualFold(s[:len(pre)], pre) {
				s, changed = strings.TrimSpace(s[len(pre):]), true
			}
		}
	}
	return s
}

// guessKind maps a device to an accessory kind: its name first (it tells earbuds from headphones), then the
// classic Class of Device, the BLE appearance, and finally its services.
func guessKind(name string, cod, appearance int64, svcs ...string) string {
	n := strings.ToLower(name)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	words := strings.FieldsFunc(n, func(r rune) bool { return r == ' ' || r == '-' || r == '_' || r == '(' || r == ')' })
	word := func(ws ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(ws, w) })
	}
	switch {
	case has("buds", "airpods", "earbuds", "earphone", "tws"):
		return "earbuds"
	case has("headphone", "wh-", "headset"):
		return "headphones"
	case has("watch"):
		return "watch"
	case has("keyboard", "keys", "keychron"):
		return "keyboard"
	case has("mouse") || word("mx"): // Logitech MX mice ("MX Master 3S"); "MX Keys" is caught by keyboard first
		return "mouse"
	case has("controller", "gamepad", "xbox", "dualsense", "joy-con"):
		return "controller"
	case has("speaker", "jbl", "soundbar", "soundlink"):
		return "speaker"
	case has("airtag", "smarttag", "chipolo", "tracker") || word("tile"):
		return "tag"
	case has("iphone"):
		return "phone"
	}
	if k := kindFromClass(cod); k != "other" {
		return k
	}
	if k := kindFromAppearance(appearance); k != "other" {
		return k
	}
	switch {
	case slices.Contains(svcs, "phone"):
		return "phone"
	case slices.Contains(svcs, "audio"):
		return "headphones"
	}
	return "other"
}

// kindFromClass reads the Bluetooth Class of Device (major/minor class) of classic devices.
func kindFromClass(cod int64) string {
	minor := (cod >> 2) & 0x3F
	switch (cod >> 8) & 0x1F {
	case 0x02: // phone
		return "phone"
	case 0x04: // audio/video
		switch minor {
		case 1, 2, 6: // wearable headset, hands-free, headphones
			return "headphones"
		case 5, 7, 10: // loudspeaker, portable audio, hi-fi
			return "speaker"
		}
	case 0x05: // peripheral
		switch {
		case minor&0xF == 1 || minor&0xF == 2: // joystick, gamepad
			return "controller"
		case minor>>4 == 1 || minor>>4 == 3: // keyboard, keyboard+pointing combo
			return "keyboard"
		case minor>>4 == 2:
			return "mouse"
		}
	case 0x07: // wearable
		if minor == 1 {
			return "watch"
		}
	}
	return "other"
}

// kindFromAppearance reads the BLE GAP appearance (Bluetooth SIG Assigned Numbers 2.6: category = value >> 6).
func kindFromAppearance(a int64) string {
	if a <= 0 {
		return "other"
	}
	sub := a & 0x3F
	switch a >> 6 {
	case 0x001:
		return "phone"
	case 0x003:
		return "watch"
	case 0x008, 0x009: // tag, keyring
		return "tag"
	case 0x00F: // HID
		switch sub {
		case 1:
			return "keyboard"
		case 2:
			return "mouse"
		case 3, 4:
			return "controller"
		}
	case 0x021: // audio sink: speaker, soundbar, …
		return "speaker"
	case 0x025: // wearable audio device
		if sub == 1 {
			return "earbuds"
		}
		return "headphones"
	}
	return "other"
}

// btDev is one paired device: its PnP rows joined by MAC.
type btDev struct {
	mac             string
	name, svcName   string
	hasDev, classic bool
	battery         *int
	connected       bool
	class, appear   int64
	svcs            []string
	lastConn        *time.Time
	container       string
}

// joinBT groups the rows by MAC. Only devices with a device node are paired devices; a lone service node is noise.
func joinBT(rows []btRow) []*btDev {
	byMAC := map[string]*btDev{}
	var order []string
	for _, r := range rows {
		mac := btMAC(r.ID)
		if mac == "" {
			continue
		}
		d := byMAC[mac]
		if d == nil {
			d = &btDev{mac: mac}
			byMAC[mac] = d
			order = append(order, mac)
		}
		dev := isDevNode(r.ID)
		if name := strings.TrimSpace(r.Name); name != "" {
			// the classic node's name wins over the BLE node's ("LE-…")
			if dev && (d.name == "" || strings.HasPrefix(strings.ToUpper(r.ID), `BTHENUM\`)) {
				d.name = name
			} else if !dev && d.svcName == "" {
				d.svcName = name
			}
		}
		if dev {
			d.hasDev = true
			d.classic = d.classic || strings.HasPrefix(strings.ToUpper(r.ID), `BTHENUM\`)
		}
		if r.Battery != nil && (d.battery == nil || *r.Battery > *d.battery) {
			d.battery = r.Battery
		}
		d.connected = d.connected || (r.Connected != nil && *r.Connected)
		d.class = cmpOr(d.class, r.Class)
		d.appear = cmpOr(d.appear, r.Appearance)
		if k := svcKind(btService(r.ID)); k != "" && !slices.Contains(d.svcs, k) {
			d.svcs = append(d.svcs, k)
		}
		if r.LastConn != nil && (d.lastConn == nil || r.LastConn.After(*d.lastConn)) {
			d.lastConn = r.LastConn
		}
		if d.container == "" {
			d.container = strings.ToLower(r.Container)
		}
	}
	out := make([]*btDev, 0, len(order))
	for _, mac := range order {
		if d := byMAC[mac]; d.hasDev {
			out = append(out, d)
		}
	}
	return out
}

func cmpOr(a, b int64) int64 {
	if a != 0 {
		return a
	}
	return b
}

func (d *btDev) displayName() string {
	if n := cleanBTName(d.name); n != "" {
		return n
	}
	return cleanBTName(d.svcName)
}

// btMemo remembers the last battery reading per MAC: PnP occasionally misses the property for one scan.
type batteryMemo struct {
	level int
	at    time.Time
}

const batteryMemoTTL = 10 * time.Minute

// mergeAccessories turns the PnP rows into one accessory per paired device (connected or not). The BLE half of a
// dual-mode device that pairs under a second address with the same name ("Buds" + "LE-Buds") folds into the
// classic one. Battery is only filled in while connected (Windows keeps the last value of disconnected ones); memo
// bridges a scan that misses it and is updated in place.
func mergeAccessories(rows []btRow, memo map[string]batteryMemo, now time.Time) []model.Accessory {
	devs := joinBT(rows)
	// fold BLE twins into their classic device
	classic := map[string]*btDev{}
	for _, d := range devs {
		if n := strings.ToLower(d.displayName()); d.classic && n != "" {
			if _, dup := classic[n]; dup {
				classic[n] = nil // two classic devices with one name: don't guess
			} else {
				classic[n] = d
			}
		}
	}
	kept := devs[:0:0]
	for _, d := range devs {
		c := classic[strings.ToLower(d.displayName())]
		if d.classic || c == nil {
			kept = append(kept, d)
			continue
		}
		c.connected = c.connected || d.connected
		if d.battery != nil && (c.battery == nil || *d.battery > *c.battery) {
			c.battery = d.battery
		}
		c.appear = cmpOr(c.appear, d.appear)
		c.svcs = append(c.svcs, d.svcs...)
		if d.lastConn != nil && (c.lastConn == nil || d.lastConn.After(*c.lastConn)) {
			c.lastConn = d.lastConn
		}
		c.container = cmpOrS(c.container, d.container)
	}
	for mac, m := range memo {
		if now.Sub(m.at) > batteryMemoTTL {
			delete(memo, mac)
		}
	}
	out := make([]model.Accessory, 0, len(kept))
	for _, d := range kept {
		if d.battery != nil {
			memo[d.mac] = batteryMemo{*d.battery, now}
		} else if m, ok := memo[d.mac]; ok && d.connected {
			d.battery = &m.level
		}
		name := d.displayName()
		if name == "" {
			name = "Bluetooth device"
		}
		a := model.Accessory{ID: "bt:" + d.mac, Name: name, Kind: guessKind(name, d.class, d.appear, d.svcs...),
			Connected: d.connected, Container: d.container}
		if d.connected && d.battery != nil {
			a.Battery = &model.Battery{Level: min(max(*d.battery, 0), 100)}
		}
		if d.lastConn != nil && !d.lastConn.IsZero() {
			t := d.lastConn.UTC()
			a.LastConnected = &t
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Connected != out[j].Connected {
			return out[i].Connected
		}
		if !strings.EqualFold(out[i].Name, out[j].Name) {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func cmpOrS(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// pairedFrom joins PnP rows by MAC into one device each (named after its BTHENUM\DEV_ / BTHLE\DEV_ node).
func pairedFrom(rows []btRow) []BTDevice {
	var out []BTDevice
	for _, d := range joinBT(rows) {
		if name := d.displayName(); name != "" {
			out = append(out, BTDevice{ID: "bt:" + d.mac, Name: name, Connected: d.connected})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !strings.EqualFold(out[i].Name, out[j].Name) {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].ID < out[j].ID
	})
	return out
}
