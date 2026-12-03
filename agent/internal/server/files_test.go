// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/registry"
	"orbit/internal/tailscale"
)

// ---- a self-contained server for the feature tests (no network, no auth stack) -------------------------

type recDesk struct {
	mu    sync.Mutex
	notes []platform.Note
	clip  string
	sets  int
	snap  string
	priv  bool
	img   []byte // the clipboard's image (PROTOCOL 41): what ClipboardImage reads, SetClipboardImage writes
	isets int    // SetClipboardImage calls
}

func (d *recDesk) ClipboardImage() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.img, nil
}
func (d *recDesk) SetClipboardImage(b []byte) error {
	d.mu.Lock()
	d.img, d.isets = b, d.isets+1
	d.mu.Unlock()
	return nil
}

func (d *recDesk) Notify(n platform.Note) { d.mu.Lock(); d.notes = append(d.notes, n); d.mu.Unlock() }
func (d *recDesk) Clipboard() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.clip, nil
}
func (d *recDesk) SetClipboard(text string) error {
	d.mu.Lock()
	d.clip, d.sets = text, d.sets+1
	d.mu.Unlock()
	return nil
}
func (d *recDesk) OpenURL(string) error                  { return nil }
func (d *recDesk) WatchClipboard(func()) (func(), error) { return func() {}, nil }
func (d *recDesk) ClipboardSnapshot() (string, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snap, d.priv, nil
}
func (d *recDesk) all() []platform.Note {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]platform.Note(nil), d.notes...)
}

// timers is a manual Options.After.
type timers struct {
	mu sync.Mutex
	fs []func()
}

func (c *timers) After(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := len(c.fs)
	c.fs = append(c.fs, f)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		stopped := c.fs[i] != nil
		c.fs[i] = nil
		return stopped
	}
}

func (c *timers) fire() {
	c.mu.Lock()
	fs := c.fs
	c.fs = nil
	c.mu.Unlock()
	for _, f := range fs {
		if f != nil {
			f()
		}
	}
}

type feat struct {
	srv   *Server
	cfg   *config.Store
	desk  *recDesk
	clock *timers
	now   time.Time
	// regAge makes the registry's clock run this much ahead (devices that reported look offline)
	regAge time.Duration
}

var (
	phonePeer = &auth.Peer{DeviceID: "phone1", Name: "Pixel", Kind: "phone", Perms: auth.DefaultPerms("phone")}
	localPeer = &auth.Peer{DeviceID: "self1", Name: "Desk", Kind: "pc", Local: true}
)

func newFeat(t *testing.T, mod func(*Options)) *feat {
	t.Helper()
	f := &feat{desk: &recDesk{}, clock: &timers{}, now: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)}
	f.cfg = config.Memory(config.Config{ID: "self1", Name: "Desk", Kind: "pc", Screen: true, ClipboardSync: true,
		Devices: []config.Device{
			{ID: "phone1", Name: "Pixel", Kind: "phone", NodeID: "n1", Perms: auth.DefaultPerms("phone")},
			{ID: "lap1", Name: "Laptop", Kind: "laptop", NodeID: "n2", Perms: auth.DefaultPerms("laptop")},
		}})
	reg := registry.New(registry.Options{Config: f.cfg, Port: 47800,
		Tailscale:   func(context.Context) (*tailscale.Status, error) { return nil, tailscale.ErrNotFound },
		Accessories: func(context.Context) []model.Accessory { return nil },
		Probe:       func(context.Context, string) bool { return false },
		Actions:     func() []string { return nil },
		Now:         func() time.Time { return time.Now().Add(f.regAge) }})
	opt := Options{Config: f.cfg, Registry: reg, Port: 47800, Desktop: f.desk, After: f.clock.After,
		Now: func() time.Time { return f.now }, Sleep: func(time.Duration) {},
		FilesDir: t.TempDir(), DownloadsDir: t.TempDir()}
	if mod != nil {
		mod(&opt)
	}
	f.srv = New(opt)
	return f
}

// as runs handler h with peer p attached, as the router would.
func as(p *auth.Peer, h http.HandlerFunc, method, target, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:47800"+target, strings.NewReader(body))
	r.RemoteAddr = "100.64.1.2:50000"
	if p != nil && p.Local {
		r.RemoteAddr = "127.0.0.1:50000"
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	if p != nil {
		r = r.WithContext(auth.WithPeer(r.Context(), p))
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func errText(w *httptest.ResponseRecorder) string {
	var e struct{ Error string }
	json.Unmarshal(w.Body.Bytes(), &e)
	return e.Error
}

// stubDisk replaces freeSpace / markDownloaded for one test.
func stubDisk(t *testing.T, free uint64, marked *[]string) {
	oldFree, oldMark := freeSpace, markDownloaded
	freeSpace = func(string) (uint64, error) { return free, nil }
	markDownloaded = func(p string) error { *marked = append(*marked, filepath.Base(p)); return nil }
	t.Cleanup(func() { freeSpace, markDownloaded = oldFree, oldMark })
}

// ---- names ---------------------------------------------------------------------------------------------

func TestCleanNameHardening(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg":                       "photo.jpg",
		`C:\Users\x\evil.exe`:             "evil.exe",
		"../../etc/passwd":                "passwd",
		"a<b>c:d|e?.txt":                  "abcde.txt",
		"nul":                             "_nul",
		"Com1.log":                        "_Com1.log",
		"con.tar.gz":                      "_con.tar.gz",
		"AUX .txt":                        "_AUX .txt",
		"CONIN$":                          "_CONIN$",
		"conout$.log":                     "_conout$.log",
		"COM¹.txt":                        "_COM¹.txt",
		"console.txt":                     "console.txt",
		"report\u202Efdp.exe":             "reportfdp.exe",
		"in\u200Bvis\u2066ible\u2069.txt": "invisible.txt",
		"zero\uFEFFwidth.txt":             "zerowidth.txt",
		" . ":                             "file",
		"":                                "file",
		"tab\there":                       "tabhere",
		"trailing. ":                      "trailing",
		"stream.txt:Zone.Identifier":      "stream.txtZone.Identifier",
		strings.Repeat("é", 100) + ".pdf": strings.Repeat("é", 73) + ".pdf",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"setup.exe":             "setup.exe.download",
		"Setup.EXE ":            "Setup.EXE.download",
		"run.ps1":               "run.ps1.download",
		"x.library-ms":          "x.library-ms.download",
		"x.searchConnector-ms":  "x.searchConnector-ms.download",
		"link.url":              "link.url.download",
		"a.js":                  "a.js.download",
		"dark.theme":            "dark.theme.download",
		"Pack.ThemePack":        "Pack.ThemePack.download",
		"office.rdp":            "office.rdp.download",
		"addin.xll":             "addin.xll.download",
		"fix.diagcab":           "fix.diagcab.download",
		"app.jnlp":              "app.jnlp.download",
		"driver.inf":            "driver.inf.download",
		"site.website":          "site.website.download",
		"run.command":           "run.command.download",
		"prefs.terminal":        "prefs.terminal.download",
		"Tool.app":              "Tool.app.download",
		"do.scpt":               "do.scpt.download",
		"flow.workflow":         "flow.workflow.download",
		"launch.desktop":        "launch.desktop.download",
		"install.sh":            "install.sh.download",
		"Tool.AppImage":         "Tool.AppImage.download",
		"pkg.deb":               "pkg.deb.download",
		"pkg.rpm":               "pkg.rpm.download",
		"invoice.pdf\u202E.exe": "invoice.pdf.exe.download",
		"ev\u200Bil.e\u200Bxe":  "evil.exe.download",
		"photo.jpg":             "photo.jpg",
		"archive.zip":           "archive.zip",
		"setup.exe.download":    "setup.exe.download",
		"noext":                 "noext",
		"con.exe":               "_con.exe.download",
	} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := rfc5987("a b'(ü).txt"); got != "a%20b%27%28%C3%BC%29.txt" {
		t.Errorf("rfc5987 = %s", got)
	}
}

// ---- quotas --------------------------------------------------------------------------------------------

func TestFileQuota(t *testing.T) {
	var q fileQuota
	now := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	var marked []string
	stubDisk(t, 100<<30, &marked)

	// 8 GB + 8 GB from one device fill its 16 GB; the next byte is refused, other devices go on.
	for i := 0; i < 2; i++ {
		r, aerr := q.reserve("a", true, "", maxFile, now)
		if aerr != nil || r.limit != maxFile {
			t.Fatalf("reserve %d: %v", i, aerr)
		}
		r.settle(maxFile)
	}
	if _, aerr := q.reserve("a", true, "", 1, now); aerr == nil || aerr.code != http.StatusTooManyRequests {
		t.Fatalf("device over 16 GB: %v", aerr)
	}
	// A failed transfer gives its reservation back.
	r, aerr := q.reserve("b", true, "", maxFile, now)
	if aerr != nil {
		t.Fatal(aerr)
	}
	r.settle(0)
	// Unknown length: as much as allowed, settled to what was written.
	r, aerr = q.reserve("b", true, "", -1, now)
	if aerr != nil || r.limit != maxFile {
		t.Fatalf("unknown length: %+v %v", r, aerr)
	}
	r.settle(10)
	// 32 GB total across devices.
	for _, dev := range []string{"c"} { // 16 GB + 10 B + 8 GB
		r, aerr := q.reserve(dev, true, "", maxFile, now)
		if aerr != nil {
			t.Fatalf("%s: %v", dev, aerr)
		}
		r.settle(maxFile)
	}
	if _, aerr := q.reserve("f", true, "", maxFile, now); aerr == nil || aerr.code != http.StatusInsufficientStorage {
		t.Fatalf("total over 32 GB: %v", aerr)
	}
	// The user at this PC has no per-device limit, but the total still applies.
	if _, aerr := q.reserve("self", false, "", maxFile, now); aerr == nil {
		t.Fatal("local upload past the total accepted")
	}
	// Two hours later everything is forgotten.
	later := now.Add(quotaWindow + time.Second)
	if r, aerr := q.reserve("a", true, "", maxFile, later); aerr != nil || r.limit != maxFile {
		t.Fatalf("after the window: %v", aerr)
	}

	// Free space: at least 2 GB must stay free.
	stubDisk(t, minFree+100, &marked)
	var q2 fileQuota
	if _, aerr := q2.reserve("a", true, "", 101, now); aerr == nil || aerr.code != http.StatusInsufficientStorage {
		t.Fatalf("disk nearly full: %v", aerr)
	}
	if r, aerr := q2.reserve("a", true, "", -1, now); aerr != nil || r.limit != 100 {
		t.Fatalf("unknown length capped by free space: %+v %v", r, aerr)
	}
}

func TestUploadQuotaAndReceive(t *testing.T) {
	var marked []string
	stubDisk(t, 100<<30, &marked)
	f := newFeat(t, nil)
	up := func(p *auth.Peer, name, body string) *httptest.ResponseRecorder {
		return as(p, f.srv.uploadFile, "POST", "/api/files", body, map[string]string{nameHeader: name})
	}
	w := up(phonePeer, "..%2F..%2Fsetup%E2%80%AE.exe", "MZ hello")
	var fi model.FileInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &fi) != nil || fi.Name != "setup.exe" || fi.Size != 8 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	// Received via ourselves → Downloads, with ".download" and the Mark of the Web.
	path, err := f.srv.receiveFile(model.ShareBody{Kind: "file", Name: fi.Name, FileID: fi.FileID, Via: "self1"}, "phone1", "")
	if err != nil || filepath.Base(path) != "setup.exe.download" {
		t.Fatalf("receive: %q %v", path, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "MZ hello" || len(marked) != 1 || marked[0] != "setup.exe.download" {
		t.Fatalf("saved %q, marked %v", data, marked)
	}
	// A device that has used up its quota is refused before anything is written.
	f.srv.quota().mu.Lock()
	f.srv.quota().entries = append(f.srv.quota().entries, &quotaEntry{dev: "phone1", at: f.now, n: quotaDevice})
	f.srv.quota().mu.Unlock()
	if w := up(phonePeer, "b.txt", "x"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("over quota: %d %s", w.Code, w.Body)
	}
	if w := up(localPeer, "c.txt", "x"); w.Code != 200 {
		t.Fatalf("local upload: %d %s", w.Code, w.Body)
	}
	// Files from an agent that isn't paired here (or lacks the permission) are refused.
	if _, err := f.srv.receiveFile(model.ShareBody{Kind: "file", Name: "x.txt", FileID: "00000000000000aa", Via: "stranger"}, "phone1", ""); err == nil {
		t.Fatal("file from an unpaired agent accepted")
	}
	f.cfg.Update(func(c *config.Config) error { c.Devices[1].Perms[auth.PermFiles] = auth.Deny; return nil })
	if _, err := f.srv.receiveFile(model.ShareBody{Kind: "file", Name: "x.txt", FileID: "00000000000000aa", Via: "lap1"}, "phone1", "lap1"); err == nil ||
		!strings.Contains(err.Error(), "allowed") {
		t.Fatalf("file from an agent without the files permission: %v", err)
	}
}

// `via` names where the bytes are, not who is asking: a sender that points at a PC which neither is it nor
// relayed its message is checked under its own name, so the consent prompt (and "Always allow") is never another
// device's.
func TestReceiveFileViaCantBorrowConsent(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	f := newFeat(t, nil)
	var asked []string
	old := auth.Consent
	t.Cleanup(func() { auth.Consent = old })
	auth.Consent = func(name, perm, detail string) (bool, bool) { asked = append(asked, name); return true, true }
	f.cfg.Update(func(c *config.Config) error { c.Devices[1].Perms[auth.PermFiles] = auth.Ask; return nil })
	share := model.ShareBody{Kind: "file", Name: "x.txt", FileID: "00000000000000aa", Via: "lap1"}

	// phone1 names lap1 without lap1 having relayed anything: no prompt as the laptop, its permission is untouched
	f.srv.receiveFile(share, "phone1", "")
	if d, _ := f.cfg.Get().Device("lap1"); len(asked) != 0 || d.Perms[auth.PermFiles] != auth.Ask {
		t.Fatalf("asked as %v, laptop files = %s", asked, d.Perms[auth.PermFiles])
	}
	// with files denied for the real sender it stops there
	f.cfg.Update(func(c *config.Config) error { c.Devices[0].Perms[auth.PermFiles] = auth.Deny; return nil })
	if _, err := f.srv.receiveFile(share, "phone1", ""); err == nil || !strings.Contains(err.Error(), "allowed") {
		t.Fatalf("sender without files, via another PC: %v", err)
	}
	// relayed by the laptop (or sent by it): the laptop is asked, as before
	f.srv.receiveFile(share, "phone1", "lap1")
	if !slices.Equal(asked, []string{"Laptop"}) {
		t.Fatalf("relayed by the laptop: asked %v", asked)
	}
}
