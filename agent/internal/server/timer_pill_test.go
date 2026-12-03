package server

import (
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
)

// The timer pill (docs/SYNC.md 2d): the running timer that ends first, else a paused one, else focus.
func TestTimerPill(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	tea := model.Timer{ID: "a", Label: "Tea", Minutes: 10, State: model.TimerRunning, Ends: now.Add(8 * time.Minute)}
	egg := model.Timer{ID: "b", Label: "Egg", Minutes: 5, State: model.TimerRunning, Ends: now.Add(3 * time.Minute)}
	pomo := model.Timer{ID: "c", Minutes: 25, Pomodoro: true, State: model.TimerRunning, Ends: now.Add(20 * time.Minute)}
	held := model.Timer{ID: "d", Label: "Bread", Minutes: 30, State: model.TimerPaused, Left: int64(12 * time.Minute / time.Millisecond)}
	done := model.Timer{ID: "e", Label: "Done", Minutes: 1, State: model.TimerDone, Ends: now.Add(-time.Second)}

	if p := timerPill(nil, false, now); p != nil {
		t.Fatalf("nothing runs: %+v", p)
	}
	if p := timerPill([]model.Timer{done}, false, now); p != nil {
		t.Fatalf("a finished timer has its card, not the pill: %+v", p)
	}
	p := timerPill([]model.Timer{tea, egg, held}, false, now)
	if p == nil || p.Title != "Egg" || !p.Ends.Equal(egg.Ends) || p.Icon != "timer" || p.Accent != "" {
		t.Fatalf("the running timer that ends first: %+v", p)
	}
	if p := timerPill([]model.Timer{pomo}, false, now); p == nil || p.Accent != "live" || p.Title != "Focus 1/4" {
		t.Fatalf("a Pomodoro's focus phase is live: %+v", p)
	}
	p = timerPill([]model.Timer{held}, false, now)
	if p == nil || p.Icon != "pause" || p.Text != "12:00" || !p.Ends.IsZero() {
		t.Fatalf("a paused timer shows its time left: %+v", p)
	}
	p = timerPill(nil, true, now)
	if p == nil || p.Icon != "focus" || p.Text != "Focus" || p.Accent != "live" {
		t.Fatalf("focus without a timer: %+v", p)
	}
}

func TestTimerPillSetting(t *testing.T) {
	now := time.Now()
	on := true
	off := false
	for _, c := range []struct {
		v    *bool
		want bool
	}{{nil, true}, {&on, true}, {&off, false}} {
		if got := islandPrefs(config.Island{Media: true, TimerPill: c.v}, now).Mini; got != c.want {
			t.Errorf("island.timerPill %v: Mini %v, want %v", c.v, got, c.want)
		}
	}
}
