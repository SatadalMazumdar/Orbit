// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/tailscale"
)

// Pairing a phone from the PC over Tailscale (docs/ONBOARDING.md 3, PROTOCOL 37): GET /api/pair/tailnet lists the
// tailnet's phones, POST /api/pair/tailnet {ip} offers that phone a one-time pair URI; the phone answers with the
// normal POST /api/pair once the user taps Pair.

const (
	pairOfferPort    = 17801
	pairOfferPath    = "/orbit/pair-offer"
	pairOfferTimeout = 4 * time.Second
	offerReuseMin    = time.Minute // an active code with at least this long left is offered as is (the QR beside it keeps working)
	errNoOrbitPhone  = "Orbit isn't open on that phone"
)

type tailnetPhone struct {
	Name   string `json:"name"`
	Host   string `json:"host"` // MagicDNS name
	IP     string `json:"ip"`
	OS     string `json:"os"`
	Online bool   `json:"online"`
	Paired bool   `json:"paired"`
}

func isPhoneOS(os string) bool {
	return strings.EqualFold(os, "android") || strings.EqualFold(os, "ios")
}

// phonesOf lists st's peers running Android or iOS (never this PC), online first, then by name; paired when a
// paired phone was last seen at that address or is that node.
func phonesOf(st *tailscale.Status, cfg config.Config) []tailnetPhone {
	out := []tailnetPhone{}
	if st == nil {
		return out
	}
	for _, p := range st.Peers {
		if !isPhoneOS(p.OS) || p.IPv4 == "" || p.ID == st.Self.ID || st.Self.Has(p.IPv4) {
			continue
		}
		paired := slices.ContainsFunc(cfg.Devices, func(d config.Device) bool {
			return !d.Agent() && (d.Host != "" && p.Has(d.Host) || d.NodeID != "" && d.NodeID == p.ID)
		})
		out = append(out, tailnetPhone{Name: p.HostName, Host: p.DNSName, IP: p.IPv4, OS: p.OS, Online: p.Online, Paired: paired})
	}
	slices.SortStableFunc(out, func(a, b tailnetPhone) int {
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// getPairTailnet: GET /api/pair/tailnet (local) → {"phones":[…]} (+ "error" while Tailscale doesn't answer).
func (s *Server) getPairTailnet(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), setupBudget)
	defer cancel()
	st, err := s.tsStatus(ctx)
	out := map[string]any{"phones": phonesOf(st, s.cfg.Get())}
	if err != nil {
		out["error"] = "Tailscale isn't running"
	}
	writeJSON(w, http.StatusOK, out)
}

// offerCode is the code offered to the phone at ip: the active one when it has offerReuseMin left (the QR on the
// same slide stays valid), else a fresh one. Either way that address can pair only as a phone with it (useCode).
func (s *Server) offerCode(ip string) string {
	now := s.opt.Now()
	s.authMu.Lock()
	if c := s.code; c == nil || c.exp.Sub(now) < offerReuseMin || c.tries != 0 {
		s.authMu.Unlock()
		s.newPairCode("tailnet")
		s.authMu.Lock()
	}
	defer s.authMu.Unlock()
	c := s.code
	if c == nil { // gone between the two locks (used, replaced): the offer carries a code that no longer works
		return ""
	}
	if c.offered == nil {
		c.offered = map[string]bool{}
	}
	c.offered[ip] = true
	return c.code
}

// postPairTailnet: POST /api/pair/tailnet {"ip"} (local) → {"ok":true} once the phone shows the question;
// 400 not a tailnet phone, 409 {"error":"busy"}, 502 Orbit isn't open on that phone.
func (s *Server) postPairTailnet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IP string `json:"ip"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), setupBudget)
	st, err := s.tsStatus(ctx)
	cancel()
	if err != nil || st == nil {
		writeErr(w, http.StatusServiceUnavailable, "Tailscale isn't running on this PC")
		return
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(in.IP))
	if err != nil || !ip.Is4() || !IsTailscale(ip) ||
		!slices.ContainsFunc(phonesOf(st, s.cfg.Get()), func(p tailnetPhone) bool { return p.IP == ip.String() }) {
		writeErr(w, http.StatusBadRequest, "that address isn't a phone on your tailnet")
		return
	}
	self := st.Self.IPv4
	if self == "" && s.reg != nil {
		self, _ = s.reg.TailscaleSelf()
	}
	if self == "" {
		writeErr(w, http.StatusServiceUnavailable, "this PC has no Tailscale address yet")
		return
	}
	cfg := s.cfg.Get()
	uri := PairURI(cfg.ID, cfg.Name, self, s.opt.Port, s.offerCode(ip.String()), s.connectInfo())
	body, _ := json.Marshal(map[string]any{"v": 1, "uri": uri, "name": cfg.Name, "kind": "pc"})
	octx, ocancel := context.WithTimeout(r.Context(), pairOfferTimeout)
	defer ocancel()
	req, err := http.NewRequestWithContext(octx, http.MethodPost, s.opt.Setup.PairOfferURL(ip.String()), bytes.NewReader(body))
	if err != nil {
		writeErr(w, http.StatusBadGateway, errNoOrbitPhone)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.plainClient().Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, errNoOrbitPhone)
		return
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusAccepted, http.StatusOK:
		logf("pairing: offered to %s", ip)
		ok(w)
	case http.StatusConflict:
		writeErr(w, http.StatusConflict, "busy")
	default: // 429 (ignored < 60 s ago), 400/403 (refused), anything else
		writeErr(w, http.StatusBadGateway, errNoOrbitPhone)
	}
}

// plainClient is the client without the agent token (s.base) that never follows a redirect.
func (s *Server) plainClient() *http.Client {
	c := *s.base
	c.CheckRedirect = noRedirects
	return &c
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/pair/tailnet", s.localOnly(s.getPairTailnet))
		s.mux.Handle("POST /api/pair/tailnet", s.localOnly(s.postPairTailnet))
	})
}
