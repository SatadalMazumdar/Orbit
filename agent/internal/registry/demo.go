// SPDX-License-Identifier: GPL-3.0-or-later

package registry

import (
	"image/color"
	"sync"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
	"orbit/internal/tailscale"
)

// DemoConfig is the in-memory config of --demo mode ("Desk PC" plus a manual "Old PC", paired with Pixel 8, Q
// and Laptop). The token hashes are random (no known token) and demo refuses every remote caller anyway.
func DemoConfig() config.Config {
	now := time.Now().UTC()
	perms := func(kind string, set map[string]auth.Decision) map[string]auth.Decision {
		m := auth.DefaultPerms(kind)
		for p, d := range set {
			m[p] = d
		}
		return m
	}
	paired := func(id, name, kind, os, node, host string, age time.Duration, set map[string]auth.Decision) config.Device {
		d := config.Device{ID: id, Name: name, Kind: kind, OS: os, NodeID: node, TokenHash: auth.HashToken(auth.NewToken()),
			Perms: perms(kind, set), PairedAt: now.Add(-age), Host: host}
		if auth.IsPC(kind) {
			d.OutToken, d.Port = "demo", model.DefaultPort // "paired both ways"; demo never forwards to it
		}
		return d
	}
	return config.Config{ID: "a1b2c3d4e5f60718", Name: "Desk PC", Kind: "pc", Port: model.DefaultPort, Autostart: true, Screen: true,
		Labs: config.Labs{Screen: true}, // the demo shows everything

		Devices: []config.Device{
			paired("android-3f2a9c71d0e4b5a6", "Pixel 8", "phone", "android", "nPIXEL1CNTRL", "100.64.100.5", 47*24*time.Hour,
				map[string]auth.Decision{auth.PermScreenView: auth.Allow}),
			paired("5e6f7a8b9c0d1e2f", "Laptop", "laptop", "windows", "nLAPTOP1CNTRL", "100.64.100.42", 112*24*time.Hour,
				map[string]auth.Decision{auth.PermScreenView: auth.Allow}),
			paired("android-9b1c4e7f20a35d68", "Q", "phone", "android", "nQ1CNTRL", "100.64.100.91", 9*24*time.Hour,
				map[string]auth.Decision{auth.PermTelephony: auth.Ask, auth.PermFiles: auth.Ask, auth.PermLocation: auth.Deny,
					auth.PermScreenControl: auth.Deny}),
		},
		Manual: []config.Manual{{ID: "m:0a1b2c3d", Name: "Old PC", Host: "192.168.1.50", Kind: "pc",
			MAC: "1C:00:00:00:22:9F", Broadcast: "192.168.1.255"}},
		Commands: []config.Command{{ID: "steam", Label: "Open Steam", Run: `C:\Program Files (x86)\Steam\steam.exe`, Args: []string{}}},
		Scenes: []model.Scene{
			{ID: "s:9c1d", Name: "Goodnight", Icon: "moon", Steps: []model.SceneStep{
				{DeviceID: "5e6f7a8b9c0d1e2f", Action: model.ActShutdown, DelaySec: 60},
				{DeviceID: "a1b2c3d4e5f60718", Action: model.ActSleep}}},
			{ID: "s:4e2a", Name: "Movie", Icon: "film", Steps: []model.SceneStep{
				{DeviceID: "a1b2c3d4e5f60718", Action: model.ActVolumeSet, Value: new(60)},
				{DeviceID: "a1b2c3d4e5f60718", Action: model.ActKeepAwake}}},
		},
	}
}

var demoActions = []string{model.ActShutdown, model.ActRestart, model.ActSleep, model.ActHibernate, model.ActLock,
	model.ActLogoff, model.ActScreenOff, model.ActCancel, model.ActMute, model.ActVolumeDown, model.ActVolumeUp,
	model.ActPlayPause, model.ActNext, model.ActPrevious, model.ActPauseMedia, model.ActRing, model.ActRingStop,
	model.ActKeepAwake, model.ActAllowSleep, model.ActVolumeSet, model.ActMuteOn, model.ActMuteOff,
	model.ActSaverOn, model.ActSaverOff, model.ActScreen}

// demoArt is the album art of the demo laptop and phone (made once).
var demoArt = sync.OnceValue(func() [2]string {
	return [2]string{platform.DemoArt(color.RGBA{16, 185, 129, 255}, color.RGBA{15, 23, 42, 255}),
		platform.DemoArt(color.RGBA{239, 68, 68, 255}, color.RGBA{250, 204, 21, 255})}
})

// loadDemo (re)injects a fake tailnet with timestamps relative to now. Real reports stay untouched.
func (r *Registry) loadDemo() {
	now := r.opt.Now().UTC()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	node := func(id, host, os, ip string, online bool, lastSeen time.Time) tailscale.Node {
		return tailscale.Node{ID: id, HostName: host, DNSName: host + ".tail0000aa.ts.net", OS: os, IPs: []string{ip},
			IPv4: ip, Online: online, LastSeen: lastSeen}
	}
	lapIP, pixelIP, qIP := "100.64.100.42", "100.64.100.5", "100.64.100.91"
	budsGone, padGone, flipGone := ago(2*time.Hour+18*time.Minute), ago(26*time.Hour), ago(47*time.Minute)

	defer r.changed()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.demoSelf = &model.Status{Hostname: "DESK", OS: "windows", UptimeSec: 5231,
		Network: model.Network{Type: "ethernet", LanIP: "192.168.1.20", TailscaleIP: "100.64.100.16"},
		Wake:    []model.WakeInfo{{MAC: "20:00:00:00:2B:4C", Broadcast: "192.168.1.255", Iface: "Ethernet"}},
		Accessories: []model.Accessory{{ID: "bt:F8DF15A1B2C3", Name: "WH-1000XM5", Kind: "headphones",
			Battery: &model.Battery{Level: 70}, Connected: true, Ring: true, LastConnected: &now},
			{ID: "bt:D4F2A07B3C11", Name: "MX Master 3S", Kind: "mouse", Battery: &model.Battery{Level: 85}, Connected: true,
				LastConnected: &now},
			{ID: "bt:3C000000A1F2", Name: "Xbox Wireless Controller", Kind: "controller", LastConnected: &padGone}}}
	r.ts = &tailscale.Status{BackendState: "Running",
		Self: node("nDESK1CNTRL", "desk", "windows", "100.64.100.16", true, time.Time{}),
		Peers: []tailscale.Node{
			node("nLAPTOP1CNTRL", "laptop", "windows", lapIP, true, time.Time{}),
			node("nNAS1CNTRL", "nas", "linux", "100.64.100.70", true, time.Time{}),
			node("nPIXEL1CNTRL", "pixel-8", "android", pixelIP, true, time.Time{}),
			node("nQ1CNTRL", "q", "android", qIP, false, ago(3*time.Hour)),
		}}
	r.tsAt = now
	r.agents[lapIP] = &agent{host: lapIP, port: model.DefaultPort, online: true, latency: 18, lastOK: ago(4 * time.Second),
		ping: model.Ping{App: model.App, Proto: model.ProtoVersion, ID: "5e6f7a8b9c0d1e2f", Name: "Laptop", Kind: "laptop", OS: "windows", Version: r.opt.Version},
		status: &model.Status{ID: "5e6f7a8b9c0d1e2f", Name: "Laptop", Hostname: "LAPTOP", Kind: "laptop", OS: "windows",
			Version: r.opt.Version, Battery: &model.Battery{Level: 64, Charging: true, Plugged: true},
			Network:   model.Network{Type: "wifi", SSID: "Home", Signal: 82, LanIP: "192.168.1.34", TailscaleIP: lapIP},
			Location:  &model.Location{Lat: 12.9719, Lon: 77.6412, AccuracyM: 40, Time: ago(12 * time.Minute), Source: "windows"},
			Wake:      []model.WakeInfo{{MAC: "F4:6B:8C:12:34:56", Broadcast: "192.168.1.255", Iface: "Wi-Fi"}},
			UptimeSec: 2*86400 + 3*3600, Actions: demoActions, Volume: &model.Volume{Level: 25, Muted: true},
			KeepAwake: true, Time: ago(4 * time.Second),
			Media: &model.Media{App: "Microsoft Edge", Title: "Lo-fi beats to code to", Artist: "Chillhop Music", State: model.MediaPaused,
				PositionMs: 1_312_000, DurationMs: 3_600_000, At: ago(4 * time.Second), CanPrev: true, CanNext: true, CanSeek: true,
				Art: demoArt()[0], Output: "Speakers (Realtek(R) Audio)"},
			Accessories: []model.Accessory{{ID: "bt:B8F6531A2B3C", Name: "JBL Flip 6", Kind: "speaker", LastConnected: &flipGone,
				Location: &model.Location{Lat: 12.9719, Lon: 77.6412, AccuracyM: 40, Time: flipGone, Source: "disconnect"}}}}}
	r.reports["android-3f2a9c71d0e4b5a6"] = storedReport{Received: ago(40 * time.Second), Report: model.Report{
		ID: "android-3f2a9c71d0e4b5a6", Name: "Pixel 8", Kind: "phone", OS: "android", Version: r.opt.Version, BtName: "Pixel 8", Telephony: true,
		Battery:  &model.Battery{Level: 81},
		Network:  model.Network{Type: "wifi", SSID: "Home", Signal: 90, LanIP: "192.168.1.41", TailscaleIP: pixelIP},
		Location: &model.Location{Lat: 12.9716, Lon: 77.5946, AccuracyM: 12, Time: ago(time.Minute), Source: "gps"},
		Media: &model.Media{App: "YouTube Music", Title: "Hey Jude", Artist: "The Beatles", Album: "1", State: model.MediaPlaying,
			PositionMs: 95_000, DurationMs: 431_000, At: ago(40 * time.Second), CanPrev: true, CanNext: true, CanSeek: true,
			Art: demoArt()[1], Output: "Galaxy Buds2 Pro"},
		Accessories: []model.Accessory{
			{ID: "bt:A0B1C2D3E4F5", Name: "Galaxy Buds2 Pro", Kind: "earbuds", Battery: &model.Battery{Level: 70}, Connected: true,
				LastConnected: &now},
			{ID: "bt:E4C1F84A7C9E", Name: "Galaxy Watch6", Kind: "watch", Battery: &model.Battery{Level: 55}, Connected: true,
				LastConnected: &now},
			{ID: "bt:5C6D7E8F9A0B", Name: "realme Buds Air", Kind: "earbuds", LastConnected: &budsGone,
				Location: &model.Location{Lat: 12.9352, Lon: 77.6245, AccuracyM: 18, Time: budsGone, Source: "disconnect"}},
			// tags (docs/PHONE-LINK.md 5): a plain Bluetooth tag in range, a Find Hub tag
			{ID: "bt:140000006A21", Name: "Keys", Kind: "tag", Battery: &model.Battery{Level: 80}, Connected: true, Ring: true,
				LastConnected: &now},
			{ID: "fh:6a21c47d", Name: "JioTag Go", Kind: "tag", Source: model.AccFindHub},
		},
		Time: ago(40 * time.Second)}}
	r.reports["android-9b1c4e7f20a35d68"] = storedReport{Received: ago(3 * time.Hour), Report: model.Report{
		ID: "android-9b1c4e7f20a35d68", Name: "Pixel", Kind: "phone", OS: "android", Version: r.opt.Version,
		Battery: &model.Battery{Level: 40}, Network: model.Network{Type: "cellular", TailscaleIP: qIP}, Time: ago(3 * time.Hour)}}
	r.probes["m:0a1b2c3d"] = probeResult{online: false, at: now}
}
