// SPDX-License-Identifier: GPL-3.0-or-later

package tailscale

import (
	"os"
	"testing"
	"time"
)

func TestParseFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/status.json")
	if err != nil {
		t.Fatal(err)
	}
	st, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if st.BackendState != "Running" {
		t.Errorf("BackendState %q", st.BackendState)
	}
	s := st.Self
	if s.ID != "nSelf11CNTRL" || s.HostName != "Desk" || s.DNSName != "desk.tail0000aa.ts.net" || s.OS != "windows" ||
		s.IPv4 != "100.64.100.16" || !s.Online || !s.LastSeen.IsZero() {
		t.Fatalf("self = %+v", s)
	}
	if len(st.Peers) != 3 {
		t.Fatalf("peers = %d", len(st.Peers))
	}
	// sorted by HostName: "Alex's A54", "Pixel", "laptop" (derived from DNS)
	phone, q, laptop := st.Peers[0], st.Peers[1], st.Peers[2]
	if phone.HostName != "Alex's A54" || phone.IPv4 != "100.64.100.21" || phone.DNSName != "alexs-phone.tail0000aa.ts.net" ||
		!phone.Online || !phone.LastSeen.IsZero() || !phone.Has("fd7a:115c:a1e0::2") {
		t.Errorf("phone = %+v", phone)
	}
	if q.Online || !q.LastSeen.Equal(time.Date(2026, 10, 30, 7, 29, 59, 1e8, time.UTC)) || q.ID != "nQ11CNTRL" {
		t.Errorf("q = %+v", q)
	}
	if laptop.HostName != "laptop" || laptop.ID != "nodekey:dddd" || laptop.IPv4 != "100.64.100.56" {
		t.Errorf("laptop = %+v", laptop)
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse([]byte("Tailscale is stopped.")); err == nil {
		t.Fatal("expected error")
	}
	st, err := Parse([]byte(`{"BackendState":"Stopped","Self":null,"Peer":null}`))
	if err != nil || len(st.Peers) != 0 || st.Self.IPv4 != "" {
		t.Fatalf("stopped: %+v %v", st, err)
	}
}

func TestParseWhoIs(t *testing.T) {
	w, err := ParseWhoIs([]byte(`{"Node":{"ID":1636717433109963,"StableID":"npXX11CNTRL","Name":"desk.tail0000aa.ts.net.",
		"User":3051320374299442,"Addresses":["100.64.100.127/32"],"ComputedName":"desk"},
		"UserProfile":{"ID":3051320374299442,"LoginName":"me@github","DisplayName":"Me"},"CapMap":null}`))
	if err != nil || w.StableID != "npXX11CNTRL" || w.Name != "desk" || w.Login != "me@github" || w.UserID != 3051320374299442 ||
		len(w.Tags) != 0 || w.Sharer != 0 {
		t.Fatalf("whois = %+v, %v", w, err)
	}
	w, err = ParseWhoIs([]byte(`{"Node":{"StableID":"nT","Name":"srv.x.ts.net.","User":1,"Tags":["tag:server"],"Sharer":7},
		"UserProfile":{"ID":1,"LoginName":"tagged-devices"}}`))
	if err != nil || w.Name != "srv" || len(w.Tags) != 1 || w.Sharer != 7 {
		t.Fatalf("tagged = %+v, %v", w, err)
	}
	if _, err := ParseWhoIs([]byte(`{"Node":null}`)); err == nil {
		t.Fatal("no node accepted")
	}
}

func TestSelfLogin(t *testing.T) {
	st, err := Parse([]byte(`{"Self":{"ID":"nS","UserID":5,"TailscaleIPs":["100.1.2.3"]},
		"User":{"5":{"ID":5,"LoginName":"me@github"},"6":{"ID":6,"LoginName":"other"}},
		"Peer":{"k":{"ID":"nP","UserID":6,"Tags":["tag:x"],"ShareeNode":true,"TailscaleIPs":["100.1.2.4"]}}}`))
	if err != nil || st.SelfLogin != "me@github" || st.Self.UserID != 5 || !st.Peers[0].Shared || st.Peers[0].Tags[0] != "tag:x" {
		t.Fatalf("status = %+v, %v", st, err)
	}
}

func TestParseTailnet(t *testing.T) {
	data, _ := os.ReadFile("testdata/status.json")
	st, err := Parse(data)
	if err != nil || st.Tailnet != "someone@example.com" || st.MagicDNS != "tail0000aa.ts.net" || st.SelfLogin != "someone@example.com" {
		t.Fatalf("tailnet %+v %v", st, err)
	}
	st, _ = Parse([]byte(`{"BackendState":"NeedsLogin","MagicDNSSuffix":"x.ts.net","CurrentTailnet":null}`))
	if st.BackendState != "NeedsLogin" || st.Tailnet != "" || st.MagicDNS != "x.ts.net" {
		t.Fatalf("logged out %+v", st)
	}
}

func TestParsePing(t *testing.T) {
	for _, c := range []struct {
		out    string
		direct bool
		via    string
		ms     int64
		ip     string
	}{
		{"pong from desk (100.101.102.103) via DERP(fra) in 84ms\ndirect connection not established\n", false, "DERP(fra)", 84, "100.101.102.103"},
		{"pong from pixel-9 (100.64.1.9) via 192.168.1.20:41641 in 12ms\n", true, "192.168.1.20:41641", 12, "100.64.1.9"},
		{"pong from pixel-9 (100.64.1.9, 41641) via [2001:db8::1]:41641 in 7ms\n", true, "[2001:db8::1]:41641", 7, "100.64.1.9"},
		{"pong from box (100.64.2.2) via peer-relay(100.64.3.3:7777:vni:1) in 1.234s\n", false, "peer-relay(100.64.3.3:7777:vni:1)", 1234, "100.64.2.2"},
	} {
		p, err := ParsePing([]byte(c.out))
		if err != nil || p.Direct != c.direct || p.Via != c.via || p.Time.Milliseconds() != c.ms || p.IP != c.ip {
			t.Errorf("%q → %+v %v", c.out, p, err)
		}
	}
	for _, out := range []string{"ping \"100.64.1.9\" timed out\n", "", "no matching peer\n"} {
		if _, err := ParsePing([]byte(out)); err == nil {
			t.Errorf("%q: no error", out)
		}
	}
	if _, err := ParsePing([]byte("ping \"100.64.1.9\" timed out\n")); err == nil || err.Error() != `tailscale ping: ping "100.64.1.9" timed out` {
		t.Errorf("message %v", err)
	}
}
