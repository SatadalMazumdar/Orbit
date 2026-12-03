// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A retried action (same actionId) runs once; the retry gets the first answer, also while it is still running.
func TestDedupeActionRunsOnce(t *testing.T) {
	s := &Server{opt: Options{Now: time.Now}}
	var runs atomic.Int32
	release := make(chan struct{})
	h := s.dedupeAction(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runs.Add(1)
		<-release
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true,"n":1}`))
	}))
	do := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/devices/x/action", strings.NewReader(body)))
		return rec
	}
	var wg sync.WaitGroup
	recs := make([]*httptest.ResponseRecorder, 3)
	for i := range recs {
		wg.Go(func() { recs[i] = do(`{"action":"lock","actionId":"a1"}`) })
	}
	close(release)
	wg.Wait()
	if n := runs.Load(); n != 1 {
		t.Fatalf("handler ran %d times, want 1", n)
	}
	for i, rec := range recs {
		if rec.Code != http.StatusOK || rec.Body.String() != `{"ok":true,"n":1}` {
			t.Fatalf("response %d = %d %q", i, rec.Code, rec.Body.String())
		}
	}
	// No actionId: every request runs.
	do(`{"action":"lock"}`)
	do(`{"action":"lock"}`)
	if n := runs.Load(); n != 3 {
		t.Fatalf("without actionId ran %d times total, want 3", n)
	}
	// Another actionId runs again.
	do(`{"action":"lock","actionId":"a2"}`)
	if n := runs.Load(); n != 4 {
		t.Fatalf("new actionId: ran %d times total, want 4", n)
	}
}
