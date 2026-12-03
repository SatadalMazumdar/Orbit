// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestMacKeys(t *testing.T) {
	cases := []struct {
		combo string
		codes []uint16
		flags []uint64
	}{
		{"ctrl+c", []uint16{0x3B, 0x08}, []uint64{macFlagControl, 0}},
		{"win+shift+s", []uint16{0x37, 0x38, 0x01}, []uint64{macFlagCommand, macFlagShift, 0}},
		{"cmd+v", []uint16{0x37, 0x09}, []uint64{macFlagCommand, 0}},
		{"alt+tab", []uint16{0x3A, 0x30}, []uint64{macFlagOption, 0}},
		{"enter", []uint16{0x24}, []uint64{0}},
		{"backspace", []uint16{0x33}, []uint64{0}},
		{"delete", []uint16{0x75}, []uint64{0}},
		{"esc", []uint16{0x35}, []uint64{0}},
		{"left", []uint16{0x7B}, []uint64{0}},
		{"pgdn", []uint16{0x79}, []uint64{0}},
		{"f1", []uint16{0x7A}, []uint64{0}},
		{"f12", []uint16{0x6F}, []uint64{0}},
		{"f20", []uint16{0x5A}, []uint64{0}},
		{"0", []uint16{0x1D}, []uint64{0}},
		{"5", []uint16{0x17}, []uint64{0}},
		{"z", []uint16{0x06}, []uint64{0}},
		{"ctrl+/", []uint16{0x3B, 0x2C}, []uint64{macFlagControl, 0}},
		{"ctrl+`", []uint16{0x3B, 0x32}, []uint64{macFlagControl, 0}},
		{"ctrl+]", []uint16{0x3B, 0x1E}, []uint64{macFlagControl, 0}},
	}
	for _, c := range cases {
		keys, err := ParseKeys(c.combo)
		if err != nil {
			t.Fatalf("%s: %v", c.combo, err)
		}
		for i, k := range keys {
			code, flag, ok := macKey(k)
			if !ok || code != c.codes[i] || flag != c.flags[i] {
				t.Errorf("%s key %d: got %#x/%#x/%v, want %#x/%#x", c.combo, i, code, flag, ok, c.codes[i], c.flags[i])
			}
		}
	}
	// every letter, digit and F1–F20 has a key code
	for _, n := range []string{"a", "m", "q", "y", "1", "9", "f5", "f13", "f19", "comma", "period", "minus", "equal", "quote", "semicolon", "backslash", "[", "space", "home", "end", "pgup", "ins", "capslock", "prtsc"} {
		keys, _ := ParseKeys(n)
		if _, _, ok := macKey(keys[0]); !ok {
			t.Errorf("%s has no Mac key", n)
		}
	}
	for _, n := range []string{"menu", "f24"} {
		keys, _ := ParseKeys(n)
		if _, _, ok := macKey(keys[0]); ok {
			t.Errorf("%s mapped", n)
		}
	}
	for n, want := range map[string]int{"volumeup": 0, "volumedown": 1, "mute": 7, "playpause": 16, "next": 17, "prev": 18} {
		keys, _ := ParseKeys(n)
		if got, ok := macMediaKeys[keys[0].VK]; !ok || got != want {
			t.Errorf("%s: NX key %d %v, want %d", n, got, ok, want)
		}
		if _, _, ok := macKey(keys[0]); ok {
			t.Errorf("%s also has a key code", n)
		}
	}
	// key codes are unique apart from Print Screen = F13
	seen := map[uint16]uint16{}
	for vk, code := range macKeyCodes {
		if prev, dup := seen[code]; dup && !(code == 0x69 && (vk == 0x2C || prev == 0x2C)) {
			t.Errorf("key code %#x for VK %#x and %#x", code, vk, prev)
		}
		seen[code] = vk
	}
}

func TestMacMovePoint(t *testing.T) {
	// a Retina display: 1512×982 points, 3024×1964 pixels, right of the main one
	b := macRect{X: 1920, Y: -100, W: 1512, H: 982}
	for _, c := range []struct {
		x, y float64
		want macPoint
	}{
		{0, 0, macPoint{1920, -100}},
		{1, 1, macPoint{1920 + 1511.5, -100 + 981.5}},
		{0.5, 0.5, macPoint{1920 + 756, -100 + 491}},
	} {
		if got := macMovePoint(b, 3024, 1964, c.x, c.y); got != c.want {
			t.Errorf("%v,%v → %v, want %v", c.x, c.y, got, c.want)
		}
	}
	if got := macMovePoint(macRect{W: 1920, H: 1080}, 1920, 1080, 1, 1); got != (macPoint{1919, 1079}) {
		t.Errorf("1x display: %v", got)
	}
	if got := macMovePoint(macRect{W: 10, H: 10}, 0, 0, 1, 1); got != (macPoint{}) {
		t.Errorf("empty display: %v", got)
	}
}

func TestMacClamp(t *testing.T) {
	ds := []macRect{{0, 0, 1440, 900}, {1440, -200, 1920, 1080}}
	for _, c := range []struct{ in, want macPoint }{
		{macPoint{100, 100}, macPoint{100, 100}},
		{macPoint{2000, -150}, macPoint{2000, -150}},
		{macPoint{-50, 300}, macPoint{0, 300}},
		{macPoint{500, 1000}, macPoint{500, 899}},
		{macPoint{4000, 500}, macPoint{3359, 500}},
		{macPoint{1000, -100}, macPoint{1000, 0}}, // above the main display, left of the other
	} {
		if got := macClamp(ds, c.in); got != c.want {
			t.Errorf("%v → %v, want %v", c.in, got, c.want)
		}
	}
	if got := macClamp(nil, macPoint{5, 5}); got != (macPoint{5, 5}) {
		t.Errorf("no displays: %v", got)
	}
}

func TestMacDrawArrow(t *testing.T) {
	const w, h, stride = 40, 40, 44 * 4
	f := Frame{Pix: make([]byte, stride*h), Stride: stride, W: w, H: h, BGRA: true}
	for i := range f.Pix {
		f.Pix[i] = 0x80
	}
	px := func(x, y int) [4]byte { i := y*stride + x*4; return [4]byte(f.Pix[i : i+4]) }
	macDrawArrow(f, 10, 5, 19)
	if px(10, 5) != [4]byte{0, 0, 0, 0xFF} {
		t.Errorf("tip %v", px(10, 5))
	}
	if px(11, 8) != [4]byte{0xFF, 0xFF, 0xFF, 0xFF} {
		t.Errorf("fill %v", px(11, 8))
	}
	if px(9, 5) != [4]byte{0x80, 0x80, 0x80, 0x80} || px(30, 5) != [4]byte{0x80, 0x80, 0x80, 0x80} {
		t.Error("drew outside the arrow")
	}
	// scaled ×2 and clipped at the bottom-right corner: no panic, nothing past the row's pixels
	macDrawArrow(f, 35, 30, 38)
	macDrawArrow(f, -5, -5, 38)
	if f.Pix[w*4] != 0x80 { // stride padding untouched
		t.Errorf("padding written: %#x", f.Pix[w*4])
	}
	rgba := frameToRGBA(nil, Frame{Pix: []byte{1, 2, 3, 0, 9, 9, 9, 9}, Stride: 8, W: 1, H: 1, BGRA: true})
	if [4]byte(rgba) != [4]byte{3, 2, 1, 0xFF} || len(rgba) != 4 {
		t.Errorf("rgba %v", rgba)
	}
}
