package platform

import (
	"testing"
	"time"
)

// The timer pill (docs/SYNC.md 2d): while a timer runs or focus is on, the tucked-away island stays a small pill with
// the time left, on both islands, unless island.timerPill is off.
func TestTimerPillPhase(t *testing.T) {
	t0 := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	timer := []IslandCard{{ID: "timer:a", Kind: "timer", Title: "Tea", Ends: at(10 * time.Minute)}}
	prefs := IslandPrefs{On: true, PopUp: true, Reveal: true, Bar: true, HideAfter: 5 * time.Second, Mini: true}

	for _, mac := range []bool{false, true} {
		m := mediaMachine{mac: mac}
		m.setPrefs(prefs)
		m.feedCards(at(0), timer)
		m.feedMini(true)
		if p := m.phase(at(time.Second)); p != phaseExpanded {
			t.Fatalf("mac %v: the timer's card peeks first: phase %d", mac, p)
		}
		if p := m.phase(at(6 * time.Second)); p != phaseMini {
			t.Fatalf("mac %v: after the peek the timer pill stays: phase %d, want %d", mac, p, phaseMini)
		}
		if !m.wantWindow(at(6 * time.Second)) {
			t.Fatalf("mac %v: the pill needs the window", mac)
		}
		m.pointer(at(7*time.Second), true)
		if p := m.phase(at(7 * time.Second)); p != phaseExpanded {
			t.Fatalf("mac %v: the mouse on the pill opens the island: phase %d", mac, p)
		}
		m.pointer(at(8*time.Second), false)
		if p := m.phase(at(10 * time.Second)); p != phaseMini {
			t.Fatalf("mac %v: back to the pill after the stay: phase %d", mac, p)
		}
		m.dismiss() // × on the open card: the pill stays (the timer still runs)
		if p := m.phase(at(11 * time.Second)); p != phaseMini {
			t.Fatalf("mac %v: × keeps the pill: phase %d", mac, p)
		}
		m.setQuiet(true)
		if p := m.phase(at(12 * time.Second)); p != phaseHidden {
			t.Fatalf("mac %v: no pill over a full-screen app: phase %d", mac, p)
		}
		m.setQuiet(false)
		off := prefs
		off.Mini = false
		m.setPrefs(off)
		if p := m.phase(at(13 * time.Second)); p == phaseMini {
			t.Fatalf("mac %v: island.timerPill off: no pill", mac)
		}
		m.setPrefs(prefs)
		m.feedMini(false)
		m.feedCards(at(14*time.Second), nil)
		want := phaseBar
		if mac {
			want = phaseHidden
		}
		if p := m.phase(at(14 * time.Second)); p != want {
			t.Fatalf("mac %v: the timer ended: phase %d, want %d", mac, p, want)
		}
	}

	// the pill beats the compact pill (Hide after: Never, something plays); on the Mac a sign-in code's wings beat it
	m := mediaMachine{mac: true}
	m.setPrefs(IslandPrefs{On: true, PopUp: true, Reveal: true, Mini: true})
	m.feed(at(0), &MediaIslandItem{Title: "Song", Playing: true, Start: 1})
	m.feedMini(true)
	if p := m.phase(at(7 * time.Second)); p != phaseMini {
		t.Fatalf("a timer runs while something plays: phase %d, want the pill", p)
	}
	m.feedCards(at(8*time.Second), []IslandCard{{ID: "otp", Kind: "otp", Title: "Code"}})
	if p := m.phase(at(20 * time.Second)); p != phaseWaiting {
		t.Fatalf("a waiting code goes before the pill on the Mac: phase %d", p)
	}
}

func TestTimerPillText(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		m    IslandMini
		want string
	}{
		{IslandMini{Ends: now.Add(12*time.Minute + 34*time.Second), Text: "0:00"}, "12:34"},
		{IslandMini{Ends: now.Add(time.Hour + 2*time.Minute + 3*time.Second)}, "1:02:03"},
		{IslandMini{Ends: now.Add(-time.Second), Text: "0:00"}, "0:00"},
		{IslandMini{Text: "12:00"}, "12:00"},
		{IslandMini{Text: "Focus"}, "Focus"},
		{IslandMini{}, "0:00"},
	} {
		if got := miniText(c.m, now); got != c.want {
			t.Errorf("miniText(%+v) = %q, want %q", c.m, got, c.want)
		}
	}
	if d := miniNextTick(&IslandMini{Ends: now.Add(1500 * time.Millisecond)}, now); d <= 0 || d > time.Second {
		t.Errorf("a counting pill ticks within a second: %v", d)
	}
	if d := miniNextTick(&IslandMini{Text: "Focus"}, now); d != 0 {
		t.Errorf("a pill without a countdown doesn't tick: %v", d)
	}
	if d := miniNextTick(nil, now); d != 0 {
		t.Errorf("no pill: %v", d)
	}
}
