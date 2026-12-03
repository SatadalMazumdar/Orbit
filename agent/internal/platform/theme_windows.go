// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import "golang.org/x/sys/windows/registry"

// SystemAccent is Windows' accent colour (Settings → Personalization → Colors) as 0xRRGGBB.
func SystemAccent() (uint32, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\DWM`, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue("AccentColor"); err == nil { // 0xAABBGGRR
		return uint32(v&0xFF)<<16 | uint32(v>>8&0xFF)<<8 | uint32(v>>16&0xFF), true
	}
	if v, _, err := k.GetIntegerValue("ColorizationColor"); err == nil { // 0xAARRGGBB
		return uint32(v & 0xFFFFFF), true
	}
	return 0, false
}

// themeChanged makes both islands re-read the theme, like a Windows theme change.
func themeChanged() {
	for _, h := range []uintptr{islandHwnd(), mediaHwnd()} {
		if h != 0 {
			procPostMessageW.Call(h, wmSettingChange, 0, 0)
		}
	}
}

func islandHwnd() uintptr { popup.Lock(); defer popup.Unlock(); return popup.hwnd }
func mediaHwnd() uintptr  { mi.Lock(); defer mi.Unlock(); return mi.hwnd }
