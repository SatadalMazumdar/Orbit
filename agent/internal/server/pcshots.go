// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// PC screenshots (PROTOCOL 31.1, 31.3, 31.4): screenshots taken on this PC go to the paired phones and PCs chosen
// (new files in the system's screenshots folder; on Windows also the Snipping Tool's clipboard image), each once per
// target (pixel dedupe, 10 min): to a phone as a pc_shot message whose bytes are staged like a shared file, to a PC
// as POST /api/shots/in on it (at most 4 PCs at a time, one screenshot at a time per PC, a failing one holds up
// nothing else). The latest screenshot received here (from a phone or a PC, or grabbed from another PC) is one
// click away: GET /api/phone/screenshots/latest and …/open.

const (
	pcShotMax      = 25 << 20
	pcShotAge      = 60 * time.Second
	pcShotDedupe   = 10 * time.Minute
	pcShotClipWait = 500 * time.Millisecond
	maxShotListing = 4096 // files looked at per listing (a Desktop full of files)
	shotFanout     = 4    // PCs sent to at the same time
	shotQueue      = 4    // screenshots waiting per PC (more are dropped: it is far behind)
	shotPostLimit  = consentWait + 5*time.Minute
)

// Injectable for tests.
var (
	pcShotPoll     = time.Second
	pcShotDirs     = platform.ScreenshotDirs
	pcShotIsSystem = platform.IsSystemScreenshot
	pcShotClipRead = platform.ClipboardShot
	shotShow       = platform.ShowInFolder
	shotPin        = platform.PinFolder
	pinOS          = runtime.GOOS == "windows" // Explorer's Quick Access (macOS: the menu bar item instead)
	shotPostTo     = (*Server).postShotTo
)

type latestShot struct {
	path, from string
	at         time.Time
}

// shotTarget is how sending to one target went: Status "Off on <device>" (it refused: receiving is off there),
// Error the last failure ("" after a success).
type shotTarget struct {
	Status, Error string
}

type pcShotState struct {
	mu      sync.Mutex
	stop    context.CancelFunc // the folder watchers; nil = off
	lastSeq uint32             // the clipboard sequence number last looked at
	targets map[string]shotTarget
	queued  map[string]int         // screenshots waiting or in flight per PC
	sendMu  map[string]*sync.Mutex // one screenshot at a time per PC
	sendSem chan struct{}          // shotFanout PCs at a time
	latest  *latestShot
	pinMu   sync.Mutex
	dedupe  shotDedupe
	clip    debounce
	grabs   auth.Limiter // POST /api/screen/shot per device (screengrab.go)
}

var pcShotsOf sync.Map // *Server → *pcShotState

func (s *Server) pcs() *pcShotState {
	v, _ := pcShotsOf.LoadOrStore(s, &pcShotState{grabs: auth.Limiter{Window: time.Minute}, targets: map[string]shotTarget{},
		queued: map[string]int{}, sendMu: map[string]*sync.Mutex{}, sendSem: make(chan struct{}, shotFanout)})
	return v.(*pcShotState)
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/pc/screenshots", s.localOnly(s.getPCShots))
		s.mux.Handle("PUT /api/pc/screenshots", s.localOnly(s.putPCShots))
		s.mux.Handle("GET /api/phone/screenshots/latest", s.localOnly(s.getLatestShot))
		s.mux.Handle("POST /api/phone/screenshots/latest/open", s.localOnly(s.openLatestShot))
		if !s.opt.Demo {
			s.cfg.Watch(func(old, new config.Config) {
				if pcShotsOn(old) != pcShotsOn(new) || !slices.Equal(pcShotTargetIDs(old), pcShotTargetIDs(new)) {
					s.syncPCShots()
					s.syncClipWatch()
				}
			})
			s.syncPCShots()
		}
	})
}

// shotTargetKind: screenshots go to paired phones (and tablets) and paired PCs.
func shotTargetKind(d config.Device) bool { return isPhoneKind(d.Kind) || d.Agent() }

// pcShotTargets are the paired devices screenshots go to, in the configured order (unpaired ones left out).
func pcShotTargets(c config.Config) []config.Device {
	var out []config.Device
	for _, id := range c.PCShots.Targets {
		if d, ok := c.Device(id); ok && shotTargetKind(d) {
			out = append(out, d)
		}
	}
	return out
}

func pcShotTargetIDs(c config.Config) []string {
	ids := []string{}
	for _, d := range pcShotTargets(c) {
		ids = append(ids, d.ID)
	}
	return ids
}

// pcShotsOn: the setting is on and at least one of its targets is still paired.
func pcShotsOn(c config.Config) bool { return c.PCShots.On && len(pcShotTargets(c)) > 0 }

// pcShotsClip: the clipboard listener also looks for Snipping Tool images (Windows, setting on, a target paired).
func pcShotsClip(c config.Config) bool { return runtime.GOOS == "windows" && pcShotsOn(c) }

// syncPCShots runs the folder watchers while the setting is on and a target is paired.
func (s *Server) syncPCShots() {
	cfg := s.cfg.Get()
	want := pcShotsOn(cfg) && !s.opt.Demo
	st := s.pcs()
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case want && st.stop == nil:
		ctx, cancel := context.WithCancel(context.Background())
		st.stop = cancel
		for _, dir := range pcShotDirs() {
			go s.runShotWatch(ctx, dir)
		}
		logf("pc screenshots: watching")
	case !want && st.stop != nil:
		st.stop()
		st.stop = nil
		logf("pc screenshots: stopped")
	}
}

// listShots lists the regular image files in dir (links, folders and anything over the size cap left out).
func listShots(dir string) []shotEntry {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	des, _ := f.ReadDir(maxShotListing)
	out := make([]shotEntry, 0, len(des))
	for _, e := range des {
		if !e.Type().IsRegular() || !shotExt(e.Name()) {
			continue
		}
		fi, err := e.Info() // Lstat: never follows a link
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > pcShotMax {
			continue
		}
		out = append(out, shotEntry{Name: e.Name(), Size: fi.Size(), Mod: fi.ModTime()})
	}
	return out
}

func (s *Server) runShotWatch(ctx context.Context, dir string) {
	t := time.NewTicker(pcShotPoll)
	defer t.Stop()
	var sc shotScan
	for {
		for _, name := range sc.step(listShots(dir), time.Now(), pcShotAge) {
			if path := filepath.Join(dir, name); pcShotIsSystem(path) {
				s.sendShotFile(path)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// readImageFile reads a regular file (not a link) of at most max bytes.
func readImageFile(path string, max int64) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if fi.Size() > max {
		return nil, errors.New("too large")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err == nil && int64(len(b)) > max {
		err = errors.New("too large")
	}
	return b, err
}

// sendShotFile sends a new screenshot file (PNG or JPEG by its bytes) to the targets.
func (s *Server) sendShotFile(path string) {
	data, err := readImageFile(path, pcShotMax)
	if err != nil {
		logf("pc screenshots: skipped one (%v)", err)
		return
	}
	ext := sniffImage(data)
	var img image.Image
	switch ext {
	case "png":
		img, err = decodeBounded(data, png.DecodeConfig, png.Decode)
	case "jpg":
		img, err = decodeBounded(data, jpeg.DecodeConfig, jpeg.Decode)
	default:
		return
	}
	key := byteKey(data)
	if err == nil {
		key = pixelKey(img)
	}
	s.deliverPCShot(filepath.Base(path), data, ext, key)
}

// decodeBounded decodes an image only when it is within the clipboard's pixel limit.
func decodeBounded(b []byte, cfg func(io.Reader) (image.Config, error), dec func(io.Reader) (image.Image, error)) (image.Image, error) {
	c, err := cfg(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width*c.Height > platform.MaxClipboardPixels {
		return nil, errors.New("image too large")
	}
	return dec(bytes.NewReader(b))
}

// pcShotClipChanged: the clipboard changed; a Snipping Tool image is looked for 500 ms after the last change.
func (s *Server) pcShotClipChanged() {
	if !pcShotsClip(s.cfg.Get()) || s.opt.Demo {
		return
	}
	s.pcs().clip.trigger(s.opt.After, pcShotClipWait, s.pcShotFromClip)
}

func (s *Server) pcShotFromClip() {
	if !pcShotsClip(s.cfg.Get()) {
		return
	}
	img, seq, err := pcShotClipRead()
	if err != nil {
		if !errors.Is(err, platform.ErrUnsupported) {
			logf("pc screenshots: clipboard: %v", err)
		}
		return
	}
	st := s.pcs()
	st.mu.Lock()
	same := seq != 0 && seq == st.lastSeq
	st.lastSeq = seq
	st.mu.Unlock()
	if img == nil || same {
		return
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil || b.Len() > pcShotMax {
		return
	}
	s.deliverPCShot(pcShotName(s.opt.Now()), b.Bytes(), "png", pixelKey(img))
}

// deliverPCShot sends a screenshot to every target it didn't go to in the last 10 minutes: phones get pc_shot and
// the bytes staged in this agent's uploads, PCs get POST /api/shots/in in the background.
func (s *Server) deliverPCShot(name string, data []byte, ext, key string) {
	cfg := s.cfg.Get()
	if !cfg.PCShots.On || len(data) == 0 || len(data) > pcShotMax {
		return
	}
	st := s.pcs()
	now := s.opt.Now()
	var phones, pcs []config.Device
	for _, d := range pcShotTargets(cfg) {
		if !st.dedupe.first(key+"\x00"+d.ID, now, pcShotDedupe) { // per target (PROTOCOL 31.4)
			continue
		}
		if d.Agent() {
			pcs = append(pcs, d)
		} else {
			phones = append(phones, d)
		}
	}
	mime := "image/png"
	if ext == "jpg" {
		mime = "image/jpeg"
	}
	name = cleanName(name)
	if len(phones) > 0 {
		s.shotToPhones(phones, name, data, mime)
	}
	for _, d := range pcs {
		s.queueShotToPC(d, name, data, mime)
	}
}

// shotToPhones stages the bytes once and announces them to each phone (PROTOCOL 31.1).
func (s *Server) shotToPhones(phones []config.Device, name string, data []byte, mime string) {
	cfg := s.cfg.Get()
	id, n, err := s.stageBytes(name, data)
	if err != nil {
		logf("pc screenshots: couldn't stage one: %v", err)
		for _, d := range phones {
			s.noteShotResult(d, 0, "Couldn't keep the screenshot for "+cleanLabel(d.Name, 32)+": "+err.Error())
		}
		return
	}
	sum := sha256.Sum256(data)
	// The announcement first, then the file as a share: the phone pairs them by sender, name and size and checks the
	// SHA-256 (PROTOCOL 31.1).
	body := model.PCShotBody{Name: name, Size: n, SHA256: hex.EncodeToString(sum[:]), Mime: mime, FileID: id, Via: cfg.ID}
	for _, d := range phones {
		s.allowFetch(id, "", d.ID) // only these phones may fetch it (PROTOCOL 43.2)
	}
	for _, d := range phones {
		s.send(withOrigin(s.newMsg(model.MsgPCShot, d.ID, body), model.OriginLocal))
		s.send(withOrigin(s.newMsg(model.MsgShare, d.ID, model.ShareBody{Kind: "file", Name: name, Size: n, FileID: id, Via: cfg.ID}), model.OriginLocal))
	}
	logf("pc screenshots: one sent to %d phone(s) (%d bytes)", len(phones), n)
}

// queueShotToPC posts the screenshot to a paired PC in the background: one at a time per PC, shotFanout PCs at a
// time, at most shotQueue waiting per PC.
func (s *Server) queueShotToPC(d config.Device, name string, data []byte, mime string) {
	st := s.pcs()
	st.mu.Lock()
	if st.queued[d.ID] >= shotQueue {
		st.mu.Unlock()
		logf("pc screenshots: %s is behind; one skipped", d.ID)
		return
	}
	st.queued[d.ID]++
	lk := st.sendMu[d.ID]
	if lk == nil {
		lk = &sync.Mutex{}
		st.sendMu[d.ID] = lk
	}
	st.mu.Unlock()
	done := func() {
		st.mu.Lock()
		if st.queued[d.ID]--; st.queued[d.ID] <= 0 {
			delete(st.queued, d.ID)
		}
		st.mu.Unlock()
	}
	if !s.goBG(func() {
		defer done()
		lk.Lock()
		defer lk.Unlock()
		st.sendSem <- struct{}{}
		defer func() { <-st.sendSem }()
		if !pcShotsOn(s.cfg.Get()) || !slices.Contains(pcShotTargetIDs(s.cfg.Get()), d.ID) {
			return // turned off or unpaired while waiting
		}
		ctx, cancel := context.WithTimeout(context.Background(), shotPostLimit)
		defer cancel()
		code, msg := shotPostTo(s, ctx, d, name, data, mime)
		s.noteShotResult(d, code, msg)
	}) {
		done()
	}
}

// postShotTo posts one screenshot to a paired PC's POST /api/shots/in as this PC (its pairing token) → the HTTP
// status (0: not reached) and, unless 200, what went wrong.
func (s *Server) postShotTo(ctx context.Context, d config.Device, name string, data []byte, mime string) (int, string) {
	label := cleanLabel(d.Name, 32)
	dev, found := s.reg.Device(d.ID)
	if !found || !dev.Agent || dev.Host == "" {
		return 0, "Couldn't reach " + label
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort(dev.Host, strconv.Itoa(cmp.Or(dev.Port, model.DefaultPort))), Path: "/api/shots/in"}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(data))
	if err != nil {
		return 0, "Couldn't reach " + label
	}
	req.Header.Set("Content-Type", mime)
	req.Header.Set(nameHeader, url.QueryEscape(name))
	req.Header.Set("X-Orbit-From-Kind", "pc")
	resp, err := s.opt.Client.Do(req) // the agent transport adds our token; the other PC names us from it
	if err != nil {
		return 0, "Couldn't reach " + label
	}
	defer resp.Body.Close()
	var e struct {
		Error string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&e)
	switch resp.StatusCode {
	case http.StatusOK:
		return http.StatusOK, ""
	case http.StatusUnauthorized:
		return resp.StatusCode, "this PC isn't paired with " + label + " — pair them again"
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return resp.StatusCode, label + " needs a newer Orbit for screenshots"
	}
	return resp.StatusCode, cmp.Or(cleanLabel(e.Error, 200), label+" refused the screenshot")
}

// noteShotResult records how sending to a target went: 200 clears its status and error, 409 is "Off on <device>"
// (the island says so once, not per screenshot), anything else is its last error.
func (s *Server) noteShotResult(d config.Device, code int, msg string) {
	label := cleanLabel(d.Name, 40)
	st := s.pcs()
	st.mu.Lock()
	t := st.targets[d.ID]
	before := t.Status
	switch code {
	case http.StatusOK:
		t = shotTarget{}
	case http.StatusConflict:
		t = shotTarget{Status: "Off on " + label}
	default:
		t.Error = msg
	}
	if t == (shotTarget{}) {
		delete(st.targets, d.ID)
	} else {
		st.targets[d.ID] = t
	}
	st.mu.Unlock()
	switch {
	case code == http.StatusConflict && before != t.Status:
		logf("pc screenshots: %s has them off", d.ID)
		s.shotOffCard(d)
	case code != http.StatusOK && code != http.StatusConflict:
		logf("pc screenshots: to %s: %s", d.ID, msg)
	}
}

// shotOffCard: an island card, once, that a target has receiving screenshots off.
func (s *Server) shotOffCard(d config.Device) {
	icon, text := "phone", "Turn on “Receive PC screenshots” in Orbit on the phone"
	if d.Agent() {
		icon, text = "monitor", "Turn on “Screenshots from phones” in Orbit's settings on "+cleanLabel(d.Name, 32)
	}
	s.ShowCard(platform.IslandCard{ID: "pcshot:off:" + d.ID, Kind: "info", Icon: icon, Title: "Screenshots are off on " + cleanLabel(d.Name, 32),
		Text: text, Until: time.Now().Add(shotCardTTL)}, nil)
}

// stageBytes stores data in this agent's uploads as POST /api/files would (files/<id>-<name>, 2 h, the total quota
// of 19.6 without a per-device limit: the user at this PC) → the file id and size.
func (s *Server) stageBytes(name string, data []byte) (string, int64, error) {
	dir := s.filesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, err
	}
	res, aerr := s.quota().reserve("", false, dir, int64(len(data)), s.opt.Now())
	if aerr != nil {
		return "", 0, errors.New(aerr.msg)
	}
	if int64(len(data)) > res.limit {
		res.settle(0)
		return "", 0, errors.New("over quota")
	}
	id := config.RandomHex(8)
	tmp := filepath.Join(dir, "."+id+".part")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		res.settle(0)
		return "", 0, err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, id+"-"+cleanName(name)))
	}
	if err != nil {
		res.settle(0)
		os.Remove(tmp)
		return "", 0, err
	}
	res.settle(int64(len(data)))
	return id, int64(len(data)), nil
}

// ---- settings (local) ----

type pcShotDevJSON struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`   // phone | pc
	Status string `json:"status"` // "" or "Off on <device>" (it refused one)
	Error  string `json:"error"`  // "" or the last failure sending to it
}

type pcShotsView struct {
	On        bool            `json:"on"`
	Targets   []string        `json:"targets"`   // paired device ids, in order
	Devices   []pcShotDevJSON `json:"devices"`   // paired phones and PCs to pick from
	Clipboard bool            `json:"clipboard"` // Snipping Tool clips are sent too (Windows)
	Folders   []string        `json:"folders"`   // where new screenshots are looked for
}

func (s *Server) pcShotsView(c config.Config) pcShotsView {
	v := pcShotsView{On: pcShotsOn(c), Targets: pcShotTargetIDs(c), Devices: []pcShotDevJSON{}, Clipboard: runtime.GOOS == "windows",
		Folders: []string{}}
	st := s.pcs()
	st.mu.Lock()
	for _, d := range c.Devices {
		if !shotTargetKind(d) {
			continue
		}
		kind := "phone"
		if d.Agent() {
			kind = "pc"
		}
		t := st.targets[d.ID]
		v.Devices = append(v.Devices, pcShotDevJSON{ID: d.ID, Name: d.Name, Kind: kind, Status: t.Status, Error: t.Error})
	}
	st.mu.Unlock()
	if !s.opt.Demo {
		v.Folders = append(v.Folders, pcShotDirs()...)
	}
	return v
}

// getPCShots: GET /api/pc/screenshots (local).
func (s *Server) getPCShots(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.pcShotsView(s.cfg.Get()))
}

// putPCShots: PUT /api/pc/screenshots {"on"?, "targets"?} (local). Every target must be a paired phone or PC (at
// most 8, duplicates dropped); on needs one; targets [] alone turns it off. Saving clears every target's status.
func (s *Server) putPCShots(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On      *bool     `json:"on"`
		Targets *[]string `json:"targets"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Targets != nil && len(*in.Targets) > 4*config.MaxShotTargets {
		writeErr(w, http.StatusBadRequest, errManyShotTargets.Error())
		return
	}
	c, err := s.cfg.Update(func(c *config.Config) error {
		pc := config.PCShots{On: c.PCShots.On, Targets: pcShotTargetIDs(*c)} // unpaired targets go; "phone" was migrated
		if in.Targets != nil {
			ids := []string{}
			for _, id := range *in.Targets {
				if id = strings.TrimSpace(id); id == "" || slices.Contains(ids, id) {
					continue
				}
				if d, ok := c.Device(id); !ok || !shotTargetKind(d) {
					return errBadShotTarget
				}
				ids = append(ids, id)
			}
			if len(ids) > config.MaxShotTargets {
				return errManyShotTargets
			}
			pc.Targets = ids
			if len(ids) == 0 && in.On == nil {
				pc.On = false
			}
		}
		if in.On != nil {
			pc.On = *in.On
		}
		if pc.On && len(pc.Targets) == 0 {
			return errNoShotTarget
		}
		if len(pc.Targets) == 0 {
			pc.Targets = nil
		}
		c.PCShots = pc
		return nil
	})
	switch {
	case errors.Is(err, errBadShotTarget), errors.Is(err, errNoShotTarget), errors.Is(err, errManyShotTargets):
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "couldn't save config: "+err.Error())
		return
	}
	st := s.pcs()
	st.mu.Lock()
	clear(st.targets)
	st.mu.Unlock()
	writeJSON(w, http.StatusOK, s.pcShotsView(c))
}

var (
	errBadShotTarget   = errors.New("that device isn't a phone or PC paired with this PC")
	errNoShotTarget    = errors.New("pick a device first")
	errManyShotTargets = errors.New("screenshots go to at most 8 devices")
)

// onPCShotMsg: a pc_shot back from a phone screenshots go to, {"sha256","name","status":409,"error"} = "Receive PC
// screenshots" is off there: the settings say "Off on <phone>", and the island says so once (not per screenshot).
func (s *Server) onPCShotMsg(m model.Msg) {
	cfg := s.cfg.Get()
	if m.To != cfg.ID {
		return
	}
	i := slices.IndexFunc(pcShotTargets(cfg), func(d config.Device) bool { return d.ID == m.From })
	if i < 0 {
		return
	}
	phone := pcShotTargets(cfg)[i]
	if !isPhoneKind(phone.Kind) {
		return // a PC answers POST /api/shots/in directly
	}
	var b struct {
		Status int `json:"status"`
	}
	if json.Unmarshal(m.Body, &b) != nil || b.Status != http.StatusConflict {
		return
	}
	s.noteShotResult(phone, http.StatusConflict, "")
}

// ---- latest received screenshot (local) ----

// noteLatestShot remembers a screenshot just saved into the folder (from a phone, or grabbed from a PC).
func (s *Server) noteLatestShot(path, from string) {
	st := s.pcs()
	st.mu.Lock()
	st.latest = &latestShot{path: path, from: from, at: s.opt.Now()}
	st.mu.Unlock()
}

// inFolder reports whether path is a regular file (not a link) directly inside dir.
func inFolder(dir, path string) bool {
	if dir == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	if err != nil || rel == "." || rel == ".." || strings.ContainsAny(rel, `/\`) || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
		return false
	}
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular()
}

// latestShotNow is the newest screenshot in the folder: the one remembered if it is still there, else the newest
// image file in it (from "").
func (s *Server) latestShotNow() (latestShot, bool) {
	dir := s.shotFolder(s.cfg.Get().Screenshots)
	st := s.pcs()
	st.mu.Lock()
	l := st.latest
	st.mu.Unlock()
	if l != nil && inFolder(dir, l.path) {
		return *l, true
	}
	var best shotEntry
	for _, f := range listShots(dir) {
		if strings.HasPrefix(f.Name, ".") || !inFolder(dir, filepath.Join(dir, f.Name)) {
			continue
		}
		if best.Name == "" || f.Mod.After(best.Mod) {
			best = f
		}
	}
	if best.Name == "" {
		return latestShot{}, false
	}
	return latestShot{path: filepath.Join(dir, best.Name), at: best.Mod}, true
}

// getLatestShot: GET /api/phone/screenshots/latest (local) → {"name","path","from","at"} or 404.
func (s *Server) getLatestShot(w http.ResponseWriter, r *http.Request) {
	l, found := s.latestShotNow()
	if !found {
		writeErr(w, http.StatusNotFound, "no screenshots yet")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": filepath.Base(l.path), "path": l.path, "from": l.from, "at": l.at.UTC()})
}

// openLatestShot: POST /api/phone/screenshots/latest/open (local) opens it in the default viewer.
func (s *Server) openLatestShot(w http.ResponseWriter, r *http.Request) {
	l, found := s.latestShotNow()
	if !found {
		writeErr(w, http.StatusNotFound, "no screenshots yet")
		return
	}
	if !s.opt.Demo {
		if err := shotOpen(l.path); err != nil {
			writeErr(w, http.StatusInternalServerError, "couldn't open it")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": filepath.Base(l.path)})
}

// OpenShotsFolder opens the received-screenshots folder (the macOS menu bar's "Open phone screenshots").
func (s *Server) OpenShotsFolder() error {
	dir := s.shotFolder(s.cfg.Get().Screenshots)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return shotOpen(dir)
}

// ---- Quick Access pin (Windows, PROTOCOL 31.3) ----

// syncShotPin pins the screenshots folder once a screenshot was saved there (saved = that folder) and unpins
// what Orbit pinned when saving is turned off or the folder changed (saved = ""). It runs in the background.
func (s *Server) syncShotPin(saved string) {
	if !pinOS || s.opt.Demo {
		return
	}
	s.goBG(func() {
		st := s.pcs()
		st.pinMu.Lock()
		defer st.pinMu.Unlock()
		sc := s.cfg.Get().Screenshots
		want := ""
		if !sc.Off && !sc.NoSave {
			want = s.shotFolder(sc)
		}
		pinned := sc.Pinned
		if pinned != "" && !strings.EqualFold(filepath.Clean(pinned), filepath.Clean(want)) {
			if err := shotPin(pinned, false); err != nil {
				logf("screenshots: unpin: %v", err)
			}
			pinned = ""
		}
		if pinned == "" && want != "" && saved != "" && strings.EqualFold(filepath.Clean(saved), filepath.Clean(want)) {
			if err := shotPin(want, true); err != nil {
				logf("screenshots: pin: %v", err)
			} else {
				pinned = want
			}
		}
		if pinned != sc.Pinned {
			s.cfg.Update(func(c *config.Config) error { c.Screenshots.Pinned = pinned; return nil })
		}
	})
}
