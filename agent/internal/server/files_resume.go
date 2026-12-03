// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
)

// Better file transfers (PROTOCOL 43), the sending side:
//
//   - Every file this agent hands out has a SHA-256: computed while an upload arrives (".<fileId>.sha256" beside
//     it), or on first request for a file sent by reference (GET /api/files/{fileId}/sha256).
//   - A file this PC sends from its own disk (Explorer's "Send to", `Orbit send`, the island, the offline queue) is
//     not copied: "<fileId>.ref" names the original, and GET /api/files/{fileId} serves it while its size and time
//     are what they were (else 410: the file changed).
//   - Resumable uploads: POST /api/uploads opens one, PUT /api/uploads/{id}?offset=N appends from byte N (what a
//     dropped connection already delivered is kept, in "up/<id>.part"), POST /api/uploads/{id}/done checks the
//     SHA-256 and turns it into a normal upload ("<fileId>-<name>"). GET /api/files/{fileId} answers Range requests,
//     so receivers resume too (incoming.go).

const (
	maxUploadSessions = 16 // open resumable uploads of one device
	upDirName         = "up"
)

// ---- SHA-256 beside uploads -------------------------------------------------------------------------------

func (s *Server) shaPath(id string) string { return filepath.Join(s.filesDir(), "."+id+".sha256") }

func (s *Server) writeSHA(id, sum string) {
	if validSHA(sum) {
		os.WriteFile(s.shaPath(id), []byte(sum), 0o600)
	}
}

func (s *Server) readSHA(id string) string {
	b, err := os.ReadFile(s.shaPath(id))
	if err != nil || !validSHA(string(b)) {
		return ""
	}
	return string(b)
}

// validSHA: 64 lowercase hex digits.
func validSHA(sum string) bool {
	if len(sum) != 64 {
		return false
	}
	for _, c := range sum {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// hashFile is the SHA-256 of the first n bytes of path (n < 0: all of it).
func hashFile(path string, n int64) (hash.Hash, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	var src io.Reader = f
	if n >= 0 {
		src = io.LimitReader(f, n)
	}
	got, err := io.Copy(h, src)
	if err == nil && n >= 0 && got != n {
		err = io.ErrUnexpectedEOF
	}
	return h, err
}

// ---- files sent by reference ------------------------------------------------------------------------------

// fileRef is "<fileId>.ref": a file on this PC announced without a copy.
type fileRef struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Mod    int64  `json:"mod"` // modification time, Unix ns
	SHA256 string `json:"sha256,omitempty"`
	FileID string `json:"fid,omitempty"` // the file's identity (device+inode, volume+file index; fileid_*.go)
}

func (s *Server) refPath(id string) string { return filepath.Join(s.filesDir(), id+".ref") }

func (s *Server) readRef(id string) (fileRef, bool) {
	var r fileRef
	if !validFileID(id) {
		return r, false
	}
	b, err := os.ReadFile(s.refPath(id))
	if err != nil || json.Unmarshal(b, &r) != nil || !filepath.IsAbs(r.Path) {
		return r, false
	}
	return r, true
}

// errChanged: a file sent by reference was changed or removed after it was sent.
var errChanged = errors.New("the file changed or was removed on the sending PC")

// refFile announces the regular file at path (absolute) by reference: no copy, nothing counted against a quota.
// walked is what a folder walk saw at path (nil for a file the user picked): a folder's member must still be that
// very file and never a link (a link the user picked by itself is followed). The file's size, time and identity
// are recorded; GET checks them again (openShared).
func (s *Server) refFile(path, name string, walked fs.FileInfo) (model.ShareBody, error) {
	lst, err := os.Lstat(path)
	if err != nil {
		return model.ShareBody{}, errors.New("can't be read")
	}
	if walked != nil && (lst.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !os.SameFile(lst, walked)) {
		return model.ShareBody{}, errors.New("is a link, or changed while being sent")
	}
	f, err := os.Open(path)
	if err != nil {
		return model.ShareBody{}, errors.New("can't be read")
	}
	defer f.Close()
	st, err := f.Stat()
	switch {
	case err != nil:
		return model.ShareBody{}, errors.New("can't be read")
	case st.IsDir():
		return model.ShareBody{}, errors.New("is a folder")
	case !st.Mode().IsRegular():
		return model.ShareBody{}, errors.New("not a file")
	case walked != nil && !os.SameFile(st, lst): // swapped for a link between the check and the open
		return model.ShareBody{}, errors.New("is a link, or changed while being sent")
	case st.Size() > maxFile:
		return model.ShareBody{}, errors.New("larger than 8 GB")
	}
	if err := os.MkdirAll(s.filesDir(), 0o700); err != nil {
		return model.ShareBody{}, err
	}
	id := config.RandomHex(8)
	name = cleanName(name)
	b, _ := json.Marshal(fileRef{Path: path, Name: name, Size: st.Size(), Mod: st.ModTime().UnixNano(), FileID: fileIdentity(f)})
	if err := os.WriteFile(s.refPath(id), b, 0o600); err != nil {
		return model.ShareBody{}, err
	}
	return model.ShareBody{Kind: "file", Name: name, Size: st.Size(), FileID: id, Via: s.cfg.ID()}, nil
}

// sharedFile is an upload or a file sent by reference, opened for reading.
type sharedFile struct {
	f    *os.File
	name string
	size int64
	mod  time.Time
	sha  string
	ref  bool
}

// openShared opens the file this agent hands out as id. A reference whose file changed is errChanged.
func (s *Server) openShared(id string) (*sharedFile, error) {
	if p, name, ok := s.findFile(id); ok {
		f, err := os.Open(p)
		if err != nil {
			return nil, os.ErrNotExist
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, err
		}
		return &sharedFile{f: f, name: name, size: st.Size(), mod: st.ModTime(), sha: s.readSHA(id)}, nil
	}
	ref, ok := s.readRef(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	f, err := os.Open(ref.Path)
	if err != nil {
		return nil, errChanged
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != ref.Size || st.ModTime().UnixNano() != ref.Mod ||
		ref.FileID != "" && fileIdentity(f) != ref.FileID {
		f.Close()
		return nil, errChanged
	}
	return &sharedFile{f: f, name: ref.Name, size: ref.Size, mod: st.ModTime(), sha: ref.SHA256, ref: true}, nil
}

// ---- who may fetch a file ------------------------------------------------------------------------------

// fileACL is ".<fileId>.acl": who a file was shared with. Owner = the device that uploaded it ("" = the user at this
// PC); To = the devices it was sent to ("*" = all). GET /api/files/{id} and /sha256 hand it only to them (and the
// user here). A file with no recipients recorded yet (an upload from an app older than 4.9 that never named one)
// stays open to devices with the files permission, as before.
type fileACL struct {
	Owner string   `json:"owner,omitempty"`
	To    []string `json:"to,omitempty"`
}

func (s *Server) aclPath(id string) string { return filepath.Join(s.filesDir(), "."+id+".acl") }

var aclMu sync.Mutex

func (s *Server) readACL(id string) (fileACL, bool) {
	var a fileACL
	b, err := os.ReadFile(s.aclPath(id))
	if err != nil || json.Unmarshal(b, &a) != nil {
		return a, false
	}
	return a, true
}

// allowFetch records owner (when the file has none yet) and adds devices to who may fetch file id.
func (s *Server) allowFetch(id, owner string, devs ...string) {
	if !validFileID(id) {
		return
	}
	aclMu.Lock()
	defer aclMu.Unlock()
	a, _ := s.readACL(id)
	if a.Owner == "" {
		a.Owner = owner
	}
	for _, d := range devs {
		if validID(d) && !slices.Contains(a.To, d) && len(a.To) < 64 {
			a.To = append(a.To, d)
		}
	}
	b, _ := json.Marshal(a)
	os.WriteFile(s.aclPath(id), b, 0o600)
}

// uploadTargets is the device an upload names as its recipient, if it is a valid id.
func uploadTargets(to string) []string {
	if to == model.MsgToAll || validID(to) && len(to) <= 64 {
		return []string{to}
	}
	return nil
}

// noteShare: a share Msg naming a file here, sent by the device that uploaded it, adds its target to who may fetch.
func (s *Server) noteShare(m model.Msg, b model.ShareBody) {
	if b.Kind != "file" || b.Via != s.cfg.ID() || !validFileID(b.FileID) {
		return
	}
	if a, ok := s.readACL(b.FileID); ok && a.Owner != "" && a.Owner == m.From {
		s.allowFetch(b.FileID, "", m.To)
	}
}

// fetchAllowed: the requesting device may fetch file id (PROTOCOL 43.2). A separate gate from any other check on
// the same endpoints; all of them must pass.
func (s *Server) fetchAllowed(r *http.Request, id string) bool {
	p := peerOf(r)
	if p == nil || p.Local {
		return true
	}
	a, ok := s.readACL(id)
	if !ok || len(a.To) == 0 {
		return true // nothing recorded: an upload from an app older than 4.9
	}
	return p.DeviceID == a.Owner || slices.Contains(a.To, p.DeviceID) || slices.Contains(a.To, model.MsgToAll)
}

// fileSHA: GET /api/files/{fileId}/sha256 → {"sha256"}; computed (and remembered) when not known yet.
func (s *Server) fileSHA(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("fileId")
	if !s.clipDownloadOK(id, peerID(r)) || !s.fetchAllowed(r, id) { // PROTOCOL 41, 43.2
		sharedErr(w, os.ErrNotExist)
		return
	}
	sf, err := s.openShared(id)
	if err != nil {
		sharedErr(w, err)
		return
	}
	defer sf.f.Close()
	if sf.sha == "" {
		longTransfer(w)
		h := sha256.New()
		if _, err := io.Copy(h, sf.f); err != nil {
			writeErr(w, http.StatusInternalServerError, "couldn't read the file")
			return
		}
		sf.sha = hex.EncodeToString(h.Sum(nil))
		if sf.ref {
			if ref, ok := s.readRef(id); ok {
				ref.SHA256 = sf.sha
				b, _ := json.Marshal(ref)
				os.WriteFile(s.refPath(id), b, 0o600)
			}
		} else {
			s.writeSHA(id, sf.sha)
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"sha256": sf.sha})
}

func sharedErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errChanged) {
		writeErr(w, http.StatusGone, errChanged.Error())
		return
	}
	writeErr(w, http.StatusNotFound, "unknown or expired file")
}

// ---- resumable uploads ------------------------------------------------------------------------------------

// upSession is "up/<id>.json": one resumable upload. FileID is set once it is done.
type upSession struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	Dev       string    `json:"dev"` // who opened it ("" = the user at this PC)
	PerDevice bool      `json:"perDevice"`
	Created   time.Time `json:"created"`
	FileID    string    `json:"fileId,omitempty"`
	SHA256    string    `json:"sha256,omitempty"`
	To        string    `json:"to,omitempty"` // the device it is for ("*" = all)
}

// upState: running SHA-256 of an upload's bytes so far, and one request at a time per upload.
type upState struct {
	mu   sync.Mutex
	busy map[string]bool
	hash map[string]*upHash
}

type upHash struct {
	off int64
	h   hash.Hash
}

var upStateOf sync.Map // *Server → *upState

func (s *Server) up() *upState {
	v, _ := upStateOf.LoadOrStore(s, &upState{busy: map[string]bool{}, hash: map[string]*upHash{}})
	return v.(*upState)
}

// claim marks upload id busy; false when another request has it.
func (u *upState) claim(id string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy[id] {
		return false
	}
	u.busy[id] = true
	return true
}

func (u *upState) release(id string) {
	u.mu.Lock()
	delete(u.busy, id)
	u.mu.Unlock()
}

func (u *upState) take(id string, off int64) *upHash {
	u.mu.Lock()
	defer u.mu.Unlock()
	if st := u.hash[id]; st != nil && st.off == off {
		return st
	}
	delete(u.hash, id)
	return nil
}

func (u *upState) put(id string, st *upHash) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if st == nil {
		delete(u.hash, id)
	} else {
		u.hash[id] = st
	}
}

func (s *Server) upDir() string { return filepath.Join(s.filesDir(), upDirName) }

func (s *Server) upPaths(id string) (meta, part string) {
	d := s.upDir()
	return filepath.Join(d, id+".json"), filepath.Join(d, id+".part")
}

func (s *Server) readUp(id string) (upSession, bool) {
	var u upSession
	if !validFileID(id) {
		return u, false
	}
	meta, _ := s.upPaths(id)
	b, err := os.ReadFile(meta)
	if err != nil || json.Unmarshal(b, &u) != nil {
		return u, false
	}
	return u, true
}

func (s *Server) writeUp(id string, u upSession) error {
	meta, _ := s.upPaths(id)
	b, _ := json.Marshal(u)
	return writeFileSync(meta, b)
}

// ownUp loads the upload named in the path; another device's upload is "unknown" (404).
func (s *Server) ownUp(w http.ResponseWriter, r *http.Request) (string, upSession, bool) {
	id := r.PathValue("id")
	u, ok := s.readUp(id)
	dev, perDevice := quotaKey(peerOf(r))
	if !ok || u.Dev != dev || u.PerDevice != perDevice {
		writeErr(w, http.StatusNotFound, "unknown or expired upload")
		return "", u, false
	}
	return id, u, true
}

func partSize(part string) int64 {
	st, err := os.Stat(part)
	if err != nil {
		return 0
	}
	return st.Size()
}

type upReply struct {
	UploadID string `json:"uploadId"`
	Offset   int64  `json:"offset"`
	Size     int64  `json:"size"`
	FileID   string `json:"fileId,omitempty"` // done
}

// createUpload: POST /api/uploads {name, size} → {uploadId, offset: 0, size}.
func (s *Server) createUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		To   string `json:"to"` // the device it is for ("*" = all; PROTOCOL 43.2)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	switch {
	case in.Size < 0:
		writeErr(w, http.StatusBadRequest, "the size is needed")
		return
	case in.Size > maxFile:
		writeErr(w, http.StatusRequestEntityTooLarge, "files are limited to 8 GB")
		return
	}
	if n, err := url.QueryUnescape(in.Name); err == nil {
		in.Name = n
	}
	dir := s.upDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cleanFiles()
	dev, perDevice := quotaKey(peerOf(r))
	if perDevice && s.openUploads(dev) >= maxUploadSessions {
		writeErr(w, http.StatusTooManyRequests, "this device has too many unfinished uploads here — try again later")
		return
	}
	// The whole file must fit now (free space, quotas); its bytes are counted as they arrive.
	res, aerr := s.quota().reserve(dev, perDevice, dir, in.Size, s.opt.Now())
	if aerr != nil {
		writeErr(w, aerr.code, aerr.msg)
		return
	}
	res.settle(0)
	id := config.RandomHex(8)
	u := upSession{Name: cleanName(in.Name), Size: in.Size, Dev: dev, PerDevice: perDevice, Created: s.opt.Now()}
	if len(uploadTargets(in.To)) > 0 {
		u.To = in.To
	}
	_, part := s.upPaths(id)
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		f.Close()
		err = s.writeUp(id, u)
	}
	if err != nil {
		os.Remove(part)
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, upReply{UploadID: id, Size: u.Size})
}

// openUploads counts dev's unfinished uploads.
func (s *Server) openUploads(dev string) int {
	ents, _ := os.ReadDir(s.upDir())
	n := 0
	for _, e := range ents {
		if id, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			if u, ok := s.readUp(id); ok && u.Dev == dev && u.FileID == "" {
				n++
			}
		}
	}
	return n
}

// uploadStatus: GET /api/uploads/{id} → {uploadId, offset, size[, fileId]}: where to go on after a drop.
func (s *Server) uploadStatus(w http.ResponseWriter, r *http.Request) {
	id, u, ok := s.ownUp(w, r)
	if !ok {
		return
	}
	_, part := s.upPaths(id)
	off := partSize(part)
	if u.FileID != "" {
		off = u.Size
	}
	writeJSON(w, http.StatusOK, upReply{UploadID: id, Offset: off, Size: u.Size, FileID: u.FileID})
}

// putUpload: PUT /api/uploads/{id}?offset=N, body = the file's bytes from N on (all of the rest, or a part) →
// {offset, size}. offset must be what arrived so far (409 with the right offset otherwise). Whatever arrives is kept,
// even when the connection drops half way.
func (s *Server) putUpload(w http.ResponseWriter, r *http.Request) {
	id, u, ok := s.ownUp(w, r)
	if !ok {
		return
	}
	if u.FileID != "" {
		writeJSON(w, http.StatusOK, upReply{UploadID: id, Offset: u.Size, Size: u.Size, FileID: u.FileID})
		return
	}
	st := s.up()
	if !st.claim(id) {
		writeErr(w, http.StatusConflict, "this upload is already being sent")
		return
	}
	defer st.release(id)
	done, free := s.quota().begin(u.Dev, u.PerDevice)
	if !free {
		writeErr(w, http.StatusTooManyRequests, "this device is already sending files — try again when one is done")
		return
	}
	defer done()
	_, part := s.upPaths(id)
	cur := partSize(part)
	off, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || off != cur {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "wrong offset", "uploadId": id, "offset": cur, "size": u.Size})
		return
	}
	rest := u.Size - cur
	if r.ContentLength > rest {
		writeErr(w, http.StatusRequestEntityTooLarge, "more bytes than the upload's size")
		return
	}
	want := rest
	if r.ContentLength >= 0 {
		want = r.ContentLength
	}
	res, aerr := s.quota().reserve(u.Dev, u.PerDevice, s.upDir(), want, s.opt.Now())
	if aerr != nil {
		writeErr(w, aerr.code, aerr.msg)
		return
	}
	longTransfer(w)
	hs := st.take(id, cur)
	if hs == nil { // after a restart or a broken write: hash what is on disk
		h, err := hashFile(part, cur)
		if err != nil {
			res.settle(0)
			writeErr(w, http.StatusInternalServerError, "couldn't read the partial file")
			return
		}
		hs = &upHash{off: cur, h: h}
	}
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		res.settle(0)
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	fw := &countWriter{w: f}
	n, err := limitedCopy(io.MultiWriter(fw, hs.h), &rateReader{r: r.Body, rc: http.NewResponseController(w), start: time.Now()}, want)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	res.settle(fw.n)
	if fw.n == n && n <= want {
		hs.off = cur + n
		st.put(id, hs)
	} else {
		st.put(id, nil) // the file and the hash disagree: rehash from disk next time
	}
	if err != nil {
		if errors.Is(err, errOverQuota) {
			os.Truncate(part, cur+want)
			st.put(id, nil)
			writeErr(w, http.StatusRequestEntityTooLarge, "more bytes than the upload's size")
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "upload interrupted", "uploadId": id, "offset": partSize(part), "size": u.Size})
		return
	}
	writeJSON(w, http.StatusOK, upReply{UploadID: id, Offset: cur + n, Size: u.Size})
}

// countWriter counts the bytes its file really took.
type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// finishUpload: POST /api/uploads/{id}/done {sha256?} → {fileId, name, size, sha256}. A SHA-256 that doesn't match
// throws the upload away (422: send it again). Asking again after it is done answers the same.
func (s *Server) finishUpload(w http.ResponseWriter, r *http.Request) {
	id, u, ok := s.ownUp(w, r)
	if !ok {
		return
	}
	var in struct {
		SHA256 string `json:"sha256"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	in.SHA256 = strings.ToLower(in.SHA256)
	if in.SHA256 != "" && !validSHA(in.SHA256) {
		writeErr(w, http.StatusBadRequest, "bad sha256")
		return
	}
	if u.FileID != "" {
		if in.SHA256 != "" && in.SHA256 != u.SHA256 {
			writeErr(w, http.StatusUnprocessableEntity, "the file arrived damaged — send it again")
			return
		}
		writeJSON(w, http.StatusOK, model.FileInfo{FileID: u.FileID, Name: u.Name, Size: u.Size, SHA256: u.SHA256})
		return
	}
	st := s.up()
	if !st.claim(id) {
		writeErr(w, http.StatusConflict, "this upload is still being sent")
		return
	}
	defer st.release(id)
	meta, part := s.upPaths(id)
	if cur := partSize(part); cur != u.Size {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the upload isn't complete", "uploadId": id, "offset": cur, "size": u.Size})
		return
	}
	var sum string
	if hs := st.take(id, u.Size); hs != nil {
		sum = hex.EncodeToString(hs.h.Sum(nil))
	} else {
		longTransfer(w)
		h, err := hashFile(part, u.Size)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "couldn't read the file")
			return
		}
		sum = hex.EncodeToString(h.Sum(nil))
	}
	st.put(id, nil)
	if in.SHA256 != "" && in.SHA256 != sum {
		os.Remove(part)
		os.Remove(meta)
		logf("upload %s: SHA-256 mismatch, thrown away", id)
		writeErr(w, http.StatusUnprocessableEntity, "the file arrived damaged — send it again")
		return
	}
	fileID := config.RandomHex(8)
	s.writeSHA(fileID, sum)
	if err := os.Rename(part, filepath.Join(s.filesDir(), fileID+"-"+u.Name)); err != nil {
		os.Remove(s.shaPath(fileID))
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	u.FileID, u.SHA256 = fileID, sum
	if u.PerDevice {
		s.allowFetch(fileID, u.Dev, uploadTargets(u.To)...)
	}
	s.writeUp(id, u) // kept until it expires, so a lost answer can be asked for again
	logf("file %s received (%d bytes, resumable)", fileID, u.Size)
	writeJSON(w, http.StatusOK, model.FileInfo{FileID: fileID, Name: u.Name, Size: u.Size, SHA256: sum})
}

// cancelUpload: DELETE /api/uploads/{id} throws an unfinished upload away.
func (s *Server) cancelUpload(w http.ResponseWriter, r *http.Request) {
	id, u, ok := s.ownUp(w, r)
	if !ok {
		return
	}
	st := s.up()
	if !st.claim(id) {
		writeErr(w, http.StatusConflict, "this upload is being sent")
		return
	}
	defer st.release(id)
	meta, part := s.upPaths(id)
	if u.FileID == "" {
		os.Remove(part)
	}
	os.Remove(meta)
	st.put(id, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// cleanUploads drops resumable uploads nobody wrote to for fileTTL.
func (s *Server) cleanUploads() {
	dir := s.upDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := s.opt.Now().Add(-fileTTL)
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			if strings.HasSuffix(e.Name(), ".tmp") {
				os.Remove(filepath.Join(dir, e.Name()))
			}
			continue
		}
		meta, part := s.upPaths(id)
		last := time.Time{}
		for _, p := range []string{meta, part} {
			if st, err := os.Stat(p); err == nil && st.ModTime().After(last) {
				last = st.ModTime()
			}
		}
		if last.Before(cutoff) {
			os.Remove(part)
			os.Remove(meta)
		}
	}
	// parts without a session
	for _, e := range ents {
		if id, ok := strings.CutSuffix(e.Name(), ".part"); ok {
			if meta, _ := s.upPaths(id); !fileExists(meta) {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
