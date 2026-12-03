// SPDX-License-Identifier: GPL-3.0-or-later

package registry

import (
	"slices"
	"strings"
)

// PairedAgents lists the online agents this PC holds a token for and polls, with the version their last status
// reported (the discovery ping's version is only the one they had when first found). Updates use it (PROTOCOL 21.2).
func (r *Registry) PairedAgents() []Found {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Found
	for _, a := range r.agents {
		if !a.online || a.unpaired || a.status == nil || a.status.ID == "" {
			continue
		}
		v := a.status.Version
		if v == "" {
			v = a.ping.Version
		}
		out = append(out, Found{ID: a.status.ID, Name: a.status.Name, Kind: orDefault(a.status.Kind, "pc"), OS: a.status.OS,
			Version: v, Host: a.host, Port: a.port, Online: true})
	}
	slices.SortFunc(out, func(x, y Found) int { return strings.Compare(x.Name+x.Host, y.Name+y.Host) })
	return out
}
