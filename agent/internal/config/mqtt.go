// SPDX-License-Identifier: GPL-3.0-or-later

package config

// Home Assistant (MQTT) bridge settings (PROTOCOL 30).

// Limits of the MQTT settings.
const (
	MaxMQTTURL      = 512
	MaxMQTTUser     = 256
	MaxMQTTPassword = 256
	MaxMQTTCA       = 64 << 10
)

// MQTT is the Home Assistant bridge (off by default). Password is protected like Device.OutToken (DPAPI on
// Windows, the Keychain-held key on a Mac; base64): it never leaves config.json, the API only says whether one is
// set. CA is PEM: with it an mqtts:// broker is trusted only when it chains to these certificates, instead of the
// system roots.
type MQTT struct {
	Enabled      bool   `json:"enabled"`
	URL          string `json:"url,omitempty"` // mqtt://host[:1883] or mqtts://host[:8883]
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
	CA           string `json:"ca,omitempty"`
	PowerActions bool   `json:"powerActions,omitempty"` // "Allow power actions from Home Assistant": shut down, restart
}

// fix drops oversized values (a hand-edited file) and turns the bridge off without a broker.
func (m *MQTT) fix() (changed bool) {
	if len(m.URL) > MaxMQTTURL {
		m.URL, changed = "", true
	}
	if len(m.Username) > MaxMQTTUser {
		m.Username, changed = "", true
	}
	if len(m.Password) > 4*MaxMQTTPassword { // protected and base64: larger than the plain text
		m.Password, changed = "", true
	}
	if len(m.CA) > MaxMQTTCA {
		m.CA, changed = "", true
	}
	if m.Enabled && m.URL == "" {
		m.Enabled, changed = false, true
	}
	return changed
}
