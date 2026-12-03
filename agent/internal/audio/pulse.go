// SPDX-License-Identifier: GPL-3.0-or-later

package audio

// Pure parsers for the Linux sound tools (audio_linux.go): wpctl (PipeWire / WirePlumber) and pactl (PulseAudio and
// pipewire-pulse). Untagged so they are tested on every OS.

import (
	"strconv"
	"strings"
)

// parseWpctlVolume reads `wpctl get-volume @DEFAULT_AUDIO_SINK@` ("Volume: 0.40" or "Volume: 0.40 [MUTED]").
func parseWpctlVolume(out string) (level int, muted, ok bool) {
	s := strings.TrimSpace(out)
	rest, found := strings.CutPrefix(s, "Volume:")
	if !found {
		return 0, false, false
	}
	f := strings.Fields(rest)
	if len(f) == 0 {
		return 0, false, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0, false, false
	}
	return min(max(int(v*100+0.5), 0), 100), strings.Contains(rest, "[MUTED]"), true
}

// parsePactlVolume reads `pactl get-sink-volume @DEFAULT_SINK@` ("Volume: front-left: 26214 /  40% / …"): the
// average of the channel percentages.
func parsePactlVolume(out string) (level int, ok bool) {
	sum, n := 0, 0
	for _, f := range strings.Fields(out) {
		if p, found := strings.CutSuffix(f, "%"); found {
			if v, err := strconv.Atoi(p); err == nil {
				sum += v
				n++
			}
		}
	}
	if n == 0 {
		return 0, false
	}
	return min(max((sum+n/2)/n, 0), 100), true
}

// parsePactlMute reads `pactl get-sink-mute @DEFAULT_SINK@` ("Mute: yes").
func parsePactlMute(out string) (muted, ok bool) {
	v, found := strings.CutPrefix(strings.TrimSpace(out), "Mute:")
	if !found {
		return false, false
	}
	return strings.TrimSpace(v) == "yes", true
}

// pactlSink is one sink from `pactl list sinks`.
type pactlSink struct {
	Name, Description string
	Volume            int
	Muted             bool
}

// parsePactlSinks reads `pactl list sinks` (LANG=C): names, descriptions, the first volume and mute of each sink.
func parsePactlSinks(out string) []pactlSink {
	var sinks []pactlSink
	var cur *pactlSink
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Sink #"):
			sinks = append(sinks, pactlSink{Volume: -1})
			cur = &sinks[len(sinks)-1]
		case cur == nil:
		case strings.HasPrefix(t, "Name:"):
			cur.Name = strings.TrimSpace(strings.TrimPrefix(t, "Name:"))
		case strings.HasPrefix(t, "Description:"):
			cur.Description = strings.TrimSpace(strings.TrimPrefix(t, "Description:"))
		case strings.HasPrefix(t, "Mute:"):
			cur.Muted, _ = parsePactlMute(t)
		case strings.HasPrefix(t, "Volume:") && cur.Volume < 0:
			if v, ok := parsePactlVolume(t); ok {
				cur.Volume = v
			}
		}
	}
	return sinks
}

// parsePactlDefaultSink reads `pactl info` ("Default Sink: alsa_output…").
func parsePactlDefaultSink(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Default Sink:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
