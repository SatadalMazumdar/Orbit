// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/model"
)

// getFile is GET /api/files/{id} as peer p.
func getFile(f *feat, p *auth.Peer, id string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/files/"+id, nil)
	r.SetPathValue("fileId", id)
	if p != nil {
		r = r.WithContext(auth.WithPeer(r.Context(), p))
	}
	w := httptest.NewRecorder()
	f.srv.downloadFile(w, r)
	return w
}

var lapPeer = &auth.Peer{DeviceID: "lap1", Name: "Laptop", Kind: "laptop", Perms: auth.DefaultPerms("laptop")}

// Cancel stops a receive for good: the running try ends, nothing is saved or written back, and a restart finds
// nothing to resume.
func TestCancelStopsReceive(t *testing.T) {
	e, a := newReceiveEnv(t)
	data := strings.Repeat("x", 100000)
	hold := make(chan struct{})
	a.mu.Lock()
	a.files["00000000000000d1"], a.hold = data, hold
	a.mu.Unlock()
	b := model.ShareBody{Kind: "file", Name: "big.bin", Size: int64(len(data)), FileID: "00000000000000d1", Via: "lap1"}
	j := inJob{ID: inJobID("lap1", b.FileID), Share: b, Sender: "android-1", Payer: "android-1", Started: time.Now(), Next: time.Now()}
	os.MkdirAll(e.srv.inDir(), 0o700)
	meta, part := e.srv.inPaths(j.ID)
	raw, _ := json.Marshal(j)
	os.WriteFile(meta, raw, 0o600)
	e.srv.loadIncoming()
	e.srv.resumeDue()
	waitUntil(t, func() bool { l := e.srv.incomingList(); return len(l) == 1 && l[0].Done > 0 })
	if !e.srv.cancelIncoming(j.ID) {
		t.Fatal("cancel found nothing")
	}
	e.srv.bg.Wait()
	close(hold)
	for _, p := range []string{meta, part, filepath.Join(e.srv.opt.DownloadsDir, "big.bin")} {
		if fileExists(p) {
			t.Fatalf("%s left after cancel", filepath.Base(p))
		}
	}
	if len(e.srv.incomingList()) != 0 {
		t.Fatal("still listed")
	}
	// a late pause or save of the cancelled run writes nothing
	r := &inRun{job: &j, cancelled: true}
	e.srv.pauseJob(r, errors.New("x"))
	e.srv.saveJob(&j)
	if fileExists(meta) {
		t.Fatal("a cancelled job was written back")
	}
	if _, err := e.srv.tryJob(r); !errors.Is(err, errCancelled) {
		t.Fatalf("try after cancel: %v", err)
	}
}

// A drive that can't hold the downloaded-from-the-internet mark keeps the file; a rename across volumes copies into
// the handle reserved in the folder, and an existing link by that name is never written through.
func TestPlaceKeepsFile(t *testing.T) {
	e, a := newReceiveEnv(t)
	oldMark := markDownloaded
	markDownloaded = func(string) error { return errors.New("no alternate data streams here") }
	t.Cleanup(func() { markDownloaded = oldMark })
	a.mu.Lock()
	a.files["00000000000000e1"] = "keep me"
	a.mu.Unlock()
	e.msg(t, model.Msg{ID: "m1", Type: "share", From: "android-1", FromName: "Pixel", To: "self1", Body: body(model.ShareBody{
		Kind: "file", Name: "a.txt", Size: 7, FileID: "00000000000000e1", Via: "lap1"})}, nil)
	if got, _ := os.ReadFile(filepath.Join(e.srv.opt.DownloadsDir, "a.txt")); string(got) != "keep me" {
		t.Fatalf("file without the mark: %q", got)
	}

	// across volumes
	dl := t.TempDir()
	outside := filepath.Join(t.TempDir(), "victim.txt")
	os.WriteFile(outside, []byte("untouched"), 0o600)
	if runtime.GOOS != "windows" {
		os.Symlink(outside, filepath.Join(dl, "x.bin"))
	}
	part := filepath.Join(t.TempDir(), "x.part")
	os.WriteFile(part, []byte("payload"), 0o600)
	old := renameFile
	renameFile = func(string, string) error { return errors.New("cross-device link") }
	t.Cleanup(func() { renameFile = old })
	root, _ := os.OpenRoot(dl)
	defer root.Close()
	dst, err := placeFile(part, dest{root: root, dir: dl, name: "x.bin"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "payload" || fileExists(part) {
		t.Fatalf("copied %q, part left %v", got, fileExists(part))
	}
	if got, _ := os.ReadFile(outside); string(got) != "untouched" {
		t.Fatal("wrote through a link")
	}
}

// A folder send can't bring more files than it announced, nor more than 16 GB; a sender's backslash in a name
// becomes '_'.
func TestFolderCaps(t *testing.T) {
	f := newFeat(t, nil)
	b := model.ShareBody{Folder: "F", Batch: "00000000000000f2", Count: 2, Size: 10}
	for i := 0; i < 2; i++ {
		if err := f.srv.admitBatch("phone1", b); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.srv.admitBatch("phone1", b); err == nil {
		t.Fatal("a third file of two")
	}
	big := model.ShareBody{Folder: "G", Batch: "00000000000000f3", Count: 3, Size: 9 << 30}
	if err := f.srv.admitBatch("phone1", big); err != nil {
		t.Fatal(err)
	}
	if err := f.srv.admitBatch("phone1", big); err == nil || !strings.Contains(err.Error(), "16 GB") {
		t.Fatalf("past 16 GB: %v", err)
	}
	if runtime.GOOS != "windows" {
		root := t.TempDir()
		os.WriteFile(filepath.Join(root, `a\b.txt`), []byte("x"), 0o600)
		files, err := walkFolder(root)
		if err != nil || len(files) != 1 || files[0].rel != "a_b.txt" {
			t.Fatalf("walk %+v %v", files, err)
		}
		if _, ok := relParts(files[0].rel); !ok {
			t.Fatal("the mapped name is refused")
		}
	}
}

// Only the devices a file was sent to may fetch it; an upload names its recipient; an old upload stays open.
func TestFetchOnlyRecipients(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	f := newFeat(t, nil)
	f.srv.reg.AddReport(model.Report{ID: "phone1", Name: "Pixel", Kind: "phone"})
	p := filepath.Join(t.TempDir(), "doc.txt")
	os.WriteFile(p, []byte("doc"), 0o600)
	b, _ := f.srv.refFile(p, "doc.txt", nil)
	if left, err := f.srv.sendBodies("phone1", []model.ShareBody{b}); err != nil || len(left) != 0 {
		t.Fatal(err)
	}
	if w := getFile(f, phonePeer, b.FileID); w.Code != 200 {
		t.Fatalf("recipient: %d", w.Code)
	}
	if w := getFile(f, lapPeer, b.FileID); w.Code != 404 {
		t.Fatalf("another device: %d", w.Code)
	}
	if w := getFile(f, localPeer, b.FileID); w.Code != 200 {
		t.Fatalf("the user here: %d", w.Code)
	}
	// a phone's upload for the laptop
	up := as(phonePeer, f.srv.uploadFile, "POST", "/api/files", "hi", map[string]string{nameHeader: "a.txt", toHeader: "lap1"})
	var fi model.FileInfo
	json.Unmarshal(up.Body.Bytes(), &fi)
	other := &auth.Peer{DeviceID: "phone2", Name: "Other", Kind: "phone", Perms: auth.DefaultPerms("phone")}
	if getFile(f, lapPeer, fi.FileID).Code != 200 || getFile(f, phonePeer, fi.FileID).Code != 200 || getFile(f, other, fi.FileID).Code != 404 {
		t.Fatal("upload recipients")
	}
	// an older app names no one: open as before, until its share through this PC names the target
	up = as(phonePeer, f.srv.uploadFile, "POST", "/api/files", "old", map[string]string{nameHeader: "b.txt"})
	json.Unmarshal(up.Body.Bytes(), &fi)
	if getFile(f, other, fi.FileID).Code != 200 {
		t.Fatal("an old upload was closed")
	}
	f.srv.noteShare(model.Msg{From: "phone1", To: "lap1"}, model.ShareBody{Kind: "file", FileID: fi.FileID, Via: "self1"})
	if getFile(f, other, fi.FileID).Code != 404 || getFile(f, lapPeer, fi.FileID).Code != 200 {
		t.Fatal("the share didn't close it to its target")
	}
	// someone else's share msg can't add itself
	f.srv.noteShare(model.Msg{From: "phone2", To: "phone2"}, model.ShareBody{Kind: "file", FileID: fi.FileID, Via: "self1"})
	if getFile(f, other, fi.FileID).Code != 404 {
		t.Fatal("a stranger added itself")
	}
}

// A file swapped for another of the same size and time is noticed (identity).
func TestRefIdentity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("rename over an open file")
	}
	f := newFeat(t, nil)
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	os.WriteFile(p, []byte("same"), 0o600)
	st, _ := os.Stat(p)
	b, _ := f.srv.refFile(p, "a.txt", nil)
	q := filepath.Join(dir, "b.txt")
	os.WriteFile(q, []byte("same"), 0o600)
	os.Chtimes(q, st.ModTime(), st.ModTime())
	os.Rename(q, p)
	if w := getFile(f, localPeer, b.FileID); w.Code != 410 {
		t.Fatalf("swapped file: %d", w.Code)
	}
}

// A queue file that can't be read is kept aside and the user told; cancelling one send keeps uploads another needs.
func TestQueueFileSafety(t *testing.T) {
	files := t.TempDir()
	os.MkdirAll(filepath.Join(files, "queue"), 0o700)
	os.WriteFile(filepath.Join(files, "queue", "queue.json"), []byte("{not json"), 0o600)
	f := newFeat(t, func(o *Options) { o.FilesDir = files })
	f.srv.queue()
	if !fileExists(filepath.Join(files, "queue", "queue.json.bad")) {
		t.Fatal("the unreadable queue wasn't kept")
	}
	if n := f.desk.all(); len(n) != 1 || !strings.Contains(n[0].Text, "queue.json.bad") {
		t.Fatalf("notes %+v", n)
	}
	stubDisk(t, 100<<30, new([]string))
	up := as(localPeer, f.srv.uploadFile, "POST", "/api/files", "x", map[string]string{nameHeader: "x.txt"})
	var fi model.FileInfo
	json.Unmarshal(up.Body.Bytes(), &fi)
	body := model.ShareBody{Kind: "file", FileID: fi.FileID, Via: "self1"}
	f.srv.enqueue(&queueItem{To: "phone1", Bodies: []model.ShareBody{body}})
	f.srv.enqueue(&queueItem{To: "lap1", Bodies: []model.ShareBody{body}})
	f.srv.cancelQueued(f.srv.queue().items[0].ID)
	if _, _, ok := f.srv.findFile(fi.FileID); !ok {
		t.Fatal("deleted an upload another queued send needs")
	}
	f.srv.cancelQueued(f.srv.queue().items[0].ID)
	if _, _, ok := f.srv.findFile(fi.FileID); ok {
		t.Fatal("the last send's upload stayed")
	}
	// synced writes leave no temp file
	if ents, _ := os.ReadDir(filepath.Join(files, "queue")); len(ents) != 2 { // queue.json + queue.json.bad
		t.Fatalf("queue folder %v", ents)
	}
}
