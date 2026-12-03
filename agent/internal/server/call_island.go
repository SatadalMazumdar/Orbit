// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"errors"
	"slices"
	"sync"

	"orbit/internal/model"
	"orbit/internal/platform"
)

// The native call island (docs/REDESIGN.md 6.1, platform/callpopup_windows.go): one pill at the top of the screen
// that renders the call state machine — ringing, answering, on the phone, ended — and runs its buttons
// through the same flow as the dashboard. In the Windows app (Options.CallPopup set) it replaces the v2 popup;
// it also opens for tel: links (Orbit.exe dial, cmd/orbit/dial.go) with a Call button.

// The island, as variables so tests can fake it.
var (
	islandShow = platform.ShowIsland
	islandHost = platform.SetIslandHost
)

// islandMu orders island refreshes: callsChanged refreshes on a goroutine per change and the newest list must
// win, so every refresh reads the calls under it. islandWG counts the refreshes in flight (tests wait for them).
var (
	islandMu sync.Mutex
	islandWG sync.WaitGroup
)

// islandOn: this is the Windows app, which shows calls in the island.
func (s *Server) islandOn() bool { return s.opt.CallPopup != nil }

// registerIsland lets the island run buttons and list the phones a tel: link can be called from.
func (s *Server) registerIsland() {
	islandHost(&platform.IslandHost{Act: s.islandAct, Phones: s.dialPhones})
}

// refreshIslandLater refreshes the island on its own goroutine (callsChanged).
func (s *Server) refreshIslandLater() {
	islandWG.Add(1)
	go func() {
		defer islandWG.Done()
		s.refreshIsland()
	}()
}

// refreshIsland shows the current calls in the island and reports whether it is up.
func (s *Server) refreshIsland() bool {
	islandMu.Lock()
	defer islandMu.Unlock()
	return islandShow(s.islandCalls())
}

// islandUp shows the island for the current calls; false = no island (the caller toasts instead).
func (s *Server) islandUp() bool {
	return s.islandOn() && s.moduleOn("calls") && s.refreshIsland()
}

// islandCalls is what the island shows: every call this PC knows, with its v3 state.
func (s *Server) islandCalls() []platform.IslandCall {
	out := []platform.IslandCall{}
	if !s.moduleOn("calls") {
		return out
	}
	for _, c := range s.v3Calls() {
		if c.State == stateRinging && !c.Incoming || s.focusHidesCall(c.PhoneID) { // held off during focus (PROTOCOL 25.3)
			continue
		}
		ic := platform.IslandCall{PhoneID: c.PhoneID, Phone: c.PhoneName, Caller: cmp.Or(c.Name, c.Number), Number: c.Number,
			State: c.State, Since: c.Since, Incoming: c.Incoming}
		out = append(out, ic)
	}
	return out
}

// dialPhones are the paired phones a call can be placed from (tel: links), by name.
func (s *Server) dialPhones() []platform.IslandPhone {
	var out []platform.IslandPhone
	for _, d := range s.reg.Snapshot(false) {
		if _, ok := s.callPhone(d.ID); !ok {
			continue
		}
		out = append(out, platform.IslandPhone{ID: d.ID, Name: d.Name})
	}
	slices.SortStableFunc(out, func(a, b platform.IslandPhone) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// islandAct runs an island button (the user at this PC). number is the number for dial / call back.
func (s *Server) islandAct(phoneID, action, number string) error {
	var err error
	switch action {
	case platform.CallAnswerPhone:
		err = s.CallAction(phoneID, model.CallAnswer)
	case platform.CallDecline, platform.CallHangup:
		err = s.CallAction(phoneID, action)
	case platform.CallDialPhone:
		err = s.DialFrom(phoneID, number)
	case platform.CallText:
		if _, ok := s.callPhone(phoneID); !ok {
			return errors.New("unknown phone")
		}
		s.Show(DeviceIntent(phoneID)) // the phone's panel: messages
	default:
		err = errors.New("unknown call action")
	}
	if err != nil {
		logf("call island: %s: %v", action, err)
	}
	return err
}
