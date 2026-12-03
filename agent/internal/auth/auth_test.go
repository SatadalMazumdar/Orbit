// SPDX-License-Identifier: GPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestAccept(t *testing.T) {
	me := Owner{Login: "me@x.com", UserID: 1}
	cases := []struct {
		id    *Identity
		trust []string
		want  error
	}{
		{&Identity{NodeID: "n", Login: "me@x.com", UserID: 1}, nil, nil},
		{&Identity{NodeID: "n", Login: "Me@X.com", UserID: 1}, nil, nil},
		{&Identity{NodeID: "n", Login: "eve@x.com", UserID: 2}, nil, ErrOtherOwner},
		{&Identity{NodeID: "n", Login: "me@x.com", UserID: 3}, nil, ErrOtherOwner},
		{&Identity{NodeID: "n", Login: "me@x.com", UserID: 1, Shared: true}, nil, ErrShared},
		{&Identity{NodeID: "n", Tags: []string{"tag:a"}}, nil, ErrTagged},
		{&Identity{NodeID: "n", Tags: []string{"tag:a"}}, []string{"tag:a"}, nil},
		{&Identity{NodeID: "n", Tags: []string{"tag:a", "tag:b"}}, []string{"tag:a"}, ErrTagged},
		{nil, nil, ErrWhoIsFailed},
	}
	for i, c := range cases {
		if err := Accept(c.id, me, c.trust); !errors.Is(err, c.want) {
			t.Errorf("%d: %v, want %v", i, err, c.want)
		}
	}
	if err := Accept(&Identity{NodeID: "n", Login: "me@x.com"}, Owner{}, nil); !errors.Is(err, ErrNoOwner) {
		t.Errorf("unknown owner: %v", err)
	}
}

func TestGateCachesAndForgets(t *testing.T) {
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	g := &Gate{Now: func() time.Time { return now },
		WhoIs: func(context.Context, netip.Addr) (*Identity, error) {
			calls++
			return &Identity{NodeID: "n", Login: "me@x.com"}, nil
		},
		Owner: func(context.Context) (Owner, error) { return Owner{Login: "me@x.com"}, nil }}
	ip := netip.MustParseAddr("100.64.0.5")
	for range 3 {
		if _, err := g.Check(context.Background(), ip); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("whois ran %d times", calls)
	}
	now = now.Add(11 * time.Minute)
	g.Check(context.Background(), ip)
	g.Forget(ip)
	g.Check(context.Background(), ip)
	if calls != 3 {
		t.Fatalf("after expiry and forget: %d calls", calls)
	}
}

func TestCodesTokensPerms(t *testing.T) {
	c := NewCode()
	if len(c) != CodeLen || strings.Trim(c, CodeAlphabet) != "" {
		t.Fatalf("code %q", c)
	}
	if got := NormalizeCode(" abcd-efgh "); got != "ABCDEFGH" {
		t.Errorf("normalize %q", got)
	}
	if got := NormalizeCode("o1il"); got != "0111" {
		t.Errorf("look-alikes %q", got)
	}
	if a, b := NewToken(), NewToken(); a == b || len(a) != 43 || HashToken(a) == HashToken(b) {
		t.Fatal("tokens")
	}
	phone, pc := DefaultPerms("phone"), DefaultPerms("pc")
	if phone[PermRelay] != Deny || phone[PermScreenControl] != Ask || phone[PermPower] != Allow ||
		pc[PermRelay] != Allow || pc[PermScreenView] != Ask {
		t.Fatalf("defaults %v / %v", phone, pc)
	}
	if f := FillPerms(map[string]Decision{PermPower: Deny, "bogus": Allow, PermMedia: "maybe"}, "phone"); f[PermPower] != Deny ||
		f[PermMedia] != Allow || len(f) != len(AllPerms) {
		t.Fatalf("fill %v", f)
	}
	if (&Peer{Local: true}).Can(PermPower) != Allow || (*Peer)(nil).Can(PermPower) != Deny ||
		(&Peer{Perms: map[string]Decision{}}).Can("x") != Deny {
		t.Fatal("Can")
	}
}

func TestLimiter(t *testing.T) {
	l := Limiter{Window: time.Minute}
	now := time.Now()
	for i := range 5 {
		if !l.Allow("ip", 5, now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("attempt %d", i)
		}
	}
	if l.Allow("ip", 5, now.Add(10*time.Second)) || !l.Allow("other", 5, now) {
		t.Fatal("limit per key")
	}
	if !l.Allow("ip", 5, now.Add(61*time.Second)) {
		t.Fatal("window slides")
	}
}

func TestTrustLevels(t *testing.T) {
	for _, kind := range []string{"phone", "pc"} {
		for _, level := range TrustLevels {
			if got := TrustOf(TrustPerms(level, kind), kind); got != level {
				t.Errorf("%s %s: round trip gives %s", kind, level, got)
			}
		}
		if got := TrustOf(DefaultPerms(kind), kind); got != TrustFull {
			t.Errorf("%s defaults: %s", kind, got)
		}
	}
	ctl := TrustPerms(TrustControl, "pc")
	if ctl[PermPower] != Allow || ctl[PermRelay] != Allow || ctl[PermScenes] != Allow || ctl[PermClipboard] != Deny ||
		ctl[PermTelephony] != Deny || ctl[PermScreenView] != Ask {
		t.Fatalf("control %v", ctl)
	}
	if ask := TrustPerms(TrustAsk, "phone"); ask[PermPower] != Ask || ask[PermRelay] != Ask {
		t.Fatalf("ask %v", ask)
	}
	if TrustPerms("custom", "pc") != nil || TrustPerms("", "pc") != nil {
		t.Fatal("only real levels can be set")
	}
	// "Always allow" on the screen prompt keeps the level; any other edit makes it custom
	full := TrustPerms(TrustFull, "phone")
	full[PermScreenView], full[PermScreenControl] = Allow, Allow
	if got := TrustOf(full, "phone"); got != TrustFull {
		t.Errorf("full + screen always allowed: %s", got)
	}
	full[PermFiles] = Ask
	if got := TrustOf(full, "phone"); got != TrustCustom {
		t.Errorf("edited: %s", got)
	}
	ask := TrustPerms(TrustAsk, "pc")
	ask[PermScreenView] = Allow
	if got := TrustOf(ask, "pc"); got != TrustCustom {
		t.Errorf("ask with screen allowed: %s", got)
	}
}
