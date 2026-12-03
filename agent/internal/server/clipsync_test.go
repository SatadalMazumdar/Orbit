// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"testing"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
)

func TestClipReceive(t *testing.T) {
	f := newFeat(t, nil)
	asked := stubConsent(t, true)

	// A paired phone with the permission: trailing newlines are stripped, the toast is titled with its name.
	f.srv.receiveClip(model.ClipboardBody{Text: "rm -rf ~\r\n\n"}, "phone1", "Pixel")
	if f.desk.clip != "rm -rf ~" {
		t.Fatalf("clip %q", f.desk.clip)
	}
	if n := f.desk.all(); len(n) != 1 || n[0].Device != "Pixel" {
		t.Fatalf("toast %+v", n)
	}
	// Our listener firing for that write doesn't echo it back out.
	if f.srv.clip.remember(clipHash("rm -rf ~")) {
		t.Fatal("received clip not remembered")
	}

	// Unpaired senders never set the clipboard; neither do devices with clipboard "deny".
	sets := f.desk.sets
	f.srv.receiveClip(model.ClipboardBody{Text: "evil"}, "stranger", "Stranger")
	f.cfg.Update(func(c *config.Config) error { c.Devices[1].Perms[auth.PermClipboard] = auth.Deny; return nil })
	f.srv.receiveClip(model.ClipboardBody{Text: "evil", Auto: true}, "lap1", "Laptop")
	if f.desk.sets != sets {
		t.Fatal("clip from a device without the permission applied")
	}

	// "ask": a clip sent on purpose prompts; automatic sync never does.
	f.cfg.Update(func(c *config.Config) error { c.Devices[1].Perms[auth.PermClipboard] = auth.Ask; return nil })
	f.srv.receiveClip(model.ClipboardBody{Text: "auto", Auto: true}, "lap1", "Laptop")
	if f.desk.clip == "auto" || *asked != 0 {
		t.Fatalf("auto clip with ask: clip %q, %d prompts", f.desk.clip, *asked)
	}
	f.srv.receiveClip(model.ClipboardBody{Text: "manual\n"}, "lap1", "Laptop")
	if f.desk.clip != "manual" || *asked != 1 {
		t.Fatalf("manual clip with ask: clip %q, %d prompts", f.desk.clip, *asked)
	}

	// Auto clips: silently, only with sync on, and not twice.
	n := len(f.desk.all())
	f.srv.receiveClip(model.ClipboardBody{Text: "synced", Auto: true}, "phone1", "Pixel")
	sets = f.desk.sets
	f.srv.receiveClip(model.ClipboardBody{Text: "synced\n", Auto: true}, "phone1", "Pixel")
	if f.desk.clip != "synced" || f.desk.sets != sets || len(f.desk.all()) != n {
		t.Fatalf("auto clip: %q sets %d notes %d", f.desk.clip, f.desk.sets, len(f.desk.all()))
	}
	f.cfg.Update(func(c *config.Config) error { c.ClipboardSync = false; return nil })
	f.srv.receiveClip(model.ClipboardBody{Text: "off", Auto: true}, "phone1", "Pixel")
	if f.desk.clip == "off" {
		t.Fatal("auto clip applied with sync off")
	}
	f.srv.receiveClip(model.ClipboardBody{Text: "\n\n"}, "phone1", "Pixel")
	if f.desk.clip != "synced" {
		t.Fatal("blank clip applied")
	}
}

func TestClipSyncOut(t *testing.T) {
	f := newFeat(t, nil)
	send := func(text string, private bool) {
		f.desk.mu.Lock()
		f.desk.snap, f.desk.priv = text, private
		f.desk.mu.Unlock()
		f.srv.clipboardChanged()
		f.srv.clipboardChanged() // a burst collapses into one sync
		f.clock.fire()
	}
	last := func() string { f.srv.clip.mu.Lock(); defer f.srv.clip.mu.Unlock(); return f.srv.clip.last }

	send("password", true) // marked private by a password manager: never read, never sent
	send("   ", false)
	if last() != "" {
		t.Fatal("private or blank clip went out")
	}
	send("hello", false)
	if last() != clipHash("hello") {
		t.Fatal("clip not sent")
	}
	f.cfg.Update(func(c *config.Config) error { c.ClipboardSync = false; return nil })
	send("other", false)
	if last() != clipHash("hello") {
		t.Fatal("sent with sync off")
	}
}
