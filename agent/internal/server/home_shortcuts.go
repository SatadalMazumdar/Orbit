// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// Home's shortcuts on the island (docs/SYNC.md 2b): the dashboard hands this agent its shortcut row (they live in
// the dashboard), the island shows them, and clicks run here — built-ins, scenes and device actions directly;
// opening a screen or an app through the dashboard window (intent "shortcut:<id>").

const intentShortcut = "shortcut:"

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("PUT /api/app/shortcuts", s.localOnly(s.putHomeShortcuts))
	})
}

// parseShortcutID splits one of the dashboard's shortcut ids (lib/prefs.ts): the kind, its device (URL-decoded)
// and its argument (an action, URL-decoded; a base64url app name; a scene id). ok=false for anything else.
func parseShortcutID(id string) (kind, dev, arg string, ok bool) {
	if len(id) > 300 {
		return "", "", "", false
	}
	switch id {
	case "find", "lockall", "clip", "focus", "leave", "privacy": // focus: PROTOCOL 25.3; leave: leaving now (leave.go); privacy: PROTOCOL 48
		return id, "", "", true
	}
	kind, rest, found := strings.Cut(id, ":")
	if !found || rest == "" {
		return "", "", "", false
	}
	unesc := func(v string) (string, bool) { // exactly encodeURIComponent's output, nothing else
		u, err := url.PathUnescape(v)
		return u, err == nil && u != "" && encodeURIComponent(u) == v
	}
	switch kind {
	case "leave": // leave:<minutes>, "I'm leaving in 30" (leave.go)
		n, err := strconv.Atoi(rest)
		return kind, "", rest, err == nil && n > 0 && n <= leaveMaxIn && strconv.Itoa(n) == rest
	case "scene":
		return kind, "", rest, len(rest) <= 64 && !strings.ContainsFunc(rest, unicode.IsControl)
	case "screen", "mirror", "send": // a PC's screen; a phone's screen over adb (PROTOCOL 24); send the clipboard (27.3)
		d, ok := unesc(rest)
		return kind, d, "", ok && ValidDeviceArg(d)
	case "act", "app", "code", "phoneapp": // code: wake a PC, then an app on it (PROTOCOL 28.4; same form as app); phoneapp: an app on a mirrored phone (24, base64url package)
		e, a, found := strings.Cut(rest, ":")
		d, ok := unesc(e)
		if !found || !ok || !ValidDeviceArg(d) || a == "" || len(a) > 128 {
			return "", "", "", false
		}
		if kind == "act" {
			act, ok := unesc(a)
			return kind, d, act, ok && !strings.ContainsFunc(act, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') })
		}
		return kind, d, a, !strings.ContainsFunc(a, func(r rune) bool {
			return !(r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-", r)))
		})
	}
	return "", "", "", false
}

// encodeURIComponent is JavaScript's: everything but A–Z a–z 0–9 - _ . ! ~ * ' ( ) percent-encoded (UTF-8).
func encodeURIComponent(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c < 128 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0) {
			b.WriteByte(c)
			continue
		}
		b.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{c})))
	}
	return b.String()
}

func validShortcutID(id string) bool { _, _, _, ok := parseShortcutID(id); return ok }

// cleanLabel trims a label to max runes without control or format characters.
func cleanLabel(s string, max int) string {
	s = strings.TrimSpace(cleanTitle(s))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

// putHomeShortcuts: PUT /api/app/shortcuts {"items":[{"id","label","icon","sub","hold"}]} (local dashboard) — what
// Home's shortcut row shows, in order. Unknown ids are dropped; saved only when it changed.
func (s *Server) putHomeShortcuts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []config.HomeShortcut `json:"items"`
	}
	if !decode(w, r, &in) {
		return
	}
	out := make([]config.HomeShortcut, 0, min(len(in.Items), config.MaxHomeShortcuts))
	for _, it := range in.Items {
		if len(out) == config.MaxHomeShortcuts || !validShortcutID(it.ID) || slices.ContainsFunc(out, func(o config.HomeShortcut) bool { return o.ID == it.ID }) {
			continue
		}
		icon := it.Icon
		if len(icon) > 32 || strings.ContainsFunc(icon, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') }) {
			icon = ""
		}
		out = append(out, config.HomeShortcut{ID: it.ID, Label: cleanLabel(it.Label, 48), Icon: icon, Sub: cleanLabel(it.Sub, 48), Hold: it.Hold})
	}
	if !slices.Equal(out, s.cfg.Get().HomeShortcuts) {
		if _, err := s.cfg.Update(func(c *config.Config) error { c.HomeShortcuts = out; return nil }); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	ok(w)
}

// islandShortcuts are Home's shortcuts as the island takes them.
func islandShortcuts(list []config.HomeShortcut) []platform.IslandShortcut {
	out := make([]platform.IslandShortcut, len(list))
	for i, h := range list {
		out[i] = platform.IslandShortcut{ID: h.ID, Label: h.Label, Icon: h.Icon, Sub: h.Sub, Hold: h.Hold}
	}
	return out
}

var errNoPhones = errors.New("no phones paired yet")

// RunHomeShortcut runs one of Home's shortcuts (the island); an error says why it didn't work.
func (s *Server) RunHomeShortcut(id string) error {
	if !validShortcutID(id) {
		return errors.New("unknown shortcut")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	runScene := func(sc model.Scene) error {
		run, then := s.RunScene(ctx, sc)
		then()
		if !run.OK {
			for _, res := range run.Results {
				if !res.OK && res.Message != "" {
					return errors.New(res.Message)
				}
			}
			return errors.New("didn't work")
		}
		return nil
	}
	switch id {
	case "find":
		if s.RingPhones() == 0 {
			return errNoPhones
		}
		return nil
	case "lockall":
		run, then := s.LockAllPCs(ctx)
		then()
		if !run.OK {
			return errors.New("not every PC locked")
		}
		return nil
	case "leave": // leaving now: a plan that is on moves to now, else a new one
		if !s.LeaveNow() {
			s.StartLeave(0, "")
		}
		return nil
	case "focus": // PROTOCOL 25.3: a 25 min Pomodoro with focus on everywhere, or the end of it
		s.ToggleFocus()
		return nil
	case "privacy": // PROTOCOL 48: privacy mode on or off by hand
		return s.TogglePrivacy()
	case "clip":
		n, err := s.SendClipboardToPhones()
		if err == nil && n == 0 {
			err = errNoPhones
		}
		return err
	}
	kind, dev, arg, _ := parseShortcutID(id)
	switch kind {
	case "leave":
		n, _ := strconv.Atoi(arg)
		s.StartLeave(n, "")
		return nil
	case "scene":
		sc, ok := s.ownScene(arg)
		if !ok {
			return errors.New("that shortcut is gone")
		}
		return runScene(sc)
	case "send": // PROTOCOL 27.3
		_, err := s.SendClipboardTo(dev)
		return err
	case "act":
		if arg == "send_clip" { // the dashboard's "Send clipboard" pin: not a scene action
			_, err := s.SendClipboardTo(dev)
			return err
		}
		return runScene(model.Scene{Name: "island", Steps: []model.SceneStep{{DeviceID: dev, Action: arg}}})
	}
	s.Show(intentShortcut + id) // screen / app / mirror / code: the dashboard's viewer
	return nil
}
