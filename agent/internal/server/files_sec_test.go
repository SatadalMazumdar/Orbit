// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/model"
)

// Sharing one upload to ourselves again and again: the first copy is free (the upload was counted), every
// further copy counts against the sender's quota, so share messages can't fill the disk past it.
func TestRepeatedLocalShareCharged(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	f := newFeat(t, nil)
	w := as(phonePeer, f.srv.uploadFile, "POST", "/api/files", "0123456789", map[string]string{nameHeader: "a.txt"})
	var fi model.FileInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &fi) != nil {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	share := model.ShareBody{Kind: "file", Name: fi.Name, FileID: fi.FileID, Via: "self1"}
	used := func() int64 {
		q := f.srv.quota()
		q.mu.Lock()
		defer q.mu.Unlock()
		var n int64
		for _, e := range q.entries {
			if e.dev == "phone1" {
				n += e.n
			}
		}
		return n
	}
	before := used()
	if _, err := f.srv.receiveFile(share, "phone1", ""); err != nil {
		t.Fatal(err)
	}
	if used() != before {
		t.Errorf("first copy charged: %d → %d", before, used())
	}
	if _, err := f.srv.receiveFile(share, "phone1", ""); err != nil {
		t.Fatal(err)
	}
	if used() != before+10 {
		t.Errorf("second copy not charged: %d → %d", before, used())
	}
	q := f.srv.quota()
	q.mu.Lock()
	q.entries = append(q.entries, &quotaEntry{dev: "phone1", at: f.now, n: quotaDevice})
	q.mu.Unlock()
	if _, err := f.srv.receiveFile(share, "phone1", ""); err == nil {
		t.Error("copy past the quota")
	}
}

// One device sends at most maxDeviceUploads files at once (the user at this PC: no limit); a finished one frees
// its slot.
func TestUploadSlotsPerDevice(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	f := newFeat(t, nil)
	q := f.srv.quota()
	var dones []func()
	for range maxDeviceUploads {
		done, ok := q.begin("phone1", true)
		if !ok {
			t.Fatal("slot refused below the cap")
		}
		dones = append(dones, done)
	}
	if w := as(phonePeer, f.srv.uploadFile, "POST", "/api/files", "x", map[string]string{nameHeader: "a.txt"}); w.Code != 429 {
		t.Fatalf("upload over the cap: %d %s", w.Code, w.Body)
	}
	if w := as(localPeer, f.srv.uploadFile, "POST", "/api/files", "x", map[string]string{nameHeader: "a.txt"}); w.Code != 200 {
		t.Fatalf("local upload: %d %s", w.Code, w.Body)
	}
	dones[0]()
	if w := as(phonePeer, f.srv.uploadFile, "POST", "/api/files", "x", map[string]string{nameHeader: "a.txt"}); w.Code != 200 {
		t.Fatalf("upload after a slot freed: %d %s", w.Code, w.Body)
	}
	q.mu.Lock()
	n := q.active["phone1"]
	q.mu.Unlock()
	if n != maxDeviceUploads-1 {
		t.Fatalf("active %d", n)
	}
}

// A trickling upload is cut once it falls below the minimum rate (no fixed 2 h hold), and frees its slot.
func TestSlowUploadCut(t *testing.T) {
	stubDisk(t, 100<<30, new([]string))
	f := newFeat(t, nil)
	oldG, oldR := shotGrace, shotMinRate
	shotGrace, shotMinRate = 100*time.Millisecond, 1<<20
	t.Cleanup(func() { shotGrace, shotMinRate = oldG, oldR })
	r := httptest.NewRequest("POST", "http://127.0.0.1:47800/api/files",
		&slowBody{data: []byte(strings.Repeat("x", 500)), tick: 20 * time.Millisecond})
	r.RemoteAddr = "100.64.1.2:50000"
	r.Header.Set(nameHeader, "slow.txt")
	r = r.WithContext(auth.WithPeer(r.Context(), phonePeer))
	w := httptest.NewRecorder()
	start := time.Now()
	f.srv.uploadFile(w, r)
	if w.Code != 408 || time.Since(start) > 5*time.Second {
		t.Fatalf("slow upload: %d %s after %v", w.Code, w.Body, time.Since(start))
	}
	q := f.srv.quota()
	q.mu.Lock()
	n := len(q.active)
	q.mu.Unlock()
	if n != 0 {
		t.Fatalf("slot still held: %d", n)
	}
}
