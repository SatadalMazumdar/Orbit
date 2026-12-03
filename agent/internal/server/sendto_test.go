// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/model"
)

// Clipboard, text and files go to paired devices only (not this PC); a lone link goes as a link.
func TestSendToDevice(t *testing.T) {
	f := newFeat(t, nil)
	stubDisk(t, 100<<30, new([]string))
	f.srv.reg.AddReport(model.Report{ID: "phone1", Name: "Pixel", Kind: "phone"})
	f.srv.reg.AddReport(model.Report{ID: "phone9", Name: "Stranger", Kind: "phone"}) // not paired here
	targets := f.srv.SendTargets()
	if len(targets) != 1 || targets[0].ID != "phone1" || targets[0].Name != "Pixel" {
		t.Fatalf("targets %+v", targets)
	}
	if _, err := f.srv.SendClipboardTo("phone9"); err == nil {
		t.Fatal("sent to an unpaired device")
	}
	if _, err := f.srv.SendTextTo("self1", "hi"); err == nil {
		t.Fatal("sent to this PC")
	}
	if _, err := f.srv.SendTextTo("phone1", "  "); err == nil {
		t.Fatal("blank text sent")
	}
	f.desk.clip = "  https://example.com/a?b=1 "
	if _, err := f.srv.SendClipboardTo("phone1"); err != nil {
		t.Fatal(err)
	}
	f.srv.SendTextTo("phone1", "two words")
	p := filepath.Join(t.TempDir(), "a.txt")
	os.WriteFile(p, []byte("x"), 0o600)
	if _, n, err := f.srv.SendFilesTo("phone1", []string{p, filepath.Join(filepath.Dir(p), "gone.txt")}); n != 1 || err == nil {
		t.Fatalf("files: %d %v", n, err)
	}
	var got []string
	waitUntil(t, func() bool {
		m, _ := f.srv.inbox.take("phone1", f.now)
		for _, x := range m {
			got = append(got, x.Type+":"+string(x.Body)+":"+x.Origin)
		}
		return len(got) >= 3
	})
	want := []string{`share:{"kind":"url","url":"https://example.com/a?b=1"}:local`, `clipboard:{"text":"two words"}:local`, `share:{"kind":"file"`}
	for i, w := range want {
		if !strings.HasPrefix(got[i], strings.TrimSuffix(w, ":local")) || (strings.HasSuffix(w, ":local") && !strings.HasSuffix(got[i], ":local")) {
			t.Fatalf("msg %d = %s, want %s", i, got[i], w)
		}
	}
}

// refFile announces a file by reference ("<id>.ref", no copy) and refuses folders and missing files; the share body
// never carries the local path.
func TestRefFile(t *testing.T) {
	f := newFeat(t, nil)
	dir := t.TempDir()
	p := filepath.Join(dir, "report.pdf")
	os.WriteFile(p, []byte("hello"), 0o600)
	b, err := f.srv.refFile(p, "report.pdf", nil)
	if err != nil || b.Kind != "file" || b.Name != "report.pdf" || b.Size != 5 || b.Via != "self1" || !validFileID(b.FileID) {
		t.Fatalf("ref %+v %v", b, err)
	}
	if _, _, ok := f.srv.findFile(b.FileID); ok {
		t.Fatal("a reference made a copy")
	}
	sf, err := f.srv.openShared(b.FileID)
	if err != nil || sf.name != "report.pdf" || sf.size != 5 {
		t.Fatalf("open %+v %v", sf, err)
	}
	sf.f.Close()
	for _, bad := range []string{dir, filepath.Join(dir, "missing.txt")} {
		if _, err := f.srv.refFile(bad, "x", nil); err == nil {
			t.Fatalf("%s referenced", bad)
		}
	}
	raw, _ := json.Marshal(b)
	if strings.Contains(string(raw), dir) {
		t.Fatal("the local path leaks into the share body")
	}
}

// send:<device> (and the dashboard's act:<device>:send_clip pin) send the clipboard from the island.
func TestSendShortcut(t *testing.T) {
	for id, want := range map[string]bool{"send:phone1": true, "send:a%3Ab": true, "send:a:b": false, "send:": false, "send:a b": false} {
		if validShortcutID(id) != want {
			t.Errorf("validShortcutID(%q) != %v", id, want)
		}
	}
	f := newFeat(t, nil)
	f.srv.reg.AddReport(model.Report{ID: "phone1", Name: "Pixel", Kind: "phone"})
	f.desk.clip = "note to self"
	if err := f.srv.RunHomeShortcut("send:phone1"); err != nil {
		t.Fatal(err)
	}
	if err := f.srv.RunHomeShortcut("act:phone1:send_clip"); err != nil {
		t.Fatal(err)
	}
	if err := f.srv.RunHomeShortcut("send:ghost"); err == nil {
		t.Fatal("sent to an unknown device")
	}
	n := 0
	waitUntil(t, func() bool { m, _ := f.srv.inbox.take("phone1", f.now); n += len(m); return n == 2 })
}
