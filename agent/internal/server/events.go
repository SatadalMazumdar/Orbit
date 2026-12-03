// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"maps"
	"net/http"
	"sync"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
)

// Live event stream (docs/V3-API.md section 1). Clients that are visible subscribe to GET /api/events
// (Server-Sent Events) and render state as it changes instead of polling; every feature publishes through
// s.events.Publish. Events are small JSON objects; a slow client drops events (it gets a fresh "hello" snapshot
// when it reconnects), it never blocks a publisher.

// Event is one message on the stream. Type is the SSE event name, Data its JSON body.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

const eventBuffer = 64 // per subscriber; overflow drops the subscriber's oldest pending events

// eventKeepAlive is how often an idle stream gets a comment line, so proxies and NATs keep it open (a variable
// for tests).
var eventKeepAlive = 20 * time.Second

const (
	maxDeviceStreams = 8                // open streams per paired device (the dashboard session is not capped)
	eventWriteWait   = 30 * time.Second // a client that stops reading is dropped, not waited on forever
)

type eventHub struct {
	mu   sync.Mutex
	subs map[*eventSub]struct{}
}

type eventSub struct {
	ch   chan Event
	peer *auth.Peer    // who is listening (nil = unknown: gets only what everyone gets)
	done chan struct{} // closed when the stream must end (its device was unpaired or its permissions changed)
}

// local: the dashboard session on this PC.
func (sub *eventSub) local() bool { return sub.peer != nil && sub.peer.Local }

// Publish sends e to every subscriber without blocking. Safe for concurrent use and on a nil hub.
func (h *eventHub) Publish(typ string, data any) {
	h.publishWith(typ, func(*eventSub) (any, bool) { return data, true })
}

// PublishLocal sends e only to the dashboard session on this PC (call mic level, trust levels).
func (h *eventHub) PublishLocal(typ string, data any) {
	h.publishWith(typ, func(sub *eventSub) (any, bool) { return data, sub.local() })
}

// PublishPerm sends e only to subscribers whose device has perm allowed (the local session always): mirrored
// notifications go to devices with "notify" only.
func (h *eventHub) PublishPerm(typ, perm string, data any) {
	h.publishWith(typ, func(sub *eventSub) (any, bool) { return data, sub.peer != nil && sub.peer.Can(perm) == auth.Allow })
}

// publishWith sends each subscriber what pick gives it (false = nothing).
func (h *eventHub) publishWith(typ string, pick func(sub *eventSub) (any, bool)) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs {
		data, ok := pick(sub)
		if !ok {
			continue
		}
		e := Event{Type: typ, Data: data}
		select {
		case sub.ch <- e:
		default: // full: drop the oldest, keep the newest
			select {
			case <-sub.ch:
			default:
			}
			select {
			case sub.ch <- e:
			default:
			}
		}
	}
}

// subscribe adds a stream for p; nil when p's device already has maxDeviceStreams open.
func (h *eventHub) subscribe(p *auth.Peer) *eventSub {
	sub := &eventSub{ch: make(chan Event, eventBuffer), peer: p, done: make(chan struct{})}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[*eventSub]struct{}{}
	}
	if p != nil && !p.Local {
		n := 0
		for o := range h.subs {
			if o.peer != nil && !o.peer.Local && o.peer.DeviceID == p.DeviceID {
				n++
			}
		}
		if n >= maxDeviceStreams {
			return nil
		}
	}
	h.subs[sub] = struct{}{}
	return sub
}

// cut ends the streams of the devices drop names (never the dashboard session's).
func (h *eventHub) cut(drop func(device string) bool) int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for sub := range h.subs {
		if sub.peer != nil && !sub.peer.Local && drop(sub.peer.DeviceID) {
			delete(h.subs, sub)
			close(sub.done)
			n++
		}
	}
	return n
}

// eventsConfig ends the streams of a device that was unpaired, re-paired or whose permissions changed: a stream carries
// the permissions it was opened with, so it reconnects to get the new ones (or a 401).
func (s *Server) eventsConfig(old, new config.Config) {
	changed := map[string]bool{}
	for _, od := range old.Devices {
		if nd, ok := new.Device(od.ID); !ok || !maps.Equal(od.Perms, nd.Perms) || nd.TokenHash != od.TokenHash { // re-paired: the old token is void
			changed[od.ID] = true
		}
	}
	if len(changed) > 0 {
		if n := s.events.cut(func(dev string) bool { return changed[dev] }); n > 0 {
			logf("events: %d stream(s) ended (device unpaired or its permissions changed)", n)
		}
	}
}

func (h *eventHub) unsubscribe(sub *eventSub) {
	h.mu.Lock()
	delete(h.subs, sub)
	h.mu.Unlock()
}

// Subscribers is the number of open streams (diagnostics, tests).
func (h *eventHub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// eventSnapshot builds the "hello" payload a new subscriber starts from. Features add their part through
// snapshotParts so this file doesn't import every feature.
var snapshotParts []func(s *Server, r *http.Request, snap map[string]any)

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/events", s.dev("", s.getEvents))
		s.cfg.Watch(s.eventsConfig)
	})
}

func (s *Server) getEvents(w http.ResponseWriter, r *http.Request) {
	// Through the ResponseController, not w.(http.Flusher): the home network transport wraps the writer
	// (refusalWriter), and only Unwrap reaches the connection's Flush and deadlines.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // the server's WriteTimeout would cut the stream
	_ = rc.SetReadDeadline(time.Time{})  // a ReadTimeout hit by the background read would cancel r.Context()
	fl := flusherFunc(func() { _ = rc.Flush() })

	sub := s.events.subscribe(peerOf(r))
	if sub == nil {
		writeErr(w, http.StatusTooManyRequests, "too many open event streams from this device")
		return
	}
	defer s.events.unsubscribe(sub)
	write := func(f func() error) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(eventWriteWait))
		if f() != nil {
			return false
		}
		fl.Flush()
		return true
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if rc.Flush() != nil {
		return // nothing to stream on (never on net/http's own writer)
	}

	snap := map[string]any{}
	for _, f := range snapshotParts {
		f(s, r, snap)
	}
	if !write(func() error { return writeEvent(w, Event{Type: "hello", Data: snap}) }) {
		return
	}

	tick := time.NewTicker(eventKeepAlive)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.done:
			return
		case e := <-sub.ch:
			if !write(func() error { return writeEvent(w, e) }) {
				return
			}
		case <-tick.C:
			if !write(func() error { _, err := w.Write([]byte(": keep-alive\n\n")); return err }) {
				return
			}
		}
	}
}

type flusherFunc func()

func (f flusherFunc) Flush() { f() }

func writeEvent(w http.ResponseWriter, e Event) error {
	b, err := json.Marshal(e.Data)
	if err != nil {
		return nil // a feature bug must not kill the stream
	}
	if _, err := w.Write([]byte("event: " + e.Type + "\ndata: ")); err != nil {
		return err
	}
	if _, err := w.Write(b); err != nil {
		return err
	}
	_, err = w.Write([]byte("\n\n"))
	return err
}
