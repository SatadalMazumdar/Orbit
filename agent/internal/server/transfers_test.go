// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/model"
)

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// cutReader gives n bytes of s, then fails like a dropped connection.
type cutReader struct {
	r io.Reader
}

func cutAfter(s string, n int) io.Reader {
	return &cutReader{r: io.MultiReader(strings.NewReader(s[:n]), errReader{})}
}
func (c *cutReader) Read(p []byte) (int, error) { return c.r.Read(p) }

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

// asBody is `as` with any request body (a reader that may fail half way).
func asBody(p *auth.Peer, h http.HandlerFunc, method, target string, body io.Reader, id string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:47800"+target, body)
	r.RemoteAddr = "100.64.1.2:50000"
	if p != nil && p.Local {
		r.RemoteAddr = "127.0.0.1:50000"
	}
	if id != "" {
		r.SetPathValue("id", id)
	}
	if p != nil {
		r = r.WithContext(auth.WithPeer(r.Context(), p))
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// ---- 43.1 resumable uploads ---------------------------------------------------------------------------------

// An upload that drops half way goes on from the byte the PC has; the SHA-256 is checked at the end; asking for the
// result again answers the same; only the device that opened an upload can see it.
func TestResumableUpload(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	f := newFeat(t, nil)
	data := strings.Repeat("orbit resumes ", 5000) // 70 kB
	w := as(phonePeer, f.srv.createUpload, "POST", "/api/uploads", `{"name":"..%2Fclip.mp4","size":70000}`, nil)
	var up upReply
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &up) != nil || !validFileID(up.UploadID) || up.Offset != 0 || up.Size != 70000 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	id := up.UploadID
	// the connection drops after 30000 bytes: they are kept
	w = asBody(phonePeer, f.srv.putUpload, "PUT", "/api/uploads/"+id+"?offset=0", cutAfter(data, 30000), id)
	if w.Code != 400 {
		t.Fatalf("cut put: %d %s", w.Code, w.Body)
	}
	w = asBody(phonePeer, f.srv.uploadStatus, "GET", "/api/uploads/"+id, nil, id)
	if json.Unmarshal(w.Body.Bytes(), &up) != nil || up.Offset != 30000 {
		t.Fatalf("status after the drop: %s", w.Body)
	}
	// another device can't see it; a wrong offset is answered with the right one
	other := &auth.Peer{DeviceID: "lap1", Name: "Laptop", Kind: "laptop", Perms: auth.DefaultPerms("laptop")}
	if w := asBody(other, f.srv.uploadStatus, "GET", "/api/uploads/"+id, nil, id); w.Code != 404 {
		t.Fatalf("someone else's upload: %d", w.Code)
	}
	w = asBody(phonePeer, f.srv.putUpload, "PUT", "/api/uploads/"+id+"?offset=0", strings.NewReader(data), id)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"offset":30000`) {
		t.Fatalf("wrong offset: %d %s", w.Code, w.Body)
	}
	// finishing early is refused
	if w := asBody(phonePeer, f.srv.finishUpload, "POST", "/api/uploads/"+id+"/done", strings.NewReader(`{}`), id); w.Code != 409 {
		t.Fatalf("done too early: %d %s", w.Code, w.Body)
	}
	// after a restart of Orbit the running hash is gone: it is read from the disk again
	upStateOf.Delete(f.srv)
	w = asBody(phonePeer, f.srv.putUpload, "PUT", "/api/uploads/"+id+"?offset=30000", strings.NewReader(data[30000:40000]), id)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &up) != nil || up.Offset != 40000 {
		t.Fatalf("second part: %d %s", w.Code, w.Body)
	}
	w = asBody(phonePeer, f.srv.putUpload, "PUT", "/api/uploads/"+id+"?offset=40000", strings.NewReader(data[40000:]+"extra"), id)
	if w.Code != 413 {
		t.Fatalf("more than the size: %d %s", w.Code, w.Body)
	}
	w = asBody(phonePeer, f.srv.putUpload, "PUT", "/api/uploads/"+id+"?offset=40000", strings.NewReader(data[40000:]), id)
	if w.Code != 200 {
		t.Fatalf("last part: %d %s", w.Code, w.Body)
	}
	w = asBody(phonePeer, f.srv.finishUpload, "POST", "/api/uploads/"+id+"/done", strings.NewReader(`{"sha256":"`+sum(data)+`"}`), id)
	var fi model.FileInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &fi) != nil || fi.Name != "clip.mp4" || fi.Size != 70000 || fi.SHA256 != sum(data) {
		t.Fatalf("done: %d %s", w.Code, w.Body)
	}
	p, _, ok := f.srv.findFile(fi.FileID)
	if got, _ := os.ReadFile(p); !ok || string(got) != data {
		t.Fatal("the upload isn't the file sent")
	}
	if f.srv.readSHA(fi.FileID) != sum(data) {
		t.Fatal("no SHA-256 beside the upload")
	}
	// a lost answer: asking again gives the same file
	w = asBody(phonePeer, f.srv.finishUpload, "POST", "/api/uploads/"+id+"/done", strings.NewReader(`{}`), id)
	var again model.FileInfo
	if json.Unmarshal(w.Body.Bytes(), &again) != nil || again.FileID != fi.FileID {
		t.Fatalf("done again: %s", w.Body)
	}
	// GET answers a Range request and names the hash
	r := httptest.NewRequest("GET", "/api/files/"+fi.FileID, nil)
	r.SetPathValue("fileId", fi.FileID)
	r.Header.Set("Range", "bytes=69990-")
	rw := httptest.NewRecorder()
	f.srv.downloadFile(rw, r)
	if rw.Code != 206 || rw.Body.String() != data[69990:] || rw.Header().Get(shaHeader) != sum(data) {
		t.Fatalf("range: %d %q %v", rw.Code, rw.Body, rw.Header())
	}
}

// A damaged upload (the hash the sender computed doesn't match) is thrown away; sizes past 8 GB are refused.
func TestResumableUploadDamaged(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	f := newFeat(t, nil)
	w := as(localPeer, f.srv.createUpload, "POST", "/api/uploads", `{"name":"a.bin","size":3}`, nil)
	var up upReply
	json.Unmarshal(w.Body.Bytes(), &up)
	id := up.UploadID
	asBody(localPeer, f.srv.putUpload, "PUT", "/api/uploads/"+id+"?offset=0", strings.NewReader("abc"), id)
	w = asBody(localPeer, f.srv.finishUpload, "POST", "/api/uploads/"+id+"/done", strings.NewReader(`{"sha256":"`+sum("abd")+`"}`), id)
	if w.Code != 422 {
		t.Fatalf("damaged: %d %s", w.Code, w.Body)
	}
	if _, ok := f.srv.readUp(id); ok {
		t.Fatal("a damaged upload was kept")
	}
	if w := as(localPeer, f.srv.createUpload, "POST", "/api/uploads", `{"name":"big.iso","size":8589934593}`, nil); w.Code != 413 {
		t.Fatalf("over 8 GB: %d", w.Code)
	}
	stubDisk(t, minFree+10, new([]string))
	if w := as(phonePeer, f.srv.createUpload, "POST", "/api/uploads", `{"name":"a","size":11}`, nil); w.Code != 507 {
		t.Fatalf("disk full: %d", w.Code)
	}
}

// A file sent by reference is served while it is unchanged; once changed the receiver is told (410).
func TestRefChanged(t *testing.T) {
	f := newFeat(t, nil)
	p := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(p, []byte("first"), 0o600)
	b, err := f.srv.refFile(p, "notes.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/files/"+b.FileID, nil)
		r.SetPathValue("fileId", b.FileID)
		w := httptest.NewRecorder()
		f.srv.downloadFile(w, r)
		return w
	}
	if w := get(); w.Code != 200 || w.Body.String() != "first" {
		t.Fatalf("ref: %d %s", w.Code, w.Body)
	}
	r := httptest.NewRequest("GET", "/api/files/"+b.FileID+"/sha256", nil)
	r.SetPathValue("fileId", b.FileID)
	w := httptest.NewRecorder()
	f.srv.fileSHA(w, r)
	if !strings.Contains(w.Body.String(), sum("first")) {
		t.Fatalf("sha of a ref: %s", w.Body)
	}
	if ref, _ := f.srv.readRef(b.FileID); ref.SHA256 != sum("first") {
		t.Fatal("the computed hash isn't remembered")
	}
	os.WriteFile(p, []byte("second!"), 0o600)
	if w := get(); w.Code != 410 {
		t.Fatalf("changed file: %d", w.Code)
	}
}

// ---- 43.2 receiving with resume -----------------------------------------------------------------------------

func newReceiveEnv(t *testing.T) (*env, *fakeAgent) {
	t.Helper()
	a := newFakeAgent(t)
	e := newEnv(t, withAgent(a))
	e.pairAgent(t, "lap1", "127.0.0.1", a.port, testKey)
	e.phoneAuth(t, "android-1")
	e.rename("android-1", "Pixel")
	e.reg.RefreshNow(context.Background())
	return e, a
}

// A connection that drops half way is picked up with a Range request; the SHA-256 is checked; a file that arrives
// damaged twice is given up, leaving nothing behind; an older sender that knows no hash still works.
func TestReceiveResumes(t *testing.T) {
	e, a := newReceiveEnv(t)
	data := strings.Repeat("0123456789", 10000)
	a.mu.Lock()
	a.files["00000000000000a1"], a.cut["00000000000000a1"], a.sha["00000000000000a1"] = data, 40000, sum(data)
	a.files["00000000000000a2"], a.sha["00000000000000a2"] = "tampered", sum("original")
	a.files["00000000000000a3"] = "old sender"
	a.mu.Unlock()
	share := func(id string, b model.ShareBody) {
		e.msg(t, model.Msg{ID: id, Type: "share", From: "android-1", FromName: "Pixel", To: "self1", Body: body(b)}, nil)
	}
	share("r1", model.ShareBody{Kind: "file", Name: "big.bin", Size: int64(len(data)), FileID: "00000000000000a1", Via: "lap1"})
	dl := e.srv.opt.DownloadsDir
	if got, err := os.ReadFile(filepath.Join(dl, "big.bin")); err != nil || string(got) != data {
		t.Fatalf("resumed file: %d bytes, %v", len(got), err)
	}
	a.mu.Lock()
	ranges := slices.Clone(a.ranges)
	a.ranges = nil
	a.mu.Unlock()
	if !slices.Equal(ranges, []string{"", "bytes=40000-"}) {
		t.Fatalf("ranges %q", ranges)
	}
	share("r2", model.ShareBody{Kind: "file", Name: "bad.bin", Size: 8, FileID: "00000000000000a2", Via: "lap1"})
	if _, err := os.Stat(filepath.Join(dl, "bad.bin")); err == nil {
		t.Fatal("a damaged file was saved")
	}
	share("r3", model.ShareBody{Kind: "file", Name: "old.txt", Size: 10, FileID: "00000000000000a3", Via: "lap1"})
	if got, _ := os.ReadFile(filepath.Join(dl, "old.txt")); string(got) != "old sender" {
		t.Fatalf("old sender: %q", got)
	}
	if ents, _ := os.ReadDir(e.srv.inDir()); len(ents) > 1 { // folders.json at most
		t.Fatalf("left in the private folder: %v", ents)
	}
	titles := e.desk.titles()
	if !slices.Contains(titles, "Pixel: Couldn't receive a file") || !slices.Contains(titles, "Pixel: File") {
		t.Fatalf("toasts %v", titles)
	}
}

// After a restart, an unfinished transfer continues from its .part when the sender is back.
func TestReceiveResumesAfterRestart(t *testing.T) {
	e, a := newReceiveEnv(t)
	data := strings.Repeat("abcdefgh", 4096)
	a.mu.Lock()
	a.files["00000000000000b1"], a.sha["00000000000000b1"] = data, sum(data)
	a.mu.Unlock()
	b := model.ShareBody{Kind: "file", Name: "movie.mkv", Size: int64(len(data)), FileID: "00000000000000b1", Via: "lap1"}
	j := inJob{ID: inJobID("lap1", b.FileID), Share: b, Sender: "android-1", Payer: "android-1", Started: time.Now().Add(-time.Hour), Next: time.Now()}
	os.MkdirAll(e.srv.inDir(), 0o700)
	meta, part := e.srv.inPaths(j.ID)
	raw, _ := json.Marshal(j)
	os.WriteFile(meta, raw, 0o600)
	os.WriteFile(part, []byte(data[:10000]), 0o600)
	e.srv.loadIncoming()
	if l := e.srv.incomingList(); len(l) != 1 || l[0].Done != 0 || l[0].State != "paused" {
		t.Fatalf("list %+v", l)
	}
	e.srv.resumeDue()
	e.srv.bg.Wait()
	if got, _ := os.ReadFile(filepath.Join(e.srv.opt.DownloadsDir, "movie.mkv")); string(got) != data {
		t.Fatalf("after restart: %d bytes", len(got))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !slices.Equal(a.ranges, []string{"bytes=10000-"}) {
		t.Fatalf("ranges %q", a.ranges)
	}
}

// A folder send lands as its tree in one new folder; paths that leave it are refused.
func TestReceiveFolder(t *testing.T) {
	e, a := newReceiveEnv(t)
	a.mu.Lock()
	a.files["00000000000000c1"], a.files["00000000000000c2"], a.files["00000000000000c3"] = "one", "two", "evil"
	a.mu.Unlock()
	os.MkdirAll(filepath.Join(e.srv.opt.DownloadsDir, "Photos"), 0o755) // taken: the send gets "Photos (1)"
	share := func(id, fileID, rel string) {
		e.msg(t, model.Msg{ID: id, Type: "share", From: "android-1", FromName: "Pixel", To: "self1", Body: body(model.ShareBody{
			Kind: "file", Name: filepath.Base(rel), Size: 3, FileID: fileID, Via: "lap1", Folder: "Photos", Rel: rel,
			Batch: "00000000000000f1", Count: 2})}, nil)
	}
	share("f1", "00000000000000c1", "2026/trip/one.txt")
	share("f2", "00000000000000c2", "two.txt")
	share("f3", "00000000000000c3", "../../evil.txt")
	root := filepath.Join(e.srv.opt.DownloadsDir, "Photos (1)")
	for rel, want := range map[string]string{"2026/trip/one.txt": "one", "two.txt": "two"} {
		if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", rel, got, err)
		}
	}
	for _, p := range []string{filepath.Join(e.srv.opt.DownloadsDir, "evil.txt"), filepath.Join(filepath.Dir(e.srv.opt.DownloadsDir), "evil.txt")} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("traversal wrote %s", p)
		}
	}
	titles := e.desk.titles()
	if n := strings.Count(strings.Join(titles, "|"), "Pixel: Folder"); n != 1 {
		t.Fatalf("toasts %v", titles)
	}
}

func TestRelParts(t *testing.T) {
	for rel, want := range map[string]string{
		"a/b/c.txt":         "a|b|c.txt",
		"run.exe":           "run.exe.download",
		"CON/x.txt":         "_CON|x.txt",
		"sub/re\u202Ev.pdf": "sub|rev.pdf",
	} {
		got, ok := relParts(rel)
		if !ok || strings.Join(got, "|") != want {
			t.Errorf("relParts(%q) = %q %v, want %q", rel, got, ok, want)
		}
	}
	for _, bad := range []string{"", "/etc/passwd", "../x", "a/../../x", "a//b", `a\b`, `C:\x`, "a/./b", "a/ . /b", "x\x00y",
		strings.Repeat("d/", 40) + "f", strings.Repeat("x", 2000)} {
		if got, ok := relParts(bad); ok {
			t.Errorf("relParts(%q) accepted: %q", bad, got)
		}
	}
}

// A folder made of links can't send what the links point at; a link inside a received folder stops the save.
func TestFolderLinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("s"), 0o600)
	os.MkdirAll(filepath.Join(root, "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "sub", "a.txt"), []byte("a"), 0o600)
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Skip("no symlinks here")
	}
	os.Symlink(outside, filepath.Join(root, "linkdir"))
	files, err := walkFolder(root)
	if err != nil || len(files) != 1 || files[0].rel != "sub/a.txt" {
		t.Fatalf("walk %+v %v", files, err)
	}
	// a member swapped for a link after the walk is refused
	os.Remove(filepath.Join(root, "sub", "a.txt"))
	os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "sub", "a.txt"))
	f := newFeat(t, nil)
	if _, err := f.srv.refFile(files[0].abs, "a.txt", files[0].info); err == nil {
		t.Fatal("a folder member that became a link was sent")
	}
	// receiving: a link inside the send's folder, where a folder should be, is refused
	b := model.ShareBody{Kind: "file", Folder: "F", Rel: "ok.txt", Batch: "00000000000000f9", Count: 3}
	d, err := f.srv.destFor(b, "ok.txt", "phone1")
	if err != nil {
		t.Fatal(err)
	}
	d.root.Close()
	os.Symlink(outside, filepath.Join(d.dir, "trap"))
	b.Rel = "trap/x.txt"
	if d, err := f.srv.destFor(b, "x.txt", "phone1"); err == nil {
		d.root.Close()
		t.Fatal("wrote through a link")
	}
}

// ---- 43.4 offline queue ------------------------------------------------------------------------------------

// Sending to an offline device queues it by path; the queue survives a restart, goes out when the device is back,
// and can be cancelled. The dashboard's queued uploads are kept past their 24 h while they wait.
func TestOfflineQueue(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	files := t.TempDir()
	f := newFeat(t, func(o *Options) { o.FilesDir = files })
	p := filepath.Join(t.TempDir(), "slides.pdf")
	os.WriteFile(p, []byte("pdf"), 0o600)
	f.srv.reg.AddReport(model.Report{ID: "phone1", Name: "Pixel", Kind: "phone"})
	f.regAge = time.Hour // its last report is an hour old: offline
	tg, n, queued, err := f.srv.SendPaths("phone1", []string{p})
	if err != nil || n != 1 || !queued || tg.ID != "phone1" {
		t.Fatalf("send to offline: %d %v %v", n, queued, err)
	}
	if m, _ := f.srv.inbox.take("phone1", f.now); len(m) != 0 {
		t.Fatal("sent to an offline phone")
	}
	if ents, _ := os.ReadDir(files); slices.ContainsFunc(ents, func(e os.DirEntry) bool { return strings.HasSuffix(e.Name(), ".ref") }) {
		t.Fatal("referenced before it goes (the file may still change)")
	}
	// a restart: the queue is read back
	g := newFeat(t, func(o *Options) { o.FilesDir = files })
	g.srv.reg.AddReport(model.Report{ID: "phone1", Name: "Pixel", Kind: "phone"})
	g.regAge = time.Hour
	w := as(localPeer, g.srv.getTransfers, "GET", "/api/transfers", "", nil)
	var tr struct {
		Queue []queueView `json:"queue"`
	}
	if json.Unmarshal(w.Body.Bytes(), &tr) != nil || len(tr.Queue) != 1 || tr.Queue[0].ToName != "Pixel" || tr.Queue[0].Name != "slides.pdf" {
		t.Fatalf("queue after restart: %s", w.Body)
	}
	// the phone is back: it goes
	g.regAge = 0
	g.srv.runQueue()
	g.srv.bg.Wait()
	m, _ := g.srv.inbox.take("phone1", g.now)
	var b model.ShareBody
	if len(m) != 1 || json.Unmarshal(m[0].Body, &b) != nil || b.Name != "slides.pdf" || b.Size != 3 {
		t.Fatalf("after coming back: %+v", m)
	}
	if len(g.srv.queuePinned()) != 0 || len(g.srv.queue().items) != 0 {
		t.Fatal("still queued")
	}

	// the dashboard's upload to an offline phone: queued by id, kept while queued, cancel removes both
	up := as(localPeer, g.srv.uploadFile, "POST", "/api/files", "hello", map[string]string{nameHeader: "hi.txt"})
	var fi model.FileInfo
	json.Unmarshal(up.Body.Bytes(), &fi)
	g.regAge = time.Hour // the phone is gone again
	w = as(localPeer, g.srv.postTransferSend, "POST", "/api/transfers/send", `{"to":"phone1","files":[{"fileId":"`+fi.FileID+`"}]}`, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"queued":true`) {
		t.Fatalf("dashboard send to offline: %d %s", w.Code, w.Body)
	}
	g.now = g.now.Add(25 * time.Hour)
	g.srv.cleanFiles()
	if _, _, ok := g.srv.findFile(fi.FileID); !ok {
		t.Fatal("a queued upload expired")
	}
	id := g.srv.queue().items[0].ID
	if w := asBody(localPeer, g.srv.deleteTransfer, "DELETE", "/api/transfers/"+id, nil, id); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	if _, _, ok := g.srv.findFile(fi.FileID); ok || len(g.srv.queue().items) != 0 {
		t.Fatal("cancel left the upload or the item")
	}
}
