// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"orbit/internal/auth"
	"orbit/internal/platform"
)

func TestMigrateDropsKey(t *testing.T) {
	old, nu := filepath.Join(t.TempDir(), "Roaming", "Orbit"), filepath.Join(t.TempDir(), "Local", "Orbit")
	os.MkdirAll(old, 0o700)
	os.WriteFile(filepath.Join(old, "config.json"), []byte(`{"id":"0123456789abcdef","name":"Desk","key":"ABCDE-FGHJK-LMNPQ-RSTUV","allowLan":true,"port":17800}`), 0o600)
	os.WriteFile(filepath.Join(old, "reports.json"), []byte(`{}`), 0o600)
	if err := Migrate(old, nu); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old directory left behind")
	}
	if _, err := os.Stat(filepath.Join(nu, "reports.json")); err != nil {
		t.Fatal("reports not moved")
	}
	s, created, err := Load(filepath.Join(nu, "config.json"))
	if err != nil || created || s.ID() != "0123456789abcdef" || s.Name() != "Desk" {
		t.Fatalf("load migrated: %v %v", created, err)
	}
	data, _ := os.ReadFile(filepath.Join(nu, "config.json"))
	if regexp.MustCompile(`"key"|allowLan|ABCDE`).Match(data) {
		t.Fatalf("network key survived: %s", data)
	}
	// a second run with a config already in place doesn't touch anything
	os.MkdirAll(old, 0o700)
	os.WriteFile(filepath.Join(old, "config.json"), []byte(`{"id":"other"}`), 0o600)
	if err := Migrate(old, nu); err != nil || s.ID() != "0123456789abcdef" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(old, "config.json")); err != nil {
		t.Fatal("migrated twice")
	}
}

func TestDevicePermsFilled(t *testing.T) {
	s := Memory(Config{Devices: []Device{{ID: "p1", Kind: "phone", Perms: map[string]auth.Decision{"power": "deny", "bogus": "allow", "ring": "maybe"}},
		{ID: "pc2", Kind: "pc"}}})
	c := s.Get()
	p, _ := c.Device("p1")
	if p.Perms["power"] != auth.Deny || p.Perms["ring"] != auth.Allow || p.Perms["relay"] != auth.Deny || p.Perms["screen_view"] != auth.Ask {
		t.Fatalf("phone perms %v", p.Perms)
	}
	if _, has := p.Perms["bogus"]; has {
		t.Fatal("unknown perm kept")
	}
	pc, _ := c.Device("pc2")
	if pc.Perms["relay"] != auth.Allow || pc.Perms["screen_control"] != auth.Ask || !pc.Agent() || p.Agent() {
		t.Fatalf("pc perms %v", pc.Perms)
	}
	c.Devices[0].Perms["power"] = auth.Allow
	if d, _ := s.Get().Device("p1"); d.Perms["power"] != auth.Deny {
		t.Fatal("Get leaked device perms")
	}
}

func TestLoadCreatesAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	s, created, err := Load(path)
	if err != nil || !created {
		t.Fatalf("Load: created=%v err=%v", created, err)
	}
	c := s.Get()
	if len(c.ID) != 16 || c.Port != 17800 || !c.Autostart || c.Name == "" {
		t.Fatalf("defaults not filled: %+v", c)
	}
	if c.Kind != "pc" && c.Kind != "laptop" {
		t.Fatalf("kind %q", c.Kind)
	}

	s2, created, err := Load(path)
	if err != nil || created {
		t.Fatalf("reload: created=%v err=%v", created, err)
	}
	if s2.Get().ID != c.ID {
		t.Fatal("reload changed identity")
	}

	if _, err := s2.Update(func(c *Config) error { c.Name = "Desk"; c.Overrides["x"] = Override{Hidden: true}; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Update(func(c *Config) error { c.Name = "nope"; return errors.New("abort") }); err == nil {
		t.Fatal("expected abort")
	}
	got, err := Read(path)
	if err != nil || got.Name != "Desk" || !got.Overrides["x"].Hidden {
		t.Fatalf("Read after update: %+v %v", got, err)
	}
	if s2.Name() != "Desk" {
		t.Fatal("aborted update leaked")
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestGetIsDeepCopy(t *testing.T) {
	s := Memory(Config{Commands: []Command{{ID: "a", Args: []string{"x"}}}})
	c := s.Get()
	c.Commands[0].Args[0] = "changed"
	c.Overrides["y"] = Override{Name: "n"}
	if s.Get().Commands[0].Args[0] != "x" || len(s.Get().Overrides) != 0 {
		t.Fatal("Get leaked internal state")
	}
}

// Bluetooth is on by default (v2.7): configs of older versions are migrated once, a choice made since stays.
func TestBluetoothDefault(t *testing.T) {
	for _, tc := range []struct {
		name, file   string
		want, notice bool // notice: the migration flipped an old false to on
	}{
		{"new install", "", true, false},
		{"no key (before v2.2)", `{"id":"0123456789abcdef","name":"Desk"}`, true, false},
		{"v2.2-2.6 default false", `{"id":"0123456789abcdef","name":"Desk","bluetooth":{"enabled":false}}`, true, true},
		{"v2.2-2.6 turned on", `{"id":"0123456789abcdef","name":"Desk","bluetooth":{"enabled":true}}`, true, false},
		{"chosen off", `{"id":"0123456789abcdef","name":"Desk","bluetooth":{"enabled":false,"userSet":true}}`, false, false},
		{"off after migration", `{"id":"0123456789abcdef","name":"Desk","bluetooth":{"enabled":false,"userSet":false}}`, false, false},
		{"chosen on", `{"id":"0123456789abcdef","name":"Desk","bluetooth":{"enabled":true,"userSet":true}}`, true, false},
		{"null", `{"id":"0123456789abcdef","name":"Desk","bluetooth":null}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if tc.file != "" {
				os.WriteFile(path, []byte(tc.file), 0o600)
			}
			if c, err := Read(path); tc.file != "" && (err != nil || c.Bluetooth.Enabled != tc.want) {
				t.Fatalf("Read: enabled %v, want %v (%v)", c.Bluetooth.Enabled, tc.want, err)
			}
			s, _, err := Load(path)
			if b := s.Get().Bluetooth; err != nil || b.Enabled != tc.want || b.Notice != tc.notice {
				t.Fatalf("Load: %+v, want enabled %v notice %v (%v)", b, tc.want, tc.notice, err)
			}
			// migrated once: the file now has "userSet", and loading it again keeps the value and the notice
			data, _ := os.ReadFile(path)
			if !regexp.MustCompile(`"userSet"`).Match(data) {
				t.Fatalf("userSet not persisted: %s", data)
			}
			s2, _, _ := Load(path)
			if b := s2.Get().Bluetooth; b.Enabled != tc.want || b.Notice != tc.notice {
				t.Fatalf("second load changed it: %+v", b)
			}
		})
	}
	// turned off in the dashboard after the migration: stays off
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk"}`), 0o600)
	s, _, _ := Load(path)
	s.Update(func(c *Config) error { c.Bluetooth = Bluetooth{Enabled: false, UserSet: true}; return nil })
	if s2, _, _ := Load(path); s2.Get().Bluetooth.Enabled {
		t.Fatal("user's off was migrated away")
	}
}

// Modules (v3): a fresh install has only remote on; a v2 config turns on what it was using, once; labs never
// migrate on; lanAuto defaults on.
func TestModulesAndLabs(t *testing.T) {
	const phone = `"devices":[{"id":"ph","name":"S24","kind":"phone","nodeId":"n","tokenHash":"h","perms":{}}]`
	for _, tc := range []struct {
		name, file string
		want       Modules
	}{
		{"new install", "", Modules{Remote: true}},
		{"v2 without phones", `{"id":"0123456789abcdef","name":"Desk","screen":true}`, Modules{Remote: true}},
		{"v2 with a phone", `{"id":"0123456789abcdef","name":"Desk",` + phone + `}`, Modules{Calls: true, Notifications: true, Remote: true}},
		{"v2 phone, toasts and call link off", `{"id":"0123456789abcdef","name":"Desk","notify":false,"callReady":false,` + phone + `}`,
			Modules{Remote: true}},
		{"v3 choice", `{"id":"0123456789abcdef","name":"Desk","modules":{"calls":false,"notifications":true,"remote":false},` + phone + `}`,
			Modules{Notifications: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if tc.file != "" {
				os.WriteFile(path, []byte(tc.file), 0o600)
				if c, err := Read(path); err != nil || c.Modules != tc.want {
					t.Fatalf("Read: %+v, want %+v (%v)", c.Modules, tc.want, err)
				}
			}
			s, _, err := Load(path)
			if c := s.Get(); err != nil || c.Modules != tc.want || c.Labs.Screen || !c.LANAuto {
				t.Fatalf("Load: %+v labs %+v lanAuto %v, want %+v (%v)", c.Modules, c.Labs, c.LANAuto, tc.want, err)
			}
			// persisted: a later edit (say, unpairing the phone) doesn't re-run the migration
			s.Update(func(c *Config) error { c.Devices = nil; return nil })
			if s2, _, _ := Load(path); s2.Get().Modules != tc.want {
				t.Fatalf("second load: %+v", s2.Get().Modules)
			}
		})
	}
	if m := Memory(Config{}).Get().Modules; m != (Modules{true, true, true}) {
		t.Fatalf("in-memory default %+v", m)
	}
	if !(Modules{Calls: true}).On("calls") || (Modules{Calls: true}).On("bogus") || (Modules{}).On("remote") {
		t.Fatal("On")
	}
}

func TestWatch(t *testing.T) {
	s := Memory(Config{Name: "A"})
	var got []string
	s.Watch(func(old, new Config) { got = append(got, old.Name+">"+new.Name) })
	s.Update(func(c *Config) error { c.Name = "B"; return nil })
	s.Update(func(c *Config) error { c.Name = "C"; return errors.New("abort") })
	if len(got) != 1 || got[0] != "A>B" {
		t.Fatalf("watch %v", got)
	}
}

// TestIslandAndSync: docs/SYNC.md 1 — defaults for old and new configs, validation, deep copies and the helpers
// the island window uses.
func TestIslandAndSync(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	// a config from before the island: island on, this PC included, sync off
	os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk","modules":{"remote":true}}`), 0o600)
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Get()
	if !c.Island.Media || !c.Island.ThisPC || c.Island.SnoozeUntil != nil || c.Island.Pos != nil ||
		c.Island.SnoozedDevices == nil || c.Sync.Media || c.Sync.DND || c.Island.Opening != "swell" ||
		c.Island.Side != "center" {
		t.Fatalf("defaults: %+v %+v", c.Island, c.Sync)
	}
	// a partial island keeps the other defaults; bad values are repaired
	os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk","island":{"thisPc":false,
		"snoozedDevices":["a","a"," ",""],"pos":{"monitor":"m","x":2,"y":0},"opening":"glow","side":"top"},"sync":{"media":true}}`), 0o600)
	if s, _, err = Load(path); err != nil {
		t.Fatal(err)
	}
	c = s.Get()
	if !c.Island.Media || c.Island.ThisPC || len(c.Island.SnoozedDevices) != 1 || c.Island.Pos != nil || !c.Sync.Media ||
		c.Island.Opening != "swell" || c.Island.Side != "center" {
		t.Fatalf("partial: %+v %+v", c.Island, c.Sync)
	}
	if m := Memory(Config{}).Get(); !m.Island.Media || !m.Island.ThisPC || m.Island.Opening != "swell" || m.Island.Side != "center" {
		t.Fatalf("memory defaults %+v", m.Island)
	}

	// a valid side is kept
	sidePath := filepath.Join(dir, "side.json")
	os.WriteFile(sidePath, []byte(`{"id":"0123456789abcdef","name":"Desk","island":{"side":"left"}}`), 0o600)
	if ss, _, err := Load(sidePath); err != nil {
		t.Fatal(err)
	} else if i := ss.Get().Island; i.Side != "left" || i.Opening != "swell" || !i.Media {
		t.Fatalf("side left: %+v", i)
	}
	if m := Memory(Config{Island: Island{Side: "right"}}).Get(); m.Island.Side != "right" {
		t.Fatalf("memory side %+v", m.Island)
	}
	for _, side := range []string{"center", "left", "right"} {
		if !ValidSide(side) {
			t.Errorf("%q invalid", side)
		}
	}
	for _, side := range []string{"", "Left", "top", "centre"} {
		if ValidSide(side) {
			t.Errorf("%q valid", side)
		}
	}

	until := time.Date(2026, 11, 4, 14, 30, 0, 0, time.UTC)
	if _, err := s.SnoozeIsland(until); err != nil {
		t.Fatal(err)
	}
	s.SetIslandPos(&IslandPos{Monitor: `\\.\DISPLAY2`, X: 0.5, Y: 0.02})
	s.HideIslandFor("android-1", true)
	s.HideIslandFor("android-1", true)
	c = s.Get()
	if !c.Island.Snoozed(until.Add(-time.Minute)) || c.Island.Snoozed(until) || c.Island.Pos == nil ||
		c.Island.Pos.Monitor != `\\.\DISPLAY2` || !c.Island.HiddenFor("android-1") || len(c.Island.SnoozedDevices) != 2 {
		t.Fatalf("helpers: %+v", c.Island)
	}
	// Get is a deep copy
	*c.Island.SnoozeUntil = time.Time{}
	c.Island.Pos.X = 0.9
	c.Island.SnoozedDevices[0] = "x"
	if d := s.Get(); d.Island.SnoozeUntil.IsZero() || d.Island.Pos.X != 0.5 || d.Island.SnoozedDevices[0] == "x" {
		t.Fatal("island shared with the store")
	}
	s.SnoozeIsland(time.Time{})
	s.SetIslandPos(nil)
	s.HideIslandFor("android-1", false)
	if c = s.Get(); c.Island.SnoozeUntil != nil || c.Island.Pos != nil || c.Island.HiddenFor("android-1") {
		t.Fatalf("undo: %+v", c.Island)
	}
	// persisted
	r, err := Read(path)
	if err != nil || len(r.Island.SnoozedDevices) != 1 || r.Island.ThisPC {
		t.Fatalf("read back %+v %v", r.Island, err)
	}
}

// TestPackageLANPort: the Microsoft Store package's home network firewall rules open the default LAN port.
func TestPackageLANPort(t *testing.T) {
	if DefaultLANPort != platform.PackageLANPort {
		t.Fatalf("DefaultLANPort %d, platform.PackageLANPort %d", DefaultLANPort, platform.PackageLANPort)
	}
}

// A config from 4.2–4.7 with "extensions" loads: the entry of Orbit's MCP server becomes AgentLink (agents stay
// allowed), every other extension and the key itself are gone after the load.
func TestExtensionsDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk","port":17800,"extensions":[
		{"id":"dev.forge","kind":"service","enabled":true,"manifest":{"id":"dev.forge","name":"Forge"},"permissions":["notify"],"token":"`+hash[:63]+`f"},
		{"id":"orbit-mcp","kind":"service","enabled":true,"manifest":{"id":"orbit-mcp","name":"AI agents (MCP)"},"permissions":["notify"],"token":"`+hash+`","addedAt":"2026-10-01T10:00:00Z"}]}`), 0o600)
	s, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	l := s.Get().AgentLink
	if l == nil || l.Token != hash || l.AddedAt.IsZero() {
		t.Fatalf("agent link: %+v", l)
	}
	b, _ := os.ReadFile(path)
	if regexp.MustCompile(`"extensions"|dev\.forge`).Match(b) {
		t.Fatalf("extensions kept: %s", b)
	}
	if s2, _, _ := Load(path); s2.Get().AgentLink == nil || s2.Get().AgentLink.Token != hash {
		t.Fatal("agent link lost on the next load")
	}
	// a disabled or unusable entry doesn't carry over
	os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk","extensions":[{"id":"orbit-mcp","kind":"service","enabled":false,"token":"`+hash+`"}]}`), 0o600)
	if s, _, _ := Load(path); s.Get().AgentLink != nil {
		t.Fatal("a disabled extension became the agent link")
	}
	os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk","extensions":"garbage"}`), 0o600)
	if _, _, err := Load(path); err != nil {
		t.Fatalf("extensions of the wrong type: %v", err)
	}
}

// island.layout, batteryRing, floatShortcuts (docs/SYNC.md 2a, 2e): "" / nil mean minimal and on; an unknown layout
// is dropped back to the default.
func TestIslandLayout(t *testing.T) {
	var i Island
	if i.LayoutName() != "minimal" || !i.BatteryRingOn() || !i.FloatShortcutsOn() {
		t.Fatalf("defaults: %q %v %v", i.LayoutName(), i.BatteryRingOn(), i.FloatShortcutsOn())
	}
	for _, l := range []string{"minimal", "compact", "classic"} {
		if !ValidLayout(l) {
			t.Fatalf("%s invalid", l)
		}
	}
	i.Layout = "huge"
	if i.LayoutName() != "minimal" || !i.fix() || i.Layout != "" {
		t.Fatalf("unknown layout kept: %q", i.Layout)
	}
	off := false
	i.Layout, i.BatteryRing, i.FloatShortcuts = "classic", &off, &off
	c := Config{Island: i}
	cl := c.clone()
	*c.Island.BatteryRing = true
	if cl.Island.LayoutName() != "classic" || cl.Island.BatteryRingOn() || cl.Island.FloatShortcutsOn() {
		t.Fatalf("clone: %+v", cl.Island)
	}

	// where the ring shows (island.batteryRingAt): the taskbar by default (4.9); batteryRing false is off wherever it
	// points; an unknown place is the taskbar
	var j Island
	if j.BatteryRingPlace() != RingTaskbar {
		t.Fatalf("default place %q", j.BatteryRingPlace())
	}
	j.fix() // the other defaults
	j.BatteryRingAt = RingIsland
	if j.BatteryRingPlace() != RingIsland || j.fix() {
		t.Fatalf("island: %q", j.BatteryRingPlace())
	}
	no := false
	j.BatteryRing = &no
	if j.BatteryRingPlace() != RingOff || j.BatteryRingAt != RingIsland {
		t.Fatal("off forgets the place, or isn't off")
	}
	on := true
	j.BatteryRing = &on
	if j.BatteryRingPlace() != RingIsland {
		t.Fatal("back on: not where it was")
	}
	j.BatteryRingAt = "tray"
	if !j.fix() || j.BatteryRingAt != RingTaskbar || j.BatteryRingPlace() != RingTaskbar {
		t.Fatalf("unknown place kept: %q", j.BatteryRingAt)
	}
	if !ValidRingPlace("island") || !ValidRingPlace("taskbar") || ValidRingPlace("off") || ValidRingPlace("") {
		t.Fatal("ValidRingPlace")
	}
}

// 4.9: the battery ring moves to the taskbar for configs without island.batteryRingAt, and on Windows the bar and
// the song pop-up go off with it (quietIsland) — once; a config that has batteryRingAt keeps everything.
func TestMigrateRingTaskbar(t *testing.T) {
	defer func(q bool) { quietIsland = q }(quietIsland)
	for _, q := range []bool{true, false} {
		quietIsland = q
		path := filepath.Join(t.TempDir(), "config.json")
		os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk","island":{"media":true,"bar":true,"popUp":true,"reveal":true,"batteryRing":true}}`), 0o600)
		s, _, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		i := s.Get().Island
		if i.BatteryRingPlace() != RingTaskbar || i.Bar == q || i.PopUp == q || !i.Reveal {
			t.Fatalf("quiet %v: migrated %+v", q, i)
		}
		if data, _ := os.ReadFile(path); !strings.Contains(strings.ReplaceAll(string(data), " ", ""), `"batteryRingAt":"taskbar"`) {
			t.Fatalf("not stored: %s", data)
		}
		s.Update(func(c *Config) error { c.Island.Bar, c.Island.PopUp = true, true; return nil }) // turned back on
		if s, _, _ = Load(path); !s.Get().Island.Bar || !s.Get().Island.PopUp {
			t.Fatal("the migration ran again")
		}
		// a config that chose the island keeps it
		os.WriteFile(path, []byte(`{"id":"0123456789abcdef","name":"Desk","island":{"bar":true,"popUp":true,"batteryRingAt":"island"}}`), 0o600)
		if s, _, _ = Load(path); s.Get().Island.BatteryRingPlace() != RingIsland || !s.Get().Island.Bar || !s.Get().Island.PopUp {
			t.Fatalf("chosen place lost: %+v", s.Get().Island)
		}
		// a new install: the defaults
		path = filepath.Join(t.TempDir(), "config.json")
		if s, _, _ = Load(path); s.Get().Island.BatteryRingPlace() != RingTaskbar || s.Get().Island.Bar == q || s.Get().Island.PopUp == q {
			t.Fatalf("quiet %v: new install %+v", q, s.Get().Island)
		}
	}
}
