// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package audio

import (
	"errors"
	"time"
)

var errUnsupported = errors.New("audio: only on Windows")

// ErrUnknownEndpoint: an endpoint id that isn't one of this PC's active endpoints.
var ErrUnknownEndpoint = errors.New("audio: unknown endpoint")

func Groups() ([]Group, error)   { return nil, nil }
func SetDefault(id string) error { return errUnsupported }

func Volume() (level int, muted bool, err error) { return 0, false, errUnsupported }
func SetVolume(level int) error                  { return errUnsupported }
func SetMute(on bool) error                      { return errUnsupported }

func VirtualMic() (id, name string)                              { return "", "" }
func MicName() string                                            { return "" }
func StartCapture(id string, onPCM func([]byte)) (Stream, error) { return nil, errUnsupported }
func StartPlayback(id string) (Player, error)                    { return nil, errUnsupported }
func UseCableMic(renderID string) (release func())               { return func() {} }
func InitCableMic(file string)                                   {}
func FlushCableMic()                                             {}

func Outputs() ([]Output, error) { return nil, nil }
func OutputName() string         { return "" }
func SetOutput(id string) error  { return errUnsupported }

func Renders() []Render                          { return nil }
func Ring(key, id string, d time.Duration) error { return errUnsupported }
func StopRing(key string) bool                   { return false }
