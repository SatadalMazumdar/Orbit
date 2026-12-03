// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package audio

// Linux audio: the default output's volume and mute, and the list of outputs to switch between, through the sound
// server's command-line tools — wpctl (PipeWire's WirePlumber) when PipeWire runs, else pactl (PulseAudio, or
// PipeWire's pulse server). A remote microphone and capturing the PC's sound for a phone stay
// Windows features.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

var errUnsupported = errors.New("audio: not supported on Linux")

// ErrUnknownEndpoint: an endpoint id that isn't one of this PC's active endpoints.
var ErrUnknownEndpoint = errors.New("audio: unknown endpoint")

func Groups() ([]Group, error)   { return nil, nil }
func SetDefault(id string) error { return errUnsupported }

func VirtualMic() (id, name string)                              { return "", "" }
func MicName() string                                            { return "" }
func StartCapture(id string, onPCM func([]byte)) (Stream, error) { return nil, errUnsupported }
func StartPlayback(id string) (Player, error)                    { return nil, errUnsupported }
func UseCableMic(renderID string) (release func())               { return func() {} }
func InitCableMic(file string)                                   {}
func FlushCableMic()                                             {}

func Renders() []Render                          { return nil }
func Ring(key, id string, d time.Duration) error { return errUnsupported }
func StopRing(key string) bool                   { return false }

// run runs a sound tool with LANG=C (pactl's labels are translated otherwise) and a timeout.
func run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LANG=C", "LC_ALL=C")
	cmd.WaitDelay = time.Second
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return string(out), fmt.Errorf("%s: %s", name, msg)
		}
		return string(out), fmt.Errorf("%s: %w", name, err)
	}
	return string(out), nil
}

func have(name string) bool { _, err := exec.LookPath(name); return err == nil }

// useWpctl: PipeWire with WirePlumber (Ubuntu 22.10+, and 22.04 when switched) answers wpctl; pactl covers
// PulseAudio and pipewire-pulse.
func useWpctl() bool {
	if !have("wpctl") {
		return false
	}
	_, err := run("wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@")
	return err == nil
}

var errNoTool = errors.New("audio: install wireplumber (wpctl) or pulseaudio-utils (pactl)")

// Volume reads the default output's volume (0..100) and mute.
func Volume() (level int, muted bool, err error) {
	if useWpctl() {
		out, err := run("wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@")
		if err != nil {
			return 0, false, err
		}
		if l, m, ok := parseWpctlVolume(out); ok {
			return l, m, nil
		}
		return 0, false, errors.New("audio: unexpected wpctl output")
	}
	if !have("pactl") {
		return 0, false, errNoTool
	}
	sinks, def, err := pactlSinks()
	if err != nil {
		return 0, false, err
	}
	for _, s := range sinks {
		if s.Name == def && s.Volume >= 0 {
			return s.Volume, s.Muted, nil
		}
	}
	return 0, false, errors.New("audio: no default output")
}

// SetVolume sets the default output's volume (0..100).
func SetVolume(level int) error {
	level = min(max(level, 0), 100)
	if useWpctl() {
		_, err := run("wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", strconv.FormatFloat(float64(level)/100, 'f', 2, 64))
		return err
	}
	if !have("pactl") {
		return errNoTool
	}
	_, err := run("pactl", "set-sink-volume", "@DEFAULT_SINK@", strconv.Itoa(level)+"%")
	return err
}

// SetMute mutes or unmutes the default output.
func SetMute(on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	if useWpctl() {
		_, err := run("wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", v)
		return err
	}
	if !have("pactl") {
		return errNoTool
	}
	_, err := run("pactl", "set-sink-mute", "@DEFAULT_SINK@", v)
	return err
}

// pactlSinks lists the sinks and the default sink's name (pactl works on PulseAudio and PipeWire alike).
func pactlSinks() ([]pactlSink, string, error) {
	out, err := run("pactl", "list", "sinks")
	if err != nil {
		return nil, "", err
	}
	info, err := run("pactl", "info")
	if err != nil {
		return nil, "", err
	}
	return parsePactlSinks(out), parsePactlDefaultSink(info), nil
}

// Outputs lists the playback devices (sink names as ids), the default one marked.
func Outputs() ([]Output, error) {
	if !have("pactl") {
		return nil, nil
	}
	sinks, def, err := pactlSinks()
	if err != nil {
		return nil, err
	}
	var out []Output
	for _, s := range sinks {
		name := s.Description
		if name == "" {
			name = s.Name
		}
		if !pickable(name, "", "", "") {
			continue
		}
		out = append(out, Output{ID: s.Name, Name: name, Default: s.Name == def})
	}
	return out, nil
}

// OutputName is the default output's name ("" when unknown).
func OutputName() string {
	outs, err := Outputs()
	if err != nil {
		return ""
	}
	for _, o := range outs {
		if o.Default {
			return o.Name
		}
	}
	return ""
}

// SetOutput makes the sink id the default output (playing streams follow on PipeWire and on PulseAudio with
// module-switch-on-connect's defaults; pactl moves them otherwise).
func SetOutput(id string) error {
	outs, err := Outputs()
	if err != nil {
		return err
	}
	found := false
	for _, o := range outs {
		found = found || o.ID == id
	}
	if !found {
		return ErrUnknownEndpoint
	}
	if _, err := run("pactl", "set-default-sink", id); err != nil {
		return err
	}
	if inputs, err := run("pactl", "list", "short", "sink-inputs"); err == nil {
		for _, line := range strings.Split(inputs, "\n") {
			if f := strings.Fields(line); len(f) > 0 {
				run("pactl", "move-sink-input", f[0], id)
			}
		}
	}
	return nil
}
