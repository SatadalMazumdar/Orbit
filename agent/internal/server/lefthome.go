// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"time"

	"orbit/internal/config"
	"orbit/internal/platform"
)

// "A device left home" (PROTOCOL 26.5, optional, config "leftHomeNotice"): a phone that leaves its home Wi-Fi
// (home_state away, decided on the phone from its trusted home networks) while the rest stay home is not the user
// leaving — no smart trigger thinks so either — so nothing would say anything. With the option on, this PC says
// which device went: only while the PC itself is on one of its trusted home networks (the LAN list; "any network"
// does not count) and only when no other phone left at about the same time (then the user left with them).

const leftTogether = 10 * time.Minute // phones that left this close together left together

// leftHomeNotice runs for a fresh change of phone id to away (onRuleMsg).
func (s *Server) leftHomeNotice(id, name string, since time.Time) {
	c := s.cfg.Get()
	if !c.LeftHomeNotice || !s.atTrustedHome(c) {
		return
	}
	st := s.rulesSt()
	st.mu.Lock()
	for other, h := range st.home {
		if other != id && !h.Home && s.pairedPhone(other) && h.Since.Sub(since).Abs() <= leftTogether {
			st.mu.Unlock()
			logf("left home: %s, with another phone: no notice", name)
			return
		}
	}
	st.mu.Unlock()
	logf("left home: %s left the home network, the rest are home", name)
	s.notify(platform.Note{Device: name, Title: "Left the home network",
		Text: "It's no longer on your home Wi-Fi. Your other devices are still home."})
}

// atTrustedHome: this PC is connected to one of its trusted home networks now.
func (s *Server) atTrustedHome(c config.Config) bool {
	for _, n := range s.opt.LANNets() {
		if TrustedLAN(c.LAN.Networks, n) {
			return true
		}
	}
	return false
}
