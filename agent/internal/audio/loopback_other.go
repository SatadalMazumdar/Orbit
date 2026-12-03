// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package audio

import "errors"

var errNoLoopback = errors.New("audio: capturing what this PC plays needs Windows")

// LoopbackAvailable: only Windows captures what its default output plays (WASAPI loopback).
func LoopbackAvailable() bool { return false }

// HasOutput reports whether there is a default playback device this build can play on.
func HasOutput() bool { return false }

// StartLoopback is Windows only.
func StartLoopback(onPCM func([]byte)) (Stream, error) { return nil, errNoLoopback }

// StartRender is Windows only.
func StartRender(id string, rate, channels int) (Player, error) { return nil, errNoLoopback }
