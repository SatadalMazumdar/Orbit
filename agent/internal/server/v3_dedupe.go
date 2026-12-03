// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

// Action retries (docs/V3-API.md section 2): a phone retries an action once when its connection was reset or
// aborted mid-request, with the same actionId. The same peer + actionId within actionReplayFor runs only once:
// a retry while the first is still running waits for it, a later one gets the first answer replayed.

const (
	actionReplayFor  = 2 * time.Minute
	actionReplayWait = 30 * time.Second // longest a retry waits for the original (relayed actions take a while)
	actionReplayMax  = 512              // remembered answers; the oldest are dropped
)

type actionReplay struct {
	mu   sync.Mutex
	seen map[string]*replayEntry
}

type replayEntry struct {
	at   time.Time
	done chan struct{}
	code int
	hdr  http.Header
	body []byte
}

// dedupeAction wraps an action handler. Requests without an actionId pass straight through.
func (s *Server) dedupeAction(h http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeErr(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var probe struct {
			ActionID string `json:"actionId"`
		}
		_ = json.Unmarshal(body, &probe)
		if probe.ActionID == "" {
			h.ServeHTTP(w, r)
			return
		}
		key := peerKey(r) + "\x00" + r.URL.Path + "\x00" + probe.ActionID
		e, first := s.replay.claim(key, s.now())
		if !first {
			select {
			case <-e.done:
				e.write(w)
			case <-time.After(actionReplayWait):
				writeErr(w, http.StatusConflict, "still running")
			case <-r.Context().Done():
			}
			return
		}
		rec := httptest.NewRecorder()
		rec.Code = http.StatusInternalServerError // if h panics, waiting retries get an error, not a hang
		func() {
			defer close(e.done)
			defer func() { e.code, e.hdr, e.body = rec.Code, rec.Header().Clone(), rec.Body.Bytes() }()
			h.ServeHTTP(rec, r)
		}()
		e.write(w)
	}
}

func (e *replayEntry) write(w http.ResponseWriter) {
	for k, v := range e.hdr {
		w.Header()[k] = v
	}
	w.WriteHeader(e.code)
	w.Write(e.body)
}

// claim returns the entry for key and whether the caller is the first (and must fill it in).
func (a *actionReplay) claim(key string, now time.Time) (*replayEntry, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.seen == nil {
		a.seen = map[string]*replayEntry{}
	}
	if e, ok := a.seen[key]; ok && now.Sub(e.at) < actionReplayFor {
		return e, false
	}
	if len(a.seen) >= actionReplayMax {
		for k, e := range a.seen {
			if now.Sub(e.at) >= actionReplayFor {
				delete(a.seen, k)
			}
		}
		for k := range a.seen { // still full: drop any one (map order), never block
			if len(a.seen) < actionReplayMax {
				break
			}
			delete(a.seen, k)
		}
	}
	e := &replayEntry{at: now, done: make(chan struct{})}
	a.seen[key] = e
	return e, true
}

// peerKey: who asked (paired device id, or the local session).
func peerKey(r *http.Request) string {
	if p := peerOf(r); p != nil {
		if p.Local {
			return "local"
		}
		return p.DeviceID
	}
	return r.RemoteAddr
}
