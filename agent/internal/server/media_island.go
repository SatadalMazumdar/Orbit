// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"sync"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// The media island (docs/SYNC.md 2, platform/mediaisland*.go): a native pill that shows what plays on any of the
// user's devices — PCs, phones, phone-link phones and (island.thisPc) this PC. The source is the device whose media
// most recently started playing (or changed track); island.media, snoozeUntil, snoozedDevices and the menu's Hide
// decide whether it shows. It listens to the same "devices" feed as the dashboard (an internal subscriber of the
// event hub, so the feed runs while the island is on even with no dashboard open) and its buttons go through the
// dashboard's own media paths (runMedia for this PC, deviceMedia for everything else).

// The island, as variables so tests can fake it.
var (
	mediaIslandShow    = platform.ShowMediaIsland
	mediaIslandHost    = platform.SetMediaIslandHost
	mediaIslandStop    = platform.CloseMediaIsland
	islandPrefsSet     = platform.SetIslandPrefs
	islandShortcutsSet = platform.SetIslandShortcuts
	mediaChangedSet    = platform.SetMediaChanged
)

const (
	mediaIslandEvery = 2 * time.Second  // re-evaluated at least this often (snooze ends, the clock)
	mediaControlWait = 10 * time.Second // a control button's request
	// macPressTTL: a press from the Mac island waits in a phone's inbox this long, so one that snapped back (its
	// pending press ran out) can't fire later. The Windows island's and the dashboard's keep ringTTL (PROTOCOL 22.2).
	macPressTTL = 10 * time.Second
)

// islandTracker remembers, per device, when its media last started playing, so the newest play-start wins.
type islandTracker struct {
	mu     sync.Mutex
	seq    int64                  // play-starts so far
	starts map[string]int64       // device id → seq of its latest play-start or new track
	seen   map[string]model.Media // device id → its media last time
	hideAt int64                  // the menu's Hide: hidden until a play-start newer than this
}

// observe records play-starts in devs: a device whose media turned playing, or changed track while playing.
func (t *islandTracker) observe(devs []model.Device) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.starts == nil {
		t.starts, t.seen = map[string]int64{}, map[string]model.Media{}
	}
	here := make(map[string]bool, len(devs))
	for _, d := range devs {
		here[d.ID] = true
		if d.Media == nil {
			delete(t.seen, d.ID)
			continue
		}
		m := *d.Media
		m.Art = "" // not needed to compare; don't keep 32 KB per device
		old, ok := t.seen[d.ID]
		if m.State == model.MediaPlaying && (!ok || old.State != model.MediaPlaying || !old.SameTrack(&m)) {
			t.seq++
			t.starts[d.ID] = t.seq
		}
		t.seen[d.ID] = m
	}
	for id := range t.starts {
		if !here[id] {
			delete(t.starts, id)
			delete(t.seen, id)
		}
	}
}

// hide is the menu's Hide: nothing shows until the next play-start.
func (t *islandTracker) hide() {
	t.mu.Lock()
	t.hideAt = t.seq
	t.mu.Unlock()
}

// pick is what the island shows for devs under the settings isl at now (nil = nothing). Among the devices it may
// show, the playing one that started last wins; when nothing plays, the device that started last overall stays
// (paused — the island compacts and hides after a while) if it may show.
func (t *islandTracker) pick(devs []model.Device, isl config.Island, now time.Time) *platform.MediaIslandItem {
	if !isl.Media || isl.Snoozed(now) {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	allowed := func(d model.Device) bool {
		return d.Media != nil && !(d.Source == "self" && !isl.ThisPC) && !isl.HiddenFor(d.ID) && d.Source != "accessory"
	}
	var best, last *model.Device
	var bestAt, lastAt int64
	for i := range devs {
		d := &devs[i]
		at := t.starts[d.ID]
		if d.Media == nil || at == 0 {
			continue
		}
		if at > lastAt {
			last, lastAt = d, at
		}
		if d.Media.State == model.MediaPlaying && allowed(*d) && at > bestAt {
			best, bestAt = d, at
		}
	}
	if best == nil && last != nil && allowed(*last) {
		best, bestAt = last, lastAt
	}
	if best == nil || bestAt <= t.hideAt {
		return nil
	}
	m := best.Media
	name := best.Name
	if best.Source == "self" {
		name = "this PC"
	}
	return &platform.MediaIslandItem{DeviceID: best.ID, Device: name, App: m.App, Title: m.Title, Artist: m.Artist,
		Playing: m.State == model.MediaPlaying, PositionMs: m.PositionMs, DurationMs: m.DurationMs, At: m.At,
		CanPrev: m.CanPrev, CanNext: m.CanNext, Art: m.Art, Start: bestAt, Local: best.Source == "self"}
}

// islandPos converts the saved position.
func islandPos(p *config.IslandPos) *platform.IslandPos {
	if p == nil {
		return nil
	}
	return &platform.IslandPos{Monitor: p.Monitor, X: p.X, Y: p.Y}
}

// islandPrefs are the settings both islands follow (docs/SYNC.md 2a).
func islandPrefs(isl config.Island, now time.Time) platform.IslandPrefs {
	return platform.IslandPrefs{On: isl.Media && !isl.Snoozed(now), HideAfter: time.Duration(isl.HideAfter) * time.Second,
		CallHideAfter: time.Duration(isl.CallHideAfter) * time.Second, Bar: isl.Bar, Reveal: isl.Reveal, PopUp: isl.PopUp,
		Shortcuts: isl.Shortcuts, Opening: isl.Opening, Side: isl.Side, Width: isl.Width, InShare: isl.InShare,
		Mini: isl.TimerPillOn(), Layout: isl.LayoutName(), Batteries: isl.BatteryRingPlace() == config.RingIsland, FloatSc: isl.FloatShortcutsOn()}
}

// setIslandPrefs stores the settings the island itself changed (On is not one of them: Turn off is Off).
func (s *Server) setIslandPrefs(p platform.IslandPrefs) {
	secs := func(d time.Duration, min int) int {
		v := int(d / time.Second)
		if !config.ValidHideAfter(v, min) {
			v = min
		}
		return v
	}
	_, err := s.cfg.Update(func(c *config.Config) error {
		c.Island.HideAfter = secs(p.HideAfter, config.MinHideAfter)
		c.Island.CallHideAfter = secs(p.CallHideAfter, config.MinCallHideAfter)
		c.Island.Bar, c.Island.Reveal, c.Island.PopUp, c.Island.Shortcuts = p.Bar, p.Reveal, p.PopUp, p.Shortcuts
		if config.ValidOpening(p.Opening) { // the Windows island never changes it, and passes it back as it came
			c.Island.Opening = p.Opening
		}
		if config.ValidSide(p.Side) { // likewise
			c.Island.Side = p.Side
		}
		if config.ValidWidth(p.Width) { // likewise
			c.Island.Width = p.Width
		}
		if config.ValidLayout(p.Layout) && p.Layout != c.Island.LayoutName() { // the Windows island's settings view
			c.Island.Layout = p.Layout
		}
		return nil
	})
	if err != nil {
		logf("media island: settings: %v", err)
	}
}

// StartMediaIsland runs the media island until stop is called (the Windows app, cmd/orbit/gui.go).
func (s *Server) StartMediaIsland() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	t := &islandTracker{}
	kick := make(chan struct{}, 1)
	poke := func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	s.cfg.Watch(func(old, new config.Config) {
		if !reflect.DeepEqual(old.Island, new.Island) || old.Name != new.Name {
			poke()
		}
	})
	mediaIslandHost(&platform.MediaIslandHost{
		Control: s.mediaIslandControl,
		Open:    func(id string) { s.Show(DeviceIntent(id)) },
		Snooze: func(until time.Time) {
			if _, err := s.cfg.SnoozeIsland(until); err != nil {
				logf("media island: snooze: %v", err)
			}
		},
		HideFor: func(id string) {
			if _, err := s.cfg.HideIslandFor(id, true); err != nil {
				logf("media island: hide for %s: %v", id, err)
			}
		},
		Hide: func() {
			t.hide()
			poke()
		},
		Settings:  s.showIslandSettings,
		Prefs:     s.setIslandPrefs,
		Shortcut:  s.RunHomeShortcut,
		Card:      s.cardClicked,
		Handoff:   s.islandHandoff,   // PROTOCOL 29.3 (phonelink.go)
		SendFiles: s.islandDropFiles, // drop to send (island_idle.go)
		Off: func() {
			if _, err := s.cfg.Update(func(c *config.Config) error { c.Island.Media = false; return nil }); err != nil {
				logf("media island: turn off: %v", err)
			}
		},
		SavePos: func(p platform.IslandPos) {
			if _, err := s.cfg.SetIslandPos(&config.IslandPos{Monitor: p.Monitor, X: p.X, Y: p.Y}); err != nil {
				logf("media island: save position: %v", err)
			}
		},
	})
	// This PC's player reported a change (the Mac: Music's or Spotify's notification): drop the cached reading and
	// wake the island at once; the device feed for everything else keeps its coalescing.
	heard := make(chan struct{}, 1)
	mediaChangedSet(func() {
		s.staleMedia()
		select {
		case heard <- struct{}{}:
		default:
		}
	})
	done := make(chan struct{})
	islandRunning.Store(true) // cards can show (PROTOCOL 25)
	go func() {
		defer close(done)
		s.runMediaIsland(ctx, t, kick, heard)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			mediaChangedSet(nil)
			cancel()
			<-done
			islandRunning.Store(false)
			mediaIslandStop()
		})
	}
}

// runMediaIsland feeds the island from the "devices" feed while island.media is on. heard is this PC's player
// reporting a change: its media is read again at once.
func (s *Server) runMediaIsland(ctx context.Context, t *islandTracker, kick, heard <-chan struct{}) {
	var sub *eventSub
	defer func() {
		if sub != nil {
			s.events.unsubscribe(sub)
		}
	}()
	tick := time.NewTicker(mediaIslandEvery)
	defer tick.Stop()
	var devs []model.Device
	for {
		cfg := s.cfg.Get()
		switch {
		case cfg.Island.Media && sub == nil:
			sub = s.events.subscribe(nil) // keeps the devices feed running (v3_devices.go) — public view
			devs = s.reg.Snapshot(false)
			t.observe(devs)
		case !cfg.Island.Media && sub != nil:
			s.events.unsubscribe(sub)
			sub, devs = nil, nil
		}
		now := s.opt.Now()
		prefs := islandPrefs(cfg.Island, now)
		prefs.Meeting = s.inMeeting(now) // the call island folds sooner during a meeting (PROTOCOL 25.1)
		islandPrefsSet(prefs)
		islandShortcutsSet(islandShortcuts(cfg.HomeShortcuts))
		all := devs
		if all == nil { // island.media off: the devices without the feed
			all = s.reg.Snapshot(false)
		}
		batts := islandBatteries(all)
		islandIdleSet(islandIdle(now, s.calEvents(now), all))                                          // what the open island says while nothing plays
		islandDevicesSet(islandDevices(s.SendTargets()))                                               // drop to send
		islandBatteriesSet(batts)                                                                      // the battery ring
		trayBatteriesSet(batts, cfg.Island.BatteryRingPlace() == config.RingTaskbar)                   // … or in the taskbar
		mediaIslandShow(s.withHandoff(t.pick(devs, cfg.Island, now), devs), islandPos(cfg.Island.Pos)) // PROTOCOL 29.3 (phonelink.go)
		var events <-chan Event
		if sub != nil {
			events = sub.ch
		}
		select {
		case <-ctx.Done():
			return
		case e := <-events:
			if de, ok := e.Data.(devicesEvent); ok && e.Type == "devices" {
				devs = de.Devices
				t.observe(devs)
			}
		case <-tick.C:
		case <-kick:
		case <-heard:
			if sub != nil {
				devs = withSelfMedia(devs, s.nowPlaying())
				t.observe(devs)
			}
		}
	}
}

// withSelfMedia is devs with this PC's media replaced by m (a copy; devs is not changed).
func withSelfMedia(devs []model.Device, m *model.Media) []model.Device {
	out := slices.Clone(devs)
	for i := range out {
		if out[i].Source == "self" {
			out[i].Media = m
		}
	}
	return out
}

// pressTTLKey carries an inbox lifetime for the media_control a request queues (phoneMedia).
type pressTTLKey struct{}

// mediaIslandControl runs an island button the way the dashboard's media buttons do: this PC's session directly,
// other PCs (relayed), phones (media_control) and phone-link phones through POST /api/devices/{id}/media as this
// PC's own session. The Mac island sends play or pause (what its ⏯ shows), the Windows island play_pause.
func (s *Server) mediaIslandControl(id, action string) error {
	if !slices.Contains([]string{model.MediaPrevious, model.MediaPlayPause, model.MediaPlay, model.MediaPause, model.MediaNext}, action) {
		return errors.New("unknown media action")
	}
	req := model.MediaRequest{Action: action}
	if dev, ok := s.reg.Device(id); ok && dev.Source == "self" {
		if aerr := s.runMedia(req); aerr != nil {
			return errors.New(aerr.msg)
		}
		return nil
	}
	body, _ := json.Marshal(req)
	ctx := auth.WithPeer(context.Background(), s.localPeer())
	if goos == "darwin" {
		ctx = context.WithValue(ctx, pressTTLKey{}, macPressTTL)
	}
	ctx, cancel := context.WithTimeout(ctx, mediaControlWait)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/devices/"+url.PathEscape(id)+"/media", bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("id", id)
	w := &bufferWriter{h: http.Header{}}
	s.deviceMedia(w, r)
	if w.code >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(w.body.Bytes(), &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return errors.New(http.StatusText(w.code))
	}
	return nil
}

// bufferWriter is an http.ResponseWriter that keeps the answer (an in-process call of a handler).
type bufferWriter struct {
	h    http.Header
	code int
	body bytes.Buffer
}

func (b *bufferWriter) Header() http.Header { return b.h }
func (b *bufferWriter) WriteHeader(code int) {
	if b.code == 0 {
		b.code = code
	}
}
func (b *bufferWriter) Write(p []byte) (int, error) {
	if b.code == 0 {
		b.code = http.StatusOK
	}
	return b.body.Write(p)
}

// intentIslandSettings opens the dashboard's settings at the island section (POST /api/app/intent).
const intentIslandSettings = "settings:island"

// showIslandSettings shows the window with the island settings open.
func (s *Server) showIslandSettings() {
	s.want(intentIslandSettings)
	if s.opt.OnShow != nil {
		s.opt.OnShow()
	}
}
