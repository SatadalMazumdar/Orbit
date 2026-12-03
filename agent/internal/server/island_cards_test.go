// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"sync"
	"testing"
	"time"

	"orbit/internal/platform"
)

// Cards reach the island in priority order, update by ID, expire by themselves, and a click runs the handler once.
func TestIslandCards(t *testing.T) {
	f := newFeat(t, nil)
	var mu sync.Mutex
	var cur []platform.IslandCard
	old := islandCardsSet
	islandCardsSet = func(c []platform.IslandCard) { mu.Lock(); cur = c; mu.Unlock() }
	t.Cleanup(func() { f.srv.HideCard("soon"); islandCardsSet = old })
	got := func() []platform.IslandCard { mu.Lock(); defer mu.Unlock(); return cur }
	ids := func() (out []string) {
		for _, c := range got() {
			out = append(out, c.ID)
		}
		return
	}
	var clicks []string
	f.srv.ShowCard(platform.IslandCard{ID: "job", Kind: "job", Title: "Build done"}, func(b string) { clicks = append(clicks, "job:"+b) })
	f.srv.ShowCard(platform.IslandCard{ID: "otp", Kind: "otp", Title: "Code", Text: "123456", Secret: true,
		Buttons: []platform.IslandButton{{ID: "copy", Label: "Copy", Primary: true}}}, func(b string) { clicks = append(clicks, "otp:"+b) })
	if s := ids(); len(s) != 2 || s[0] != "otp" || s[1] != "job" {
		t.Fatalf("order %v", s)
	}
	f.srv.ShowCard(platform.IslandCard{ID: "job", Kind: "job", Title: "Build failed"}, nil)
	if g := got(); g[1].Title != "Build failed" || len(g) != 2 {
		t.Fatalf("update %+v", g)
	}
	f.srv.cardClicked("otp", "copy")
	f.srv.cardClicked("otp", "copy") // gone: no second run
	if len(clicks) != 1 || clicks[0] != "otp:copy" || len(got()) != 1 {
		t.Fatalf("clicks %v cards %v", clicks, ids())
	}
	f.srv.ShowCard(platform.IslandCard{ID: "soon", Kind: "info", Until: time.Now().Add(30 * time.Millisecond)}, nil)
	waitUntil(t, func() bool { return len(f.srv.Cards()) == 1 })
	f.srv.HideCard("job")
	if len(got()) != 0 {
		t.Fatalf("after hide %v", ids())
	}
}
