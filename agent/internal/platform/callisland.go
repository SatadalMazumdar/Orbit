// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"slices"
	"strings"
	"time"
)

// The call island (docs/REDESIGN.md 6.1): one floating pill at the top of the primary screen that morphs through
// a call — ringing → answering → on the phone → ended — instead of cards and toasts that open and close. Calls
// always keep their audio on the phone.
// Implemented in callpopup_windows.go (native, layered GDI window); callisland_other.go has no-op stubs.
//
//	SetIslandHost(h *IslandHost)              // the agent: runs buttons, lists phones for tel: links (once)
//	ShowIsland(calls []IslandCall) bool        // show / morph to these calls; false = no island (toast instead)
//	ShowDial(number string) error             // a tel: link: the island with the number and a Call button

// IslandCall is one call in the island, in its v3 state (docs/V3-API.md 4).
type IslandCall struct {
	PhoneID  string
	Phone    string // the phone's name
	Caller   string // contact name, else the number ("" = unknown caller)
	Number   string // for Call back / Text
	Incoming bool
	State    string // ringing | answering | active | ended
	Since    time.Time
}

// IslandPhone is a phone a tel: link can be called from.
type IslandPhone struct {
	ID, Name string
}

// IslandHost is the agent's side of the island.
type IslandHost struct {
	Act    func(phoneID, action, number string) error // a button (Call* actions); number for dial
	Phones func() []IslandPhone                       // phones that can place a call, preferred first
}

// Call island actions besides the popup's (platform.go).
const (
	CallDialPhone = "dial_phone" // place a call (on the phone)
	CallText      = "text"       // open the phone's messages
)

// ---- folding into a bar (docs/SYNC.md 2a) ------------------------------------------------------------------

// foldView is what the call island shows as far as folding goes.
type foldView int

const (
	foldOpen foldView = iota // the pills
	foldBar                  // the green bar at the island's spot
	foldGone                 // folded under a full-screen app: nothing shows, the edge is ignored
)

// callFold decides when the call island folds into its bar: island.callHideAfter after the calls last changed
// meaningfully (callSig), unless the mouse is on it or rests at the top edge, or something holds it open (the
// ended card, a dial prompt, the keyboard in it). feed it the calls, tell it where the mouse is (pointer), ask
// view(now) what to show, watch(now) whether to read the cursor and next(now) when to ask again. Like
// mediaMachine it is pure, so it is tested on every OS; callpopup_windows.go only draws it.
type callFold struct {
	after   time.Duration // fold this long after the last change; 0 = never
	reveal  bool          // resting the mouse at the top edge unfolds it
	sig     string        // the calls' callSig when they last changed
	has     bool          // live calls show
	changed time.Time     // when sig last changed
	held    bool          // the ended card, a dial prompt or the keyboard is in the island
	hover   bool          // the mouse is on the island, or in the edge zone while it is unfolded
	on      bool          // the last sample: the mouse was on the island itself
	leftAt  time.Time     // the mouse (or the hold) left (zero = not recently)
	edge    edgeDwell
	quiet   bool // a full-screen app: a folded island hides its bar and ignores the edge
}

// callSig is what counts as the calls changing: a call appearing or going, or a call's state — not its timer.
func callSig(calls []IslandCall) string {
	parts := make([]string, 0, len(calls))
	for _, c := range calls {
		parts = append(parts, c.PhoneID+"\x00"+c.State)
	}
	slices.Sort(parts)
	return strings.Join(parts, "\x01")
}

// meetingFold is how long the call island stays open during a meeting at most (IslandPrefs.Meeting, PROTOCOL
// 25.1): an incoming call doesn't cover the meeting for long.
const meetingFold = 5 * time.Second

// callFoldAfter is how long the call island stays open after a change under p (0 = until the call ends).
func callFoldAfter(p IslandPrefs) time.Duration {
	after := max(p.CallHideAfter, 0)
	if p.Meeting && (after == 0 || after > meetingFold) {
		after = meetingFold
	}
	return after
}

func (f *callFold) setPrefs(p IslandPrefs) {
	f.after, f.reveal = callFoldAfter(p), p.Reveal
}

// feed takes the calls the island shows; a meaningful change unfolds it for another callHideAfter (true).
func (f *callFold) feed(now time.Time, calls []IslandCall) bool {
	f.has = len(calls) > 0
	sig := callSig(calls)
	if sig == f.sig {
		return false
	}
	f.sig, f.changed = sig, now
	return true
}

// hold keeps the island open (the ended card or a dial prompt shows, the keyboard is in it); letting go gives it
// the same moment as the mouse leaving.
func (f *callFold) hold(now time.Time, on bool) {
	if on == f.held {
		return
	}
	f.held = on
	if !on {
		f.leftAt = now
	}
}

// pointer: the mouse is on the island (on) and / or in its reveal zone at the top edge (zone). The mouse on the
// bar unfolds it at once; resting in the zone does after islandDwell (with reveal). An unfolded island stays
// while the mouse is on it or in the zone, and islandLeave after it left both.
func (f *callFold) pointer(now time.Time, on, zone bool) {
	folded := f.folded(now)
	if folded && f.quiet { // no bar to be on, no edge
		on, zone = false, false
	}
	zone = zone && f.reveal
	dwell := f.edge.sample(now, zone)
	f.on = on
	engaged := on || zone && (!folded || dwell)
	if engaged == f.hover {
		return
	}
	f.hover = engaged
	if engaged {
		f.leftAt = time.Time{}
		return
	}
	f.leftAt = now
}

// setQuiet: a full-screen app started (a folded island hides its bar, the edge is ignored) or ended.
func (f *callFold) setQuiet(q bool) {
	if q {
		f.edge = edgeDwell{}
	}
	f.quiet = q
}

func (f *callFold) leaving(now time.Time) bool {
	return !f.leftAt.IsZero() && now.Before(f.leftAt.Add(islandLeave))
}

// folded: the island is a bar now.
func (f *callFold) folded(now time.Time) bool {
	return f.after > 0 && f.has && !f.held && !f.hover && !f.leaving(now) && !now.Before(f.changed.Add(f.after))
}

func (f *callFold) view(now time.Time) foldView {
	switch {
	case !f.folded(now):
		return foldOpen
	case f.quiet:
		return foldGone
	}
	return foldBar
}

// watch: read the cursor every islandPollFast — while folded with reveal (the edge), and while it is unfolded
// from there or about to fold again (the mouse may be in the zone, where the window sees no mouse messages).
func (f *callFold) watch(now time.Time) bool {
	if f.after <= 0 || !f.reveal || f.quiet || !f.has || f.held {
		return false
	}
	return f.folded(now) || f.leaving(now) || f.hover && !f.on
}

// next is how long until view may change by itself (0 = not by itself).
func (f *callFold) next(now time.Time) time.Duration {
	var d time.Duration
	at := func(t time.Time) {
		if w := t.Sub(now); w > 0 && (d == 0 || w < d) {
			d = w
		}
	}
	if f.after <= 0 || !f.has || f.held || f.hover {
		return 0
	}
	at(f.changed.Add(f.after))
	if !f.leftAt.IsZero() {
		at(f.leftAt.Add(islandLeave))
	}
	return d
}
