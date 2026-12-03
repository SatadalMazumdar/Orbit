// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// OSPerms reports the macOS privacy permissions Orbit uses: Accessibility (exact Lock, controlling this Mac from
// another device) and Screen Recording (viewing this Mac's screen, screenshots). Checking never shows a prompt.
// A permission the running macOS doesn't have (Screen Recording before 10.15) counts as granted.
func OSPerms() []OSPerm {
	loadLockFns()
	out := []OSPerm{{ID: "accessibility", Label: "Accessibility", Why: "Lock this Mac exactly and control it from your other devices",
		Granted: lockFns.axTrusted == nil || lockFns.axTrusted()}}
	if loadCG() == nil {
		out = append(out, OSPerm{ID: "screen", Label: "Screen & System Audio Recording",
			Why: "View this Mac’s screen and take screenshots from your other devices", Granted: cg.preflight == nil || cg.preflight()})
	}
	return out
}

// osPermPane is the System Settings → Privacy & Security pane of each permission.
var osPermPane = map[string]string{
	"accessibility": "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
	"screen":        "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
}

// OpenOSPerm opens the System Settings pane where id is turned on.
func OpenOSPerm(id string) error {
	u, ok := osPermPane[id]
	if !ok {
		return ErrUnsupported
	}
	return OpenBrowser(u)
}
