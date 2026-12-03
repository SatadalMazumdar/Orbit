// SPDX-License-Identifier: GPL-3.0-or-later

package audio

// macOS: volume, mute and the playback device through the Core Audio HAL (AudioObject* C API, in-process, no
// permission needed), with `osascript` `set volume` as the fallback for devices whose volume the HAL doesn't expose.
// The virtual mic and ringing accessories are Windows only.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"orbit/internal/cocoa"
)

var errUnsupported = errors.New("audio: not supported on this Mac")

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

// ---- Core Audio ----------------------------------------------------------------------------------------

// propAddr is AudioObjectPropertyAddress.
type propAddr struct{ Selector, Scope, Element uint32 }

const systemObject = 1 // kAudioObjectSystemObject

var (
	scopeGlobal = fourCC("glob")
	scopeOutput = fourCC("outp")

	propDefaultOutput = fourCC("dOut") // kAudioHardwarePropertyDefaultOutputDevice
	propDevices       = fourCC("dev#") // kAudioHardwarePropertyDevices
	propStreams       = fourCC("stm#") // kAudioDevicePropertyStreams
	propName          = fourCC("lnam") // kAudioObjectPropertyName (CFString)
	propUID           = fourCC("uid ") // kAudioDevicePropertyDeviceUID (CFString)
	propHidden        = fourCC("hidn") // kAudioDevicePropertyIsHidden
	propTransport     = fourCC("tran") // kAudioDevicePropertyTransportType
	propMainVolume    = fourCC("vmvc") // kAudioHardwareServiceDeviceProperty_VirtualMainVolume (Float32 0..1)
	propVolume        = fourCC("volm") // kAudioDevicePropertyVolumeScalar (per element)
	propMute          = fourCC("mute") // kAudioDevicePropertyMute (UInt32)

	transportVirtual = fourCC("virt") // kAudioDeviceTransportTypeVirtual (BlackHole, Loopback, …)
)

var ca struct {
	once     sync.Once
	ok       bool
	getSize  func(obj uint32, addr *propAddr, qualSize uint32, qual unsafe.Pointer, size *uint32) int32
	get      func(obj uint32, addr *propAddr, qualSize uint32, qual unsafe.Pointer, size *uint32, data unsafe.Pointer) int32
	set      func(obj uint32, addr *propAddr, qualSize uint32, qual unsafe.Pointer, size uint32, data unsafe.Pointer) int32
	has      func(obj uint32, addr *propAddr) bool
	settable func(obj uint32, addr *propAddr, out *uint8) int32
}

// coreAudio binds the HAL functions once (AudioToolbox is loaded too: it serves the virtual main volume).
func coreAudio() bool {
	ca.once.Do(func() {
		cocoa.Load("AudioToolbox")
		ca.ok = cocoa.Func(&ca.getSize, "CoreAudio", "AudioObjectGetPropertyDataSize") &&
			cocoa.Func(&ca.get, "CoreAudio", "AudioObjectGetPropertyData") &&
			cocoa.Func(&ca.set, "CoreAudio", "AudioObjectSetPropertyData") &&
			cocoa.Func(&ca.has, "CoreAudio", "AudioObjectHasProperty") &&
			cocoa.Func(&ca.settable, "CoreAudio", "AudioObjectIsPropertySettable")
	})
	return ca.ok
}

func osErr(what string, st int32) error {
	if st == 0 {
		return nil
	}
	return fmt.Errorf("audio: %s: OSStatus %d", what, st)
}

// getU32 reads a UInt32 (or AudioObjectID) property.
func getU32(obj uint32, a propAddr) (uint32, error) {
	if !ca.has(obj, &a) {
		return 0, errUnsupported
	}
	var v uint32
	size := uint32(4)
	return v, osErr("get property", ca.get(obj, &a, 0, nil, &size, unsafe.Pointer(&v)))
}

func setU32(obj uint32, a propAddr, v uint32) error {
	return osErr("set property", ca.set(obj, &a, 0, nil, 4, unsafe.Pointer(&v)))
}

func getF32(obj uint32, a propAddr) (float32, bool) {
	if !ca.has(obj, &a) {
		return 0, false
	}
	var v float32
	size := uint32(4)
	return v, ca.get(obj, &a, 0, nil, &size, unsafe.Pointer(&v)) == 0
}

// setF32 sets a Float32 property when it exists and is settable.
func setF32(obj uint32, a propAddr, v float32) bool {
	var ok uint8
	if !ca.has(obj, &a) || ca.settable(obj, &a, &ok) != 0 || ok == 0 {
		return false
	}
	return ca.set(obj, &a, 0, nil, 4, unsafe.Pointer(&v)) == 0
}

// getString reads a CFString property (returned retained: released here).
func getString(obj uint32, a propAddr) string {
	if !ca.has(obj, &a) {
		return ""
	}
	var cf uintptr
	size := uint32(unsafe.Sizeof(cf))
	if ca.get(obj, &a, 0, nil, &size, unsafe.Pointer(&cf)) != 0 || cf == 0 {
		return ""
	}
	s := ""
	cocoa.Pool(func() { s = cocoa.GoString(cocoa.ID(cf)) }) // CFString is toll-free bridged to NSString
	cocoa.Release(cocoa.ID(cf))
	return strings.TrimSpace(s)
}

// defaultOutput is the default playback device.
func defaultOutput() (uint32, error) {
	if !coreAudio() {
		return 0, errUnsupported
	}
	dev, err := getU32(systemObject, propAddr{propDefaultOutput, scopeGlobal, 0})
	if err == nil && dev == 0 {
		err = errors.New("audio: no playback device")
	}
	return dev, err
}

// ---- volume (PROTOCOL 16) ------------------------------------------------------------------------------

// Volume reads the default playback device's level (0..100) and mute state.
func Volume() (level int, muted bool, err error) {
	dev, err := defaultOutput()
	if err == nil {
		if v, ok := deviceVolume(dev); ok {
			m, _ := getU32(dev, propAddr{propMute, scopeOutput, 0})
			return scalarLevel(v), m != 0, nil
		}
	}
	out, serr := osa(`get volume settings`)
	if serr != nil {
		return 0, false, errors.Join(err, serr)
	}
	if level, muted, ok := parseVolumeSettings(out); ok {
		return level, muted, nil
	}
	return 0, false, errors.New("audio: this output device has no volume")
}

// deviceVolume: the virtual main volume, else the main element, else the average of channels 1 and 2.
func deviceVolume(dev uint32) (float32, bool) {
	if v, ok := getF32(dev, propAddr{propMainVolume, scopeOutput, 0}); ok {
		return v, true
	}
	if v, ok := getF32(dev, propAddr{propVolume, scopeOutput, 0}); ok {
		return v, true
	}
	l, okL := getF32(dev, propAddr{propVolume, scopeOutput, 1})
	r, okR := getF32(dev, propAddr{propVolume, scopeOutput, 2})
	switch {
	case okL && okR:
		return (l + r) / 2, true
	case okL:
		return l, true
	}
	return 0, false
}

// SetVolume sets the default playback device's level (0..100).
func SetVolume(level int) error {
	level = min(max(level, 0), 100)
	v := float32(level) / 100
	if dev, err := defaultOutput(); err == nil {
		if setF32(dev, propAddr{propMainVolume, scopeOutput, 0}, v) || setF32(dev, propAddr{propVolume, scopeOutput, 0}, v) {
			return nil
		}
		okL := setF32(dev, propAddr{propVolume, scopeOutput, 1}, v)
		if okR := setF32(dev, propAddr{propVolume, scopeOutput, 2}, v); okL || okR {
			return nil
		}
	}
	_, err := osa(`on run argv
	set volume output volume ((item 1 of argv) as integer)
end run`, strconv.Itoa(level))
	return err
}

// SetMute mutes (on) or unmutes the default playback device.
func SetMute(on bool) error {
	var v uint32
	if on {
		v = 1
	}
	if dev, err := defaultOutput(); err == nil {
		a := propAddr{propMute, scopeOutput, 0}
		var ok uint8
		if ca.has(dev, &a) && ca.settable(dev, &a, &ok) == 0 && ok != 0 && setU32(dev, a, v) == nil {
			return nil
		}
	}
	script := `set volume without output muted`
	if on {
		script = `set volume with output muted`
	}
	_, err := osa(script)
	return err
}

// osa runs a constant AppleScript (Standard Additions volume commands) with argv as data.
func osa(script string, argv ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", append([]string{"-e", script, "--"}, argv...)...) // "--": argv never read as options
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("audio: osascript: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("audio: osascript: %w", err)
	}
	return string(out), nil
}

// ---- output devices (PROTOCOL 22.3) --------------------------------------------------------------------

type macOutput struct {
	Output
	dev uint32
}

// outputs lists the playback devices the user can switch to: devices with output streams that aren't hidden or
// virtual (loopback drivers) and pass pickable. The id is the device UID (stable across reboots).
func outputs() ([]macOutput, error) {
	if !coreAudio() {
		return nil, errUnsupported
	}
	a := propAddr{propDevices, scopeGlobal, 0}
	var size uint32
	if err := osErr("list devices", ca.getSize(systemObject, &a, 0, nil, &size)); err != nil {
		return nil, err
	}
	devs := make([]uint32, size/4)
	if len(devs) == 0 {
		return nil, nil
	}
	if err := osErr("list devices", ca.get(systemObject, &a, 0, nil, &size, unsafe.Pointer(&devs[0]))); err != nil {
		return nil, err
	}
	devs = devs[:size/4]
	def, _ := getU32(systemObject, propAddr{propDefaultOutput, scopeGlobal, 0})
	out := []macOutput{}
	for _, d := range devs {
		st := propAddr{propStreams, scopeOutput, 0}
		var n uint32
		if ca.getSize(d, &st, 0, nil, &n) != 0 || n == 0 {
			continue // no output streams: an input-only device
		}
		if h, _ := getU32(d, propAddr{propHidden, scopeGlobal, 0}); h != 0 {
			continue
		}
		if t, _ := getU32(d, propAddr{propTransport, scopeGlobal, 0}); t == transportVirtual {
			continue
		}
		name, uid := getString(d, propAddr{propName, scopeGlobal, 0}), getString(d, propAddr{propUID, scopeGlobal, 0})
		if name == "" || uid == "" || !pickable(name, "", "", "") {
			continue
		}
		out = append(out, macOutput{Output{ID: uid, Name: name, Default: d == def}, d})
	}
	slices.SortStableFunc(out, func(a, b macOutput) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// Outputs lists the playback devices the user can switch to, the default marked.
func Outputs() ([]Output, error) {
	outs, err := outputs()
	list := make([]Output, 0, len(outs))
	for _, o := range outs {
		list = append(list, o.Output)
	}
	return list, err
}

// OutputName is the name of the default playback device ("" if none).
func OutputName() string {
	dev, err := defaultOutput()
	if err != nil {
		return ""
	}
	return getString(dev, propAddr{propName, scopeGlobal, 0})
}

// SetOutput makes id (one of Outputs) the default playback device; the alert sound device is left alone.
func SetOutput(id string) error {
	outs, err := outputs()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(outs, func(o macOutput) bool { return o.ID == id })
	if i < 0 {
		return ErrUnknownEndpoint
	}
	return setU32(systemObject, propAddr{propDefaultOutput, scopeGlobal, 0}, outs[i].dev)
}
