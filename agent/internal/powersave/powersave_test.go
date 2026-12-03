// SPDX-License-Identifier: GPL-3.0-or-later

package powersave

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"orbit/internal/platform"
)

const (
	balanced  = "381b4222-f694-41f0-9685-ff5bb260df2e"
	ultimate  = "2d3885b5-9322-4c7e-9bfa-b1067e947a2c"
	modeBest  = "ded574b5-45a0-4f42-8737-46345c09c238"
	errPlan   = "set plan"
	errMode   = "set mode"
	errESW    = "write es"
	errNoAC   = "no ac"
	errGetMod = "get mode"
)

// machine is a fake powrprof: plans with energy saver values, the active plan and the power mode.
type machine struct {
	plans   map[string]*[2]uint32 // plan → [DC, AC] energy saver threshold
	active  string
	overlay string
	fail    map[string]bool
	calls   []string
}

func (m *machine) install(t *testing.T) {
	prev := sys
	t.Cleanup(func() { sys = prev })
	sys = api{
		activeScheme: func() (string, error) { return m.active, nil },
		setActiveScheme: func(s string) error {
			m.calls = append(m.calls, "plan "+s)
			if m.fail[errPlan] || m.plans[s] == nil {
				return errors.New("set plan failed")
			}
			m.active = s
			return nil
		},
		schemeExists: func(s string) bool { return m.plans[s] != nil },
		overlay: func() (string, error) {
			if m.fail[errGetMod] {
				return "", errors.New("no overlay")
			}
			return m.overlay, nil
		},
		setOverlay: func(o string) error {
			m.calls = append(m.calls, "mode "+o)
			if m.fail[errMode] {
				return errors.New("set mode failed")
			}
			m.overlay = o
			return nil
		},
		readES: func(s string, ac bool) (uint32, error) {
			if ac && m.fail[errNoAC] {
				return 0, errors.New("not found")
			}
			return m.plans[s][idx(ac)], nil
		},
		writeES: func(s string, ac bool, v uint32) error {
			m.calls = append(m.calls, "es "+s)
			if m.fail[errESW] || (ac && m.fail[errNoAC]) {
				return errors.New("write failed")
			}
			m.plans[s][idx(ac)] = v
			return nil
		},
	}
}

func idx(ac bool) int {
	if ac {
		return 1
	}
	return 0
}

func newMachine() *machine {
	return &machine{plans: map[string]*[2]uint32{balanced: {30, 0}, PlanPowerSaver: {20, 5}, ultimate: {10, 0}},
		active: balanced, overlay: modeBest, fail: map[string]bool{}}
}

func (m *machine) snapshot() string {
	b, _ := json.Marshal(struct {
		P map[string]*[2]uint32
		A string
		O string
	}{m.plans, m.active, m.overlay})
	return string(b)
}

func newSaver(t *testing.T) *Saver { return &Saver{Path: filepath.Join(t.TempDir(), "powersave.json")} }

func TestOnOffRestoresExactly(t *testing.T) {
	m := newMachine()
	m.install(t)
	before := m.snapshot()
	s := newSaver(t)
	if s.Active() {
		t.Fatal("active before On")
	}
	failed, err := s.On()
	if err != nil || len(failed) != 0 {
		t.Fatalf("On: %v %v", failed, err)
	}
	if m.active != PlanPowerSaver || m.overlay != OverlayBestEfficiency || *m.plans[PlanPowerSaver] != [2]uint32{ESAlways, ESAlways} {
		t.Fatalf("not applied: %s", m.snapshot())
	}
	if *m.plans[balanced] != [2]uint32{30, 0} {
		t.Fatalf("the previous plan must stay untouched: %v", *m.plans[balanced])
	}
	// The overlay is set after the plan (re-)apply, which could reset it.
	if last := m.calls[len(m.calls)-1]; last != "mode "+OverlayBestEfficiency {
		t.Fatalf("calls = %v", m.calls)
	}
	if !s.Active() {
		t.Fatal("not active after On")
	}
	var st State
	b, _ := os.ReadFile(s.Path)
	if json.Unmarshal(b, &st) != nil || st.Scheme != balanced || st.Overlay != modeBest || st.ESScheme != PlanPowerSaver || *st.DC != 20 || *st.AC != 5 {
		t.Fatalf("state file = %s", b)
	}

	// A restart: a new Saver on the same file still knows it is on and restores.
	s2 := &Saver{Path: s.Path}
	if !s2.Active() {
		t.Fatal("state lost across restart")
	}
	failed, err = s2.Off()
	if err != nil || len(failed) != 0 {
		t.Fatalf("Off: %v %v", failed, err)
	}
	if got := m.snapshot(); got != before {
		t.Fatalf("not restored:\n got %s\nwant %s", got, before)
	}
	if s2.Active() {
		t.Fatal("still active after Off")
	}
}

func TestOnTwiceKeepsOriginal(t *testing.T) {
	m := newMachine()
	m.install(t)
	before := m.snapshot()
	s := newSaver(t)
	if _, err := s.On(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.On(); err != nil { // must not save the saver values as "previous"
		t.Fatal(err)
	}
	if _, err := s.Off(); err != nil {
		t.Fatal(err)
	}
	if got := m.snapshot(); got != before {
		t.Fatalf("not restored:\n got %s\nwant %s", got, before)
	}
}

func TestNoPowerSaverPlanKeepsCurrent(t *testing.T) {
	m := newMachine()
	delete(m.plans, PlanPowerSaver)
	m.active = ultimate
	m.install(t)
	before := m.snapshot()
	s := newSaver(t)
	failed, err := s.On()
	if err != nil || len(failed) != 0 {
		t.Fatalf("On: %v %v", failed, err)
	}
	if m.active != ultimate || *m.plans[ultimate] != [2]uint32{ESAlways, ESAlways} || m.overlay != OverlayBestEfficiency {
		t.Fatalf("not applied on the current plan: %s", m.snapshot())
	}
	if _, err := s.Off(); err != nil {
		t.Fatal(err)
	}
	if got := m.snapshot(); got != before {
		t.Fatalf("not restored:\n got %s\nwant %s", got, before)
	}
}

func TestPartialFailures(t *testing.T) {
	m := newMachine()
	m.fail[errMode] = true
	m.install(t)
	s := newSaver(t)
	failed, err := s.On()
	if err != nil || !slices.Equal(failed, []string{PartMode}) {
		t.Fatalf("On: %v %v", failed, err)
	}
	if m.active != PlanPowerSaver || m.plans[PlanPowerSaver][0] != ESAlways {
		t.Fatalf("the other parts must still apply: %s", m.snapshot())
	}
	failed, err = s.Off()
	if err != nil || !slices.Equal(failed, []string{PartMode}) {
		t.Fatalf("Off: %v %v", failed, err)
	}
	if m.active != balanced || *m.plans[PlanPowerSaver] != [2]uint32{20, 5} || s.Active() {
		t.Fatalf("not restored: %s", m.snapshot())
	}
}

func TestNoACValueIsSkippedSilently(t *testing.T) {
	m := newMachine()
	m.fail[errNoAC] = true
	m.install(t)
	s := newSaver(t)
	failed, err := s.On()
	if err != nil || len(failed) != 0 {
		t.Fatalf("On: %v %v", failed, err)
	}
	if m.plans[PlanPowerSaver][0] != ESAlways {
		t.Fatalf("DC not applied: %s", m.snapshot())
	}
	n := 0
	for _, c := range m.calls {
		if c == "es "+PlanPowerSaver {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("only the DC value may be written: %v", m.calls)
	}
}

func TestOverlayUnreadableLeavesModeAlone(t *testing.T) {
	m := newMachine()
	m.fail[errGetMod] = true
	m.install(t)
	s := newSaver(t)
	failed, err := s.On()
	if err != nil || !slices.Equal(failed, []string{PartMode}) {
		t.Fatalf("On: %v %v", failed, err)
	}
	if m.overlay != modeBest {
		t.Fatal("a mode that can't be restored must not be changed")
	}
	if _, err := s.Off(); err != nil {
		t.Fatal(err)
	}
	if m.overlay != modeBest || m.active != balanced {
		t.Fatalf("after off: %s", m.snapshot())
	}
}

func TestNothingChangedRemovesState(t *testing.T) {
	m := newMachine()
	m.fail[errPlan], m.fail[errMode], m.fail[errESW] = true, true, true
	m.install(t)
	s := newSaver(t)
	failed, err := s.On()
	if err == nil || len(failed) != 3 {
		t.Fatalf("On: %v %v", failed, err)
	}
	if s.Active() {
		t.Fatal("state kept although nothing changed")
	}
}

func TestOffWhenOffAndUnsupported(t *testing.T) {
	m := newMachine()
	m.install(t)
	before := m.snapshot()
	s := newSaver(t)
	if failed, err := s.Off(); err != nil || failed != nil || m.snapshot() != before || len(m.calls) != 0 {
		t.Fatalf("Off when off: %v %v %v", failed, err, m.calls)
	}
	sys = api{}
	if _, err := s.On(); !errors.Is(err, platform.ErrUnsupported) {
		t.Fatalf("On unsupported: %v", err)
	}
}
