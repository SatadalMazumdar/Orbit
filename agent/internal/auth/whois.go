// SPDX-License-Identifier: GPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Identity is what Tailscale WhoIs says about a remote address (PROTOCOL 19.1).
type Identity struct {
	NodeID string   // node StableID: what device records pin
	Name   string   // node name (MagicDNS short name)
	Login  string   // owner's login name ("" for tagged nodes)
	UserID int64    // owner's user id
	Tags   []string // ACL tags; a tagged node has no human owner
	Shared bool     // shared into this tailnet from another one (Sharer set)
}

// Owner is the Tailscale user this PC belongs to.
type Owner struct {
	Login  string
	UserID int64
}

var (
	ErrNotTailnet  = errors.New("not a tailnet address")
	ErrOtherOwner  = errors.New("node belongs to another Tailscale user")
	ErrTagged      = errors.New("tagged node")
	ErrShared      = errors.New("node is shared in from another tailnet")
	ErrNoOwner     = errors.New("this PC's Tailscale user is unknown")
	ErrWhoIsFailed = errors.New("tailscale whois failed")
)

// Gate decides whether a remote address may talk to this agent at all: same Tailscale login, untagged
// (unless every tag is trusted), not shared in. WhoIs answers are cached per IP for 10 min; errors are
// remembered for 15 s only, so an unknown address can't make the agent run the CLI on every request.
type Gate struct {
	WhoIs     func(ctx context.Context, ip netip.Addr) (*Identity, error)
	Owner     func(ctx context.Context) (Owner, error)
	TrustTags func() []string
	Now       func() time.Time

	mu      sync.Mutex
	cache   map[netip.Addr]gateEntry
	owner   Owner
	ownerAt time.Time
	flight  map[netip.Addr]*gateCall
}

type gateEntry struct {
	id  *Identity
	err error
	exp time.Time
}

type gateCall struct {
	done chan struct{}
	id   *Identity
	err  error
}

const (
	whoisTTL    = 10 * time.Minute
	whoisErrTTL = 15 * time.Second
	ownerTTL    = 10 * time.Minute
	gateMax     = 4096
)

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Lookup returns the (cached) WhoIs identity of ip without judging it.
func (g *Gate) Lookup(ctx context.Context, ip netip.Addr) (*Identity, error) {
	ip = ip.Unmap().WithZone("")
	now := g.now()
	g.mu.Lock()
	if e, ok := g.cache[ip]; ok && now.Before(e.exp) {
		g.mu.Unlock()
		return e.id, e.err
	}
	if c, ok := g.flight[ip]; ok {
		g.mu.Unlock()
		select {
		case <-c.done:
			return c.id, c.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c := &gateCall{done: make(chan struct{})}
	if g.flight == nil {
		g.flight = map[netip.Addr]*gateCall{}
	}
	g.flight[ip] = c
	g.mu.Unlock()

	id, err := g.WhoIs(ctx, ip)
	if err == nil && (id == nil || id.NodeID == "") {
		err = ErrWhoIsFailed
	}
	if err != nil {
		id = nil
	}
	c.id, c.err = id, err
	g.mu.Lock()
	delete(g.flight, ip)
	if g.cache == nil || len(g.cache) >= gateMax {
		g.cache = map[netip.Addr]gateEntry{}
	}
	if ctx.Err() == nil {
		ttl := whoisTTL
		if err != nil {
			ttl = whoisErrTTL
		}
		g.cache[ip] = gateEntry{id: id, err: err, exp: g.now().Add(ttl)}
	}
	g.mu.Unlock()
	close(c.done)
	return id, err
}

// Forget drops ip from the cache (its node may have changed hands).
func (g *Gate) Forget(ip netip.Addr) {
	g.mu.Lock()
	delete(g.cache, ip.Unmap().WithZone(""))
	g.mu.Unlock()
}

func (g *Gate) currentOwner(ctx context.Context) (Owner, error) {
	now := g.now()
	g.mu.Lock()
	if g.owner.Login != "" && now.Sub(g.ownerAt) < ownerTTL {
		o := g.owner
		g.mu.Unlock()
		return o, nil
	}
	g.mu.Unlock()
	o, err := g.Owner(ctx)
	if err != nil {
		return Owner{}, err
	}
	if o.Login == "" {
		return Owner{}, ErrNoOwner
	}
	g.mu.Lock()
	g.owner, g.ownerAt = o, now
	g.mu.Unlock()
	return o, nil
}

// Check returns ip's identity if it may talk to this agent, else an error saying why.
func (g *Gate) Check(ctx context.Context, ip netip.Addr) (*Identity, error) {
	id, err := g.Lookup(ctx, ip)
	if err != nil {
		return nil, err
	}
	owner, err := g.currentOwner(ctx)
	if err != nil {
		return nil, err
	}
	var trust []string
	if g.TrustTags != nil {
		trust = g.TrustTags()
	}
	if err := Accept(id, owner, trust); err != nil {
		return nil, err
	}
	return id, nil
}

// Accept is the identity rule: not shared in; tagged only if every tag is trusted; otherwise the same login.
func Accept(id *Identity, owner Owner, trustTags []string) error {
	switch {
	case id == nil:
		return ErrWhoIsFailed
	case id.Shared:
		return ErrShared
	case len(id.Tags) > 0:
		for _, t := range id.Tags {
			if !slices.Contains(trustTags, t) {
				return ErrTagged
			}
		}
		return nil
	case owner.Login == "":
		return ErrNoOwner
	case !strings.EqualFold(id.Login, owner.Login):
		return ErrOtherOwner
	case owner.UserID != 0 && id.UserID != 0 && owner.UserID != id.UserID:
		return ErrOtherOwner
	}
	return nil
}

// Limiter counts events per key in a sliding window (pairing attempts, token failures).
type Limiter struct {
	Window time.Duration

	mu   sync.Mutex
	hits map[string][]time.Time
}

// Count returns the events of key inside the window ending at now.
func (l *Limiter) Count(key string, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.pruneLocked(key, now))
}

// Add records one event and returns the count including it.
func (l *Limiter) Add(key string, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := append(l.pruneLocked(key, now), now)
	l.hits[key] = h
	return len(h)
}

// Allow records an event if fewer than n happened in the window and reports whether it did.
func (l *Limiter) Allow(key string, n int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.pruneLocked(key, now)
	if len(h) >= n {
		return false
	}
	l.hits[key] = append(h, now)
	return true
}

func (l *Limiter) pruneLocked(key string, now time.Time) []time.Time {
	if l.hits == nil || len(l.hits) > gateMax {
		l.hits = map[string][]time.Time{}
	}
	h := l.hits[key]
	i := 0
	for i < len(h) && now.Sub(h[i]) >= l.Window {
		i++
	}
	h = h[i:]
	if len(h) == 0 {
		delete(l.hits, key)
		return nil
	}
	l.hits[key] = h
	return h
}
