// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const (
	ringBuf    = 200 * 10000          // REFERENCE_TIME of the render buffer
	ringTarget = pcmRate * 100 / 1000 // frames kept queued (100 ms)
	ringTick   = 20 * time.Millisecond
)

// Renders lists the active playback endpoints a user could pick (no Hands-Free call endpoints, no virtual cables)
// with the Bluetooth address and container id of the device behind each.
func Renders() []Render {
	var out []Render
	withCOM(func() error {
		en, err := newEnumerator()
		if err != nil {
			return err
		}
		defer release(en)
		eps, err := scan(en, eRender, stateActive, false)
		if err != nil {
			return err
		}
		for _, e := range eps {
			if !pickable(e.name, e.iface, e.desc, e.devnode) {
				continue
			}
			r := Render{ID: e.id, Name: e.name, Container: e.container}
			if strings.HasPrefix(strings.ToUpper(e.devnode), `BTH`) {
				r.Addr = strings.ReplaceAll(devnodeAddr(e.devnode), ":", "")
			}
			out = append(out, r)
		}
		return nil
	})
	return out
}

var rings = struct {
	sync.Mutex
	m map[string]*stream
}{m: map[string]*stream{}}

// Ring plays the find tone on render endpoint id for at most d (WASAPI shared mode on that endpoint only; the
// default device, endpoint volume and mute stay as they are). key names the ring for StopRing; ringing the same
// key again restarts it.
func Ring(key, id string, d time.Duration) error {
	StopRing(key)
	if err := withCOM(func() error { return enumerated(id, eRender) }); err != nil {
		return err
	}
	s := &stream{stop: make(chan struct{}), done: make(chan struct{})}
	err := s.run("ring", func(p *pipe, ready func(error)) error {
		var err error
		if p.renDev, err = getDevice(p.en, id); err != nil {
			return err
		}
		if p.renClient, err = activateClient(p.renDev, 0, ringBuf); err != nil {
			return err
		}
		if err := hrErr("render GetBufferSize", comCall(p.renClient, slotACGetBufferSize, uintptr(unsafe.Pointer(&p.renFrames)))); err != nil {
			return err
		}
		if p.renSvc, err = service(p.renClient, &iidIAudioRenderClient); err != nil {
			return err
		}
		tone := &findTone{rate: pcmRate}
		fill := func() error {
			var pad uint32
			if err := hrErr("render GetCurrentPadding", comCall(p.renClient, slotACGetCurrentPadding, uintptr(unsafe.Pointer(&pad)))); err != nil {
				return err
			}
			limit := min(uint32(ringTarget), p.renFrames)
			if pad >= limit {
				return nil
			}
			n := limit - pad
			var buf unsafe.Pointer
			if err := hrErr("render GetBuffer", comCall(p.renSvc, slotGetBuffer, uintptr(n), uintptr(unsafe.Pointer(&buf)))); err != nil {
				return err
			}
			if buf != nil {
				tone.fill(unsafe.Slice((*int16)(buf), int(n)))
			}
			return hrErr("render ReleaseBuffer", comCall(p.renSvc, slotReleaseBuffer, uintptr(n), 0))
		}
		if err := fill(); err != nil {
			return err
		}
		if err := hrErr("render Start", comCall(p.renClient, slotACStart)); err != nil {
			return err
		}
		p.renRun = true
		ready(nil)
		end := time.NewTimer(d)
		defer end.Stop()
		tick := time.NewTicker(ringTick)
		defer tick.Stop()
		for {
			select {
			case <-s.stop:
				return nil
			case <-end.C:
				return nil
			case <-tick.C:
				if err := fill(); err != nil {
					return err // device went away
				}
			}
		}
	})
	if err != nil {
		return fmt.Errorf("couldn't play on that device: %w", err)
	}
	rings.Lock()
	rings.m[key] = s
	rings.Unlock()
	go func() {
		<-s.done
		rings.Lock()
		if rings.m[key] == s {
			delete(rings.m, key)
		}
		rings.Unlock()
	}()
	return nil
}

// StopRing stops the ring named key; it reports whether one was playing.
func StopRing(key string) bool {
	rings.Lock()
	s := rings.m[key]
	delete(rings.m, key)
	rings.Unlock()
	if s == nil {
		return false
	}
	s.Stop()
	return true
}
