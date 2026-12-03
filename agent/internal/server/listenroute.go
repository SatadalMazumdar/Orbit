// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"strings"
	"time"

	"orbit/internal/audio"
	"orbit/internal/model"
)

// Earbuds connected to both the phone and this PC (PROTOCOL 29.7). Streaming this PC's sound through the phone to
// earbuds that this PC also plays to fights their multipoint switching (the PC's muted stream holds them), so:
//   - direct: the phone's current output is one of this PC's outputs → this PC plays there itself, no stream;
//   - away: this PC plays on Bluetooth while a phone listens → it moves to another output for the link's length.

var audioRenders = audio.Renders // injectable for tests

// btAddr is a Bluetooth address as 12 uppercase hex digits ("" when it isn't one).
func btAddr(a string) string {
	a = strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(strings.TrimSpace(a)))
	if len(a) != 12 || strings.Trim(a, "0123456789ABCDEF") != "" {
		return ""
	}
	return a
}

// renderAddrs maps this PC's render endpoints to their Bluetooth addresses.
func renderAddrs() map[string]string {
	m := map[string]string{}
	for _, r := range audioRenders() {
		if r.Addr != "" {
			m[r.ID] = r.Addr
		}
	}
	return m
}

// sameOutput finds this PC's output for the phone's Bluetooth output (by address, else by its exact name).
func sameOutput(outs []audio.Output, addrs map[string]string, addr, name string) (audio.Output, bool) {
	if a := btAddr(addr); a != "" {
		for _, o := range outs {
			if addrs[o.ID] == a {
				return o, true
			}
		}
	}
	if name = strings.TrimSpace(name); name != "" {
		for _, o := range outs {
			if addrs[o.ID] != "" && (strings.EqualFold(o.Name, name) || strings.Contains(strings.ToLower(o.Name), "("+strings.ToLower(name)+")")) {
				return o, true
			}
		}
	}
	return audio.Output{}, false
}

func defaultOutput(outs []audio.Output) (audio.Output, bool) {
	for _, o := range outs {
		if o.Default {
			return o, true
		}
	}
	return audio.Output{}, false
}

// switchOutput makes to the default output and returns the undo: back to from, unless the user picked another
// output meanwhile.
func switchOutput(from, to string) (undo func(), err error) {
	if err := audioSetOutput(to); err != nil {
		return nil, err
	}
	return func() {
		outs, _ := audioOutputs()
		if d, ok := defaultOutput(outs); ok && d.ID == to && from != "" && from != to {
			if err := audioSetOutput(from); err != nil {
				logf("phone link: couldn't switch the output back: %v", err)
			}
		}
	}, nil
}

// listenDirect plays this PC's sound on the phone's earbuds directly when this PC has them as an output; the
// running "listen" link stands for it until the phone stops it. ok false = stream as usual.
func (s *Server) listenDirect(phone, addr, name string) (output string, ok bool) {
	outs, err := audioOutputs()
	if err != nil {
		return "", false
	}
	o, found := sameOutput(outs, renderAddrs(), addr, name)
	if !found {
		return "", false
	}
	undo := func() {}
	if d, _ := defaultOutput(outs); d.ID != o.ID {
		u, err := switchOutput(d.ID, o.ID)
		if err != nil {
			logf("phone link: couldn't play on %s directly: %v", o.Name, err)
			return "", false
		}
		undo = u
	}
	s.plink().begin(phone, model.LinkListen, false, s.opt.Now(), undo)
	logf("phone link: the phone's earbuds are an output here — playing on %s directly", o.Name)
	return o.Name, true
}

// listenAway: while a phone listens with this PC muted, a Bluetooth default output moves to another output (a muted
// stream would keep earbuds or a headset on this PC). Returns the undo (a no-op when nothing moved).
func listenAway() func() {
	outs, err := audioOutputs()
	d, ok := defaultOutput(outs)
	if err != nil || !ok {
		return func() {}
	}
	addrs := renderAddrs()
	if addrs[d.ID] == "" {
		return func() {}
	}
	for _, o := range outs {
		if o.ID != d.ID && addrs[o.ID] == "" {
			undo, err := switchOutput(d.ID, o.ID)
			if err != nil {
				logf("phone link: couldn't move off %s: %v", d.Name, err)
				return func() {}
			}
			logf("phone link: %s moved to %s while a phone listens", d.Name, o.Name)
			time.Sleep(150 * time.Millisecond) // the loopback opens on the new default
			return undo
		}
	}
	return func() {}
}
