// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestPairedFrom(t *testing.T) {
	out := `[{"i":"BTHENUM\\DEV_040000000050\\7&4AF2E5&0&BLUETOOTHDEVICE_040000000050","n":"Pixel 8","c":false,"k":5898764},` +
		`{"i":"BTHENUM\\{0000111F-0000-1000-8000-00805F9B34FB}_VID&0001000F_PID&1200\\7&4AF2E5&0&040000000050_C00000000","n":"Pixel 8 Hands-Free AG","c":true},` +
		`{"i":"BTHENUM\\DEV_080000009487\\7&4AF2E5&0&BLUETOOTHDEVICE_080000009487","n":"Echo Dot-77U","c":false}]`
	rows, err := parseBTRows([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	want := []BTDevice{{ID: "bt:080000009487", Name: "Echo Dot-77U"}, {ID: "bt:040000000050", Name: "Pixel 8", Connected: true}}
	if got := pairedFrom(rows); !reflect.DeepEqual(got, want) {
		t.Errorf("paired = %+v, want %+v", got, want)
	}
}

func TestBTMAC(t *testing.T) {
	// Instance ids seen on the real host.
	for id, want := range map[string]string{
		`BTHENUM\DEV_85E9EDED68CC\7&4AF2E5&0&BLUETOOTHDEVICE_85E9EDED68CC`:                                                   "85E9EDED68CC",
		`BTHLE\DEV_D900000082CA\7&17003C4D&0&D900000082CA`:                                                                   "D900000082CA",
		`BTHENUM\{0000110E-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&4AF2E5&0&840F2A1CFAB6_C00000000`:                     "840F2A1CFAB6",
		`BTHENUM\{0000111E-0000-1000-8000-00805F9B34FB}_VID&000102B0_PID&0000\7&4AF2E5&0&10000000D8F0_C00000000`:             "10000000D8F0",
		`BTHLEDEVICE\{0000180F-0000-1000-8000-00805F9B34FB}_DEV_VID&023434_PID&0E20_REV&0201_D900000082CA\8&27DFBEA2&0&0014`: "D900000082CA",
		`BTHLEDEVICE\{0000FE2C-0000-1000-8000-00805F9B34FB}_040000000050\8&1DCD91C&0&8000`:                                   "040000000050",
		`BTH\MS_BTHBRB\6&222BD53B&0&1`: "",
	} {
		if got := btMAC(id); got != want {
			t.Errorf("btMAC(%s) = %q, want %q", id, got, want)
		}
	}
	if isDevNode(`BTHLEDEVICE\{0000180F-0000-1000-8000-00805F9B34FB}_DEV_VID&023434_PID&0E20_REV&0201_D900000082CA\8&2`) ||
		!isDevNode(`BTHLE\DEV_D900000082CA\7&17003C4D&0&D900000082CA`) {
		t.Error("isDevNode")
	}
	for id, want := range map[string]uint16{
		`BTHENUM\{0000111E-0000-1000-8000-00805F9B34FB}_VID&000102B0_PID&0000\7&4AF2E5&0&10000000D8F0_C00000000`: 0x111E,
		`BTHLEDEVICE\{00001812-0000-1000-8000-00805F9B34FB}_DEV_VID&02046D_PID&B023\8&1`:                         0x1812,
		`BTHLEDEVICE\{0000FE2C-0000-1000-8000-00805F9B34FB}_040000000050\8&1DCD91C&0&8000`:                       0xFE2C,
		`BTHLEDEVICE\{6e400001-b5a3-f393-e0a9-e50e24dcca9e}_X\1`:                                                 0,
		`BTHENUM\DEV_85E9EDED68CC\7&4AF2E5&0&BLUETOOTHDEVICE_85E9EDED68CC`:                                       0,
	} {
		if got := btService(id); got != want {
			t.Errorf("btService(%s) = %#x, want %#x", id, got, want)
		}
	}
}

func TestCleanBTName(t *testing.T) {
	for in, want := range map[string]string{
		"Galaxy Buds2 Pro Hands-Free AG":        "Galaxy Buds2 Pro",
		"WH-1000XM5 Hands-Free":                 "WH-1000XM5",
		"realme Buds Air 5 Pro Avrcp Transport": "realme Buds Air 5 Pro",
		"JBL Flip 6 Stereo":                     "JBL Flip 6",
		"Bose QC35 LE":                          "Bose QC35",
		"LE-Bose QC35 II":                       "Bose QC35 II",
		"Pixel Buds Pro Stereo Hands-Free AG":   "Pixel Buds Pro",
		"  Keychron K2 HE ":                     "Keychron K2 HE",
		"LE":                                    "LE",
		"LE-":                                   "LE-",
	} {
		if got := cleanBTName(in); got != want {
			t.Errorf("cleanBTName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGuessKind(t *testing.T) {
	for name, want := range map[string]string{
		"Galaxy Buds2 Pro":              "earbuds",
		"AirPods Pro":                   "earbuds",
		"realme Buds Air8 Pro":          "earbuds",
		"WH-1000XM5":                    "headphones",
		"Xbox Wireless Headset":         "headphones",
		"Galaxy Watch6":                 "watch",
		"MX Master 3S":                  "mouse",
		"MX Keys Mini":                  "keyboard",
		"Keychron K2 HE":                "keyboard",
		"DualSense Wireless Controller": "controller",
		"JBL Flip 6":                    "speaker",
		"Tile Mate":                     "tag",
		"Galaxy SmartTag2":              "tag",
		"Versatile Thing":               "other",
		"Remix Thing":                   "other",
	} {
		if got := guessKind(name, 0, 0); got != want {
			t.Errorf("guessKind(%q) = %q, want %q", name, got, want)
		}
	}
	// Class of Device (values from the host): Echo Dot 0x2C0414 → loudspeaker; a phone (major 2).
	for _, c := range []struct {
		name       string
		cod, appea int64
		svcs       []string
		want       string
	}{
		{"Echo Dot-77U", 2884628, 0, nil, "speaker"},
		{"Q", 5898764, 0, nil, "phone"},
		{"X", 0x002540, 0, nil, "keyboard"},
		{"X", 0x002580, 0, nil, "mouse"},
		{"X", 0x002508, 0, nil, "controller"},
		{"X", 0x000704, 0, nil, "watch"},
		{"X", 0, 0x03C2, nil, "mouse"},      // BLE HID mouse
		{"X", 0, 0x03C1, nil, "keyboard"},   // BLE HID keyboard
		{"X", 0, 0x03C4, nil, "controller"}, // gamepad
		{"X", 0, 0x0941, nil, "earbuds"},
		{"X", 0, 0x0943, nil, "headphones"},
		{"X", 0, 0x0841, nil, "speaker"},
		{"X", 0, 0x0200, nil, "tag"},
		{"X", 0, 0x00C1, nil, "watch"},
		{"X", 0, 0x0040, nil, "phone"},
		{"X", 0, 0, []string{"audio"}, "headphones"},
		{"X", 0, 0, []string{"hid", "phone"}, "phone"},
		{"X", 0, 0, []string{"hid"}, "other"},
	} {
		if got := guessKind(c.name, c.cod, c.appea, c.svcs...); got != c.want {
			t.Errorf("guessKind(%q, %#x, %#x, %v) = %q, want %q", c.name, c.cod, c.appea, c.svcs, got, c.want)
		}
	}
}

func TestMergeAccessories(t *testing.T) {
	// Shape of the SetupAPI rows: classic buds (battery on the Hands-Free node, connected on DEV_), a disconnected
	// BLE keyboard with a stale battery, a speaker without battery, a dual-mode headset whose BLE half has its own
	// address ("LE-…"), a lone service node (noise).
	last := time.Date(2026, 11, 3, 18, 0, 0, 0, time.UTC)
	lastJS, _ := json.Marshal(last)
	out := "\xef\xbb\xbf" + `[{"i":"BTHENUM\\DEV_040000000050\\7&4AF2E5&0&BLUETOOTHDEVICE_040000000050","n":"realme Buds Air8 Pro","c":true,"k":2360324,"g":"{AA}"},` +
		`{"i":"BTHENUM\\{0000111E-0000-1000-8000-00805F9B34FB}_VID&000102B0_PID&0000\\7&4AF2E5&0&040000000050_C00000000","n":"realme Buds Air8 Pro Hands-Free AG","b":70},` +
		`{"i":"BTHLE\\DEV_040000000050\\7&17003C4D&0&040000000050","n":"realme Buds Air8 Pro","c":false},` +
		`{"i":"BTHLE\\DEV_D900000082CA\\7&17003C4D&0&D900000082CA","n":"Keychron K2 HE","b":98,"c":false,"l":` + string(lastJS) + `},` +
		`{"i":"BTHENUM\\DEV_080000009487\\7&4AF2E5&0&BLUETOOTHDEVICE_080000009487","n":"Echo Dot-77U","c":false,"k":2884628},` +
		`{"i":"BTHENUM\\DEV_AC800A112233\\7&4AF2E5&0&BLUETOOTHDEVICE_AC800A112233","n":"WH-1000XM4","c":false,"k":2360324},` +
		`{"i":"BTHLE\\DEV_7E11AABBCCDD\\7&17003C4D&0&7E11AABBCCDD","n":"LE-WH-1000XM4","c":true,"b":40,"a":2371},` +
		`{"i":"BTHLEDEVICE\\{0000180F-0000-1000-8000-00805F9B34FB}_DEV_VID&023434_PID&0E20_REV&0201_112233445566\\8&1","n":"Battery","b":12}]`
	rows, err := parseBTRows([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	memo, now := map[string]batteryMemo{}, time.Now()
	got := mergeAccessories(rows, memo, now)
	want := []model.Accessory{
		{ID: "bt:040000000050", Name: "realme Buds Air8 Pro", Kind: "earbuds", Battery: &model.Battery{Level: 70}, Connected: true, Container: "{aa}"},
		{ID: "bt:AC800A112233", Name: "WH-1000XM4", Kind: "headphones", Battery: &model.Battery{Level: 40}, Connected: true},
		{ID: "bt:080000009487", Name: "Echo Dot-77U", Kind: "speaker"},
		{ID: "bt:D900000082CA", Name: "Keychron K2 HE", Kind: "keyboard", LastConnected: &last},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("merge =\n%s\nwant\n%s", js(got), js(want))
	}

	// Next scan misses the Hands-Free battery row: the buds keep the remembered level...
	var missed []btRow
	for _, r := range rows {
		if r.Battery == nil || !strings.Contains(r.ID, "0000111E") {
			missed = append(missed, r)
		}
	}
	if got := mergeAccessories(missed, memo, now.Add(time.Minute)); !reflect.DeepEqual(got, want) {
		t.Errorf("missed battery row =\n%s\nwant\n%s", js(got), js(want))
	}
	// ...but not forever (the buds stay listed, without a level).
	got = mergeAccessories(missed, memo, now.Add(batteryMemoTTL+2*time.Minute))
	if len(got) != 4 || got[0].Name != "realme Buds Air8 Pro" || got[0].Battery != nil {
		t.Errorf("after memo TTL = %s", js(got))
	}
	if rows, err := parseBTRows([]byte(`{"i":"BTHLE\\DEV_D900000082CA\\x","n":"K","b":5,"c":true}`)); err != nil || len(rows) != 1 {
		t.Errorf("single object: %v %v", rows, err)
	}
	if rows, err := parseBTRows(nil); err != nil || rows != nil {
		t.Errorf("empty output: %v %v", rows, err)
	}
	if _, err := parseBTRows([]byte("Get-PnpDevice : not recognized")); err == nil {
		t.Error("garbage must fail")
	}
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

// parseBTRows reads btRow fixtures in the JSON shape the tests are written in (one object or an array).
func parseBTRows(out []byte) ([]btRow, error) {
	out = bytes.TrimSpace(bytes.TrimPrefix(out, []byte("\xef\xbb\xbf")))
	if len(out) == 0 {
		return nil, nil
	}
	if out[0] == '{' {
		out = append(append([]byte{'['}, out...), ']')
	}
	var rows []btRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}
