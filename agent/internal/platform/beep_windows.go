// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"sync"
	"unsafe"
)

var alertBeep struct {
	sync.Mutex
	wav []byte // kept alive while PlaySound loops over it
}

func StartAlertBeep() {
	const sndAsync, sndNoDefault, sndMemory, sndLoop = 0x1, 0x2, 0x4, 0x8
	alertBeep.Lock()
	defer alertBeep.Unlock()
	if alertBeep.wav != nil {
		return
	}
	alertBeep.wav = alertBeepWAV()
	procPlaySoundW.Call(uintptr(unsafe.Pointer(&alertBeep.wav[0])), 0, sndMemory|sndAsync|sndLoop|sndNoDefault)
}

func StopAlertBeep() {
	alertBeep.Lock()
	defer alertBeep.Unlock()
	if alertBeep.wav == nil {
		return
	}
	procPlaySoundW.Call(0, 0, 0)
	alertBeep.wav = nil
}
