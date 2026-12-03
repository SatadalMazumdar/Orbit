// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"strings"

	"orbit/internal/audio"
	"orbit/internal/model"
)

// AccessoryRinger plays the find tone on one of this PC's Bluetooth audio accessories (docs/PROTOCOL.md 12).
type AccessoryRinger interface {
	Ring(a model.Accessory) error
	Stop(id string)
}

// audioRinger rings through the accessory's own render endpoint (WASAPI), whatever the default output is.
type audioRinger struct{}

func (audioRinger) Ring(a model.Accessory) error {
	r, ok := audio.FindRender(audio.Renders(), strings.TrimPrefix(a.ID, "bt:"), a.Container)
	if !ok {
		return fmt.Errorf("%s isn't connected to this PC as a speaker", a.Name)
	}
	return audio.Ring(a.ID, r.ID, audio.RingFor)
}

func (audioRinger) Stop(id string) { audio.StopRing(id) }

// ringAccessory rings (on) or stops one of this PC's accessories, by device id ("acc:bt:…") or accessory id.
func (s *Server) ringAccessory(id string, on bool) error {
	a, ok := s.reg.OwnAccessory(id)
	switch {
	case !ok:
		return errors.New("not an accessory of this PC")
	case !on:
		if !s.opt.Demo && !s.opt.DryRun {
			s.opt.Ringer.Stop(a.ID)
		}
		return nil
	case !a.Connected:
		return fmt.Errorf("%s isn't connected to this PC", a.Name)
	case s.opt.Demo:
		return nil
	case s.opt.DryRun:
		logf("dry-run: ring %s", a.ID)
		return nil
	}
	return s.opt.Ringer.Ring(a)
}
