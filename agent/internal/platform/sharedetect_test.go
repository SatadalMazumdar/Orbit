// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestShareApp(t *testing.T) {
	for _, c := range []struct{ title, exe, want string }{
		{"meet.google.com is sharing your screen.", `C:\Program Files\Google\Chrome\Application\chrome.exe`, "Google Chrome"},
		{"teams.microsoft.com is sharing a window.", `C:\x\msedge.exe`, "Microsoft Edge"},
		{"Firefox — Sharing Indicator", `C:\x\firefox.exe`, "Firefox"},
		{"Sharing control bar | Microsoft Teams", `C:\x\ms-teams.exe`, "Microsoft Teams"},
		{"zoom share toolbar window", `C:\Users\a\AppData\Roaming\Zoom\bin\Zoom.exe`, "Zoom"},
		{"Zoom Meeting", `C:\x\Zoom.exe`, ""},
		{"Inbox - Outlook", `C:\x\olk.exe`, ""},
		{"Sharing plans.docx - Word", `C:\x\WINWORD.EXE`, ""},
		{"x.com is sharing your screen.", "", "your browser"},
	} {
		if got := shareApp(c.title, c.exe); got != c.want {
			t.Errorf("shareApp(%q, %q) = %q, want %q", c.title, c.exe, got, c.want)
		}
	}
}
