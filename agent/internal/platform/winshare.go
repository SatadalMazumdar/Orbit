// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "image"

// Pure helpers of window sharing and the keyboard grab (winshare_windows.go, keygrab_windows.go), kept free of
// Win32 so they are tested everywhere.

// Virtual-key codes the keyboard grab looks at.
const (
	vkCodeReturn   = 0x0D
	vkCodeEnd      = 0x23
	vkCodeHome     = 0x24
	vkCodeOEM2     = 0xBF // '/?' on US layouts
	vkCodeLControl = 0xA2
	vkCodeRControl = 0xA3
	vkCodeLMenu    = 0xA4
	vkCodeRMenu    = 0xA5
	vkCodeLWin     = 0x5B
	vkCodeRWin     = 0x5C
)

// shortcutName names a Ctrl+Alt shortcut the dashboard page keeps for itself (window.orbitScreenKey), or "" for a
// key that goes to the remote PC. Only the left Alt counts: Right Alt is AltGr (which also reports a left Ctrl).
func shortcutName(vk uint16, ctrl, lalt, ralt bool) string {
	if !ctrl || !lalt || ralt {
		return ""
	}
	switch {
	case vk >= 'A' && vk <= 'Z':
		return string(rune(vk - 'A' + 'a'))
	case vk >= '0' && vk <= '9':
		return string(rune(vk))
	}
	switch vk {
	case vkCodeReturn:
		return "enter"
	case vkCodeHome:
		return "home"
	case vkCodeEnd:
		return "end"
	case vkCodeOEM2:
		return "slash"
	}
	return ""
}

// iconImage turns a w×h icon drawn by DrawIconEx into a 32-bit top-down DIB (BGRA, alpha premultiplied) into an
// image. Icons without any alpha (old-style) take their transparency from mask, the icon's AND mask drawn the same
// way (white = transparent; nil = opaque).
func iconImage(color, mask []byte, w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	n := min(w*h*4, len(color))
	alpha, premul := false, true
	for i := 0; i+3 < n; i += 4 {
		if a := color[i+3]; a != 0 {
			alpha = true
			if color[i] > a || color[i+1] > a || color[i+2] > a {
				premul = false // GDI left straight colour
			}
		}
	}
	for i := 0; i+3 < n; i += 4 {
		b, g, r, a := color[i], color[i+1], color[i+2], color[i+3]
		if !alpha {
			a = 0xFF
			if i < len(mask) && mask[i] >= 0x80 {
				a = 0
			}
		}
		if a == 0 {
			continue
		}
		if alpha && premul && a < 0xFF {
			r, g, b = unpremul(r, a), unpremul(g, a), unpremul(b, a)
		}
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, b, a
	}
	return img
}

func unpremul(c, a byte) byte { return byte(min(255, (int(c)*255+int(a)/2)/int(a))) }
