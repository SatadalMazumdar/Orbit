// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"cmp"
	"path/filepath"
	"strings"
)

// Screen sharing in other apps, for privacy mode (PROTOCOL 48): meeting apps and browsers show a small window of
// their own while they share the screen ("meet.google.com is sharing your screen.", Teams' "Sharing control bar",
// Zoom's share toolbar, Firefox's sharing indicator). shareApp names the app such a window belongs to, "" when it
// isn't one. Pure, so it's tested everywhere; sharedetect_windows.go looks at the windows.

var friendlyExe = map[string]string{
	"chrome": "Google Chrome", "msedge": "Microsoft Edge", "brave": "Brave", "opera": "Opera", "vivaldi": "Vivaldi",
	"arc": "Arc", "firefox": "Firefox", "zoom": "Zoom", "ms-teams": "Microsoft Teams", "teams": "Microsoft Teams",
	"slack": "Slack", "discord": "Discord", "webex": "Webex", "ciscocollabhost": "Webex", "atmgr": "Webex",
	"skype": "Skype", "whatsapp": "WhatsApp", "anydesk": "AnyDesk", "teamviewer": "TeamViewer",
}

// browserPhrases: what a browser's sharing bar says.
var browserPhrases = []string{"is sharing your screen", "is sharing your entire screen", "is sharing a window",
	"is sharing this tab", "is sharing a tab", "is sharing this window"}

// apps whose own windows say "sharing" only while they share.
var sharingApps = map[string][]string{
	"zoom": {"share", "sharing"}, "ms-teams": {"sharing"}, "teams": {"sharing"}, "slack": {"screen share", "sharing"},
	"discord": {"screen share", "streaming"}, "webex": {"sharing"}, "ciscocollabhost": {"sharing"}, "atmgr": {"sharing"},
	"skype": {"sharing"}, "anydesk": {"session"}, "teamviewer": {"session"},
}

func shareApp(title, exe string) string {
	t := strings.ToLower(strings.TrimSpace(title))
	if t == "" {
		return ""
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/"))), ".exe")
	name := friendlyExe[base]
	for _, p := range browserPhrases {
		if strings.Contains(t, p) {
			return cmp.Or(name, "your browser")
		}
	}
	if strings.Contains(t, "sharing indicator") || strings.Contains(t, "you are screen sharing") ||
		strings.Contains(t, "you're sharing") || strings.Contains(t, "you are sharing") || strings.Contains(t, "sharing control bar") {
		return cmp.Or(name, "another app")
	}
	for _, w := range sharingApps[base] {
		if strings.Contains(t, w) {
			return name
		}
	}
	return ""
}
