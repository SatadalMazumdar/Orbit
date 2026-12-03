// SPDX-License-Identifier: GPL-3.0-or-later

package audio

// Groups lists render and capture endpoints grouped by physical device.
// SetDefault makes id the default endpoint (console + communications).
// VirtualMic / MicName / StartCapture / StartPlayback carry a remote mic (stream_windows.go).
// UseCableMic makes the cable the default microphone while a remote mic plays (cablemic_windows.go); InitCableMic
// undoes a switch left by a crash, FlushCableMic restores a pending one at quit.
// Volume / SetVolume / SetMute read and change the default playback device (0..100, mute).
// LoopbackAvailable / HasOutput / StartLoopback / StartRender carry phone ↔ PC audio (PROTOCOL 29, loopback_windows.go).
//
// Implemented in audio_windows.go; audio_other.go returns errors / empty lists.
var (
	_ = Groups
	_ = SetDefault
	_ = Volume
	_ = SetVolume
	_ = SetMute
	_ = VirtualMic
	_ = MicName
	_ = StartCapture
	_ = StartPlayback
	_ = UseCableMic
	_ = InitCableMic
	_ = FlushCableMic
	_ = LoopbackAvailable
	_ = HasOutput
	_ = StartLoopback
	_ = StartRender
)
