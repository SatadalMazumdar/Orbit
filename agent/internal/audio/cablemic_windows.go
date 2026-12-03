// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// While a remote mic plays into a virtual cable, the cable's capture side ("CABLE Output") is made the Windows
// default microphone for every role, so apps that follow the default pick it up without changing a setting.
// When the last such stream ends (after cableLinger, so a reconnect doesn't make call apps switch devices twice)
// the previous default of each role comes back, unless the user picked another microphone meanwhile. The switch is
// written to a file first, so a crash or power loss is undone by the next start (InitCableMic).

const cableLinger = 5 * time.Second

var cableMic struct {
	mu    sync.Mutex
	n     int         // streams playing into the cable
	id    string      // the cable capture endpoint made default ("" = nothing changed)
	prev  [3]string   // eConsole, eMultimedia, eCommunications defaults before
	file  string      // where the switch is saved ("" = not saved)
	timer *time.Timer // the pending restore after the last release
}

type cableState struct {
	ID   string    `json:"id"`
	Prev [3]string `json:"prev"`
}

// InitCableMic sets where the switch is saved and undoes one left by a crash.
func InitCableMic(file string) {
	cableMic.mu.Lock()
	defer cableMic.mu.Unlock()
	cableMic.file = file
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var st cableState
	if json.Unmarshal(b, &st) == nil && st.ID != "" {
		log.Printf("audio: putting the default microphone back after an unclean exit")
		restoreCable(st.ID, st.Prev)
	}
	os.Remove(file)
}

// FlushCableMic restores a pending switch now (Orbit is quitting).
func FlushCableMic() {
	cableMic.mu.Lock()
	defer cableMic.mu.Unlock()
	if cableMic.timer != nil && cableMic.timer.Stop() {
		cableMic.timer = nil
		restoreLocked()
	}
}

// UseCableMic makes the capture side of virtual cable render endpoint renderID the default microphone while
// the returned func hasn't been called. Nested calls share one switch; the last release restores.
func UseCableMic(renderID string) (release func()) {
	cableMic.mu.Lock()
	defer cableMic.mu.Unlock()
	cableMic.n++
	if cableMic.timer != nil {
		cableMic.timer.Stop() // a reconnect within cableLinger: still switched
		cableMic.timer = nil
	}
	if cableMic.id == "" {
		if err := withCOM(func() error { return cableDefault(renderID) }); err != nil {
			log.Printf("audio: cable as default mic: %v", err)
		}
	}
	var once sync.Once
	return func() { once.Do(releaseCableMic) }
}

func releaseCableMic() {
	cableMic.mu.Lock()
	defer cableMic.mu.Unlock()
	if cableMic.n--; cableMic.n > 0 || cableMic.id == "" {
		return
	}
	var t *time.Timer
	t = time.AfterFunc(cableLinger, func() {
		cableMic.mu.Lock()
		defer cableMic.mu.Unlock()
		if cableMic.timer == t && cableMic.n == 0 {
			cableMic.timer = nil
			restoreLocked()
		}
	})
	cableMic.timer = t
}

// restoreLocked puts the saved defaults back and forgets the switch. Caller holds cableMic.mu.
func restoreLocked() {
	id, prev := cableMic.id, cableMic.prev
	cableMic.id = ""
	if id == "" {
		return
	}
	restoreCable(id, prev)
	if cableMic.file != "" {
		os.Remove(cableMic.file)
	}
}

// restoreCable sets each role still on cable endpoint id back to prev.
func restoreCable(id string, prev [3]string) {
	err := withCOM(func() error {
		en, err := newEnumerator()
		if err != nil {
			return err
		}
		defer release(en)
		var errs []error
		for role, p := range prev {
			if p == "" || p == id || defaultID(en, eCapture, role) != id {
				continue // nothing to go back to, or the user already chose another microphone
			}
			if err := setRoles(p, role); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	})
	if err != nil {
		log.Printf("audio: restore default mic: %v", err)
	}
}

// cableDefault finds the capture endpoint on the same device as renderID and makes it the default for all
// roles, remembering the previous ones. Caller holds COM and cableMic.mu.
func cableDefault(renderID string) error {
	en, err := newEnumerator()
	if err != nil {
		return err
	}
	defer release(en)
	dev, err := getDevice(en, renderID)
	if err != nil {
		return err
	}
	out, err := describe(dev)
	release(dev)
	if err != nil {
		return err
	}
	caps, err := scan(en, eCapture, stateActive, false)
	if err != nil {
		return err
	}
	id := cableCapture(out, caps)
	if id == "" {
		return errors.New("no capture endpoint for " + out.name)
	}
	var prev [3]string
	for role := range prev {
		prev[role] = defaultID(en, eCapture, role)
	}
	// saved before switching: a role switched before a failure, or a crash, still comes back
	cableMic.id, cableMic.prev = id, prev
	if cableMic.file != "" {
		if b, err := json.Marshal(cableState{id, prev}); err == nil {
			if err := os.WriteFile(cableMic.file, b, 0o600); err != nil {
				log.Printf("audio: save mic switch: %v", err)
			}
		}
	}
	return setRoles(id, eConsole, eMultimedia, eCommunications)
}

// cableCapture picks the capture endpoint paired with cable render endpoint out: same PnP device, then same
// container, then the VB-CABLE name ("CABLE Input" → "CABLE Output").
func cableCapture(out endpoint, caps []endpoint) string {
	same := []func(c endpoint) bool{
		func(c endpoint) bool { return out.devnode != "" && strings.EqualFold(c.devnode, out.devnode) },
		func(c endpoint) bool { // not the shared container of root-enumerated devices
			return out.container != "" && !strings.Contains(out.container, "ffff-ffffffffffff") && c.container == out.container
		},
		func(c endpoint) bool {
			want := strings.Replace(strings.ToLower(out.name), "input", "output", 1)
			return want != strings.ToLower(out.name) && strings.EqualFold(c.name, want)
		},
	}
	for _, f := range same {
		for _, c := range caps {
			if f(c) {
				return c.id
			}
		}
	}
	return ""
}
