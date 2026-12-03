// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"regexp"
	"slices"
	"time"

	"orbit/internal/platform"
)

// Agents on other machines (PROTOCOL 46): `orbit mcp --remote` and `orbit hook --remote` on a server, cloud VM or
// second laptop of the same tailnet reach the user through this PC. Each such machine holds an agent-only token:
// config keeps its hash, the Tailscale node it was paired from and what it may do. The list is never sent anywhere
// (publicConfig drops it; the dashboard reads GET /api/agents/remote).

// MaxRemoteAgents caps the paired agent machines.
const MaxRemoteAgents = 16

// RemoteAgent is one machine whose agents may reach the user through this PC.
type RemoteAgent struct {
	ID        string    `json:"id"`        // "ra-" + 12 hex
	Name      string    `json:"name"`      // the machine's Tailscale name when it paired (shown in the list and on messages)
	NodeID    string    `json:"nodeId"`    // Tailscale node StableID: the token works from this node only
	TokenHash string    `json:"tokenHash"` // SHA-256 hex of the token
	Ring      bool      `json:"ring,omitempty"`
	Notes     bool      `json:"notes,omitempty"` // read and write Orbit Notes (notes, files, databases)
	AddedAt   time.Time `json:"addedAt"`
	LastUsed  time.Time `json:"lastUsed,omitzero"` // saved at most every few minutes (the list shows the live value)
	Host      string    `json:"host,omitempty"`    // the Tailscale address it last came from
}

var remoteAgentIDRe = regexp.MustCompile(`^ra-[0-9a-f]{12}$`)

// ValidRemoteAgentID reports whether id is a remote agent id.
func ValidRemoteAgentID(id string) bool { return remoteAgentIDRe.MatchString(id) }

// RemoteAgent finds a paired agent machine by id.
func (c Config) RemoteAgent(id string) (RemoteAgent, bool) {
	for _, a := range c.RemoteAgents {
		if a.ID == id {
			return a, true
		}
	}
	return RemoteAgent{}, false
}

// fixRemoteAgents drops unusable entries (bad id, no node or token hash, duplicates, more than MaxRemoteAgents) and
// cleans the names; reports whether anything changed.
func (c *Config) fixRemoteAgents() (changed bool) {
	out := make([]RemoteAgent, 0, len(c.RemoteAgents))
	for _, a := range c.RemoteAgents {
		name := platform.CleanDisplay(a.Name, 64)
		ok := ValidRemoteAgentID(a.ID) && a.NodeID != "" && len(a.TokenHash) == 64 && len(out) < MaxRemoteAgents &&
			!slices.ContainsFunc(out, func(o RemoteAgent) bool { return o.ID == a.ID || o.TokenHash == a.TokenHash })
		if !ok {
			changed = true
			continue
		}
		if name == "" {
			name = "Agent machine"
		}
		if name != a.Name {
			a.Name, changed = name, true
		}
		out = append(out, a)
	}
	c.RemoteAgents = nil
	if len(out) > 0 {
		c.RemoteAgents = out
	}
	return changed
}
