// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"slices"
	"testing"

	"orbit/internal/auth"
	"orbit/internal/config"
)

// A running screen session (its stream and input pipe were authenticated once, when they started) ends when its
// device is unpaired or its screen permission is narrowed; other config changes leave it alone.
func TestScreenSessionEndsOnRevoke(t *testing.T) {
	stubBanner(t)
	setPhone := func(f *feat, edit func(c *config.Config, i int)) {
		f.cfg.Update(func(c *config.Config) error {
			edit(c, slices.IndexFunc(c.Devices, func(d config.Device) bool { return d.ID == "phone1" }))
			return nil
		})
	}
	for _, tc := range []struct {
		name string
		edit func(c *config.Config, i int)
		ends bool
	}{
		{"unrelated change", func(c *config.Config, i int) { c.Devices[i].Name = "Pixel 9" }, false},
		{"other permission", func(c *config.Config, i int) { c.Devices[i].Perms[auth.PermFiles] = auth.Deny }, false},
		{"control denied", func(c *config.Config, i int) { c.Devices[i].Perms[auth.PermScreenControl] = auth.Deny }, true},
		{"view denied", func(c *config.Config, i int) { c.Devices[i].Perms[auth.PermScreenView] = auth.Deny }, true},
		{"unpaired", func(c *config.Config, i int) { c.Devices = slices.Delete(c.Devices, i, i+1) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFeat(t, func(o *Options) { o.Screen = &fakeScreen{} })
			tok, end, done := controlSession(t, f)
			defer end()
			setPhone(f, tc.edit)
			if tc.ends {
				<-done // the stream ended with the session
				if f.srv.ScreenSessions() != 0 {
					t.Fatal("session survived")
				}
				if w := as(phonePeer, f.srv.screenInput, "POST", "/api/screen/input?session="+tok, `{"events":[{"t":"click"}]}`, nil); w.Code != 403 {
					t.Fatalf("input after revoke: %d %s", w.Code, w.Body)
				}
				return
			}
			if !f.streaming(tok) {
				t.Fatal("session ended on an unrelated change")
			}
			end()
			<-done
		})
	}
}
