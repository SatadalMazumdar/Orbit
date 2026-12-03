// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"errors"
	"fmt"
	"time"
	"unsafe"
)

// Phone ↔ PC audio (PROTOCOL 29): StartLoopback captures what the default output plays (WASAPI loopback, shared
// mode, the device's own mix format converted in Go to 48 kHz stereo PCM16); StartRender plays PCM16 of a given
// rate and channel count on a render endpoint (AUTOCONVERTPCM lets Windows fit it to the device).

const (
	streamflagsLoopback  = 0x00020000
	slotACGetMixFormat   = 8
	waveFormatPCM        = 1
	waveFormatFloat      = 3
	waveFormatExtensible = 0xFFFE
	loopbackBuf          = 200 * 10000 // REFERENCE_TIME: capacity only
	loopbackPoll         = 5 * time.Millisecond
	defaultCheck         = time.Second
	renderBufFmt         = 300 * 10000
)

var errDefaultChanged = errors.New("the default output changed")

// LoopbackAvailable: Windows can capture what its default output plays.
func LoopbackAvailable() bool { return true }

// HasOutput reports whether there is a default playback device.
func HasOutput() bool {
	found := false
	withCOM(func() error {
		en, err := newEnumerator()
		if err != nil {
			return err
		}
		defer release(en)
		found = defaultID(en, eRender, eConsole) != ""
		return nil
	})
	return found
}

// mixFormat reads a WAVEFORMATEX(TENSIBLE) Windows allocated.
func mixFormat(p unsafe.Pointer) (PCMFormat, error) {
	wf := (*waveFormatEx)(p)
	f := PCMFormat{Rate: int(wf.samplesPerSec), Channels: int(wf.channels), Bits: int(wf.bitsPerSample)}
	switch wf.formatTag {
	case waveFormatPCM:
	case waveFormatFloat:
		f.Float = true
	case waveFormatExtensible:
		if wf.cbSize < 22 {
			return f, errors.New("short WAVEFORMATEXTENSIBLE")
		}
		sub := *(*uint32)(unsafe.Add(p, 24)) // SubFormat.Data1: 1 = PCM, 3 = IEEE float
		switch sub {
		case waveFormatPCM:
		case waveFormatFloat:
			f.Float = true
		default:
			return f, fmt.Errorf("mix format subtype %#x", sub)
		}
	default:
		return f, fmt.Errorf("mix format tag %#x", wf.formatTag)
	}
	if !f.Valid() {
		return f, fmt.Errorf("mix format %+v", f)
	}
	return f, nil
}

// StartLoopback captures the default output as 48 kHz stereo PCM16 and calls onPCM with each packet (a fresh
// slice) on the capture thread; onPCM must not block. Nothing is delivered while nothing plays (the caller fills
// silence). When the default output changes the capture follows it.
func StartLoopback(onPCM func([]byte)) (Stream, error) {
	s := &stream{stop: make(chan struct{}), done: make(chan struct{})}
	err := s.run("loopback capture", func(p *pipe, ready func(error)) error {
		for {
			err := loopbackOnce(s, p, onPCM, ready) // ready reports only the first start
			if !errors.Is(err, errDefaultChanged) {
				return err
			}
			// release this device's objects and open the new default
			if p.capStarted {
				comCall(p.capClient, slotACStop)
				p.capStarted = false
			}
			for _, o := range []*unsafe.Pointer{&p.capSvc, &p.capClient, &p.capDev} {
				release(*o)
				*o = nil
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func loopbackOnce(s *stream, p *pipe, onPCM func([]byte), ready func(error)) error {
	id := defaultID(p.en, eRender, eConsole)
	if id == "" {
		err := errors.New("no playback device")
		ready(err)
		return err
	}
	var err error
	if p.capDev, err = getDevice(p.en, id); err != nil {
		ready(err)
		return err
	}
	var ac unsafe.Pointer
	if err := hrErr("Activate IAudioClient", comCall(p.capDev, slotDevActivate, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0,
		uintptr(unsafe.Pointer(&ac)))); err != nil {
		ready(err)
		return err
	}
	if ac == nil {
		err := errors.New("Activate IAudioClient: nil")
		ready(err)
		return err
	}
	p.capClient = ac
	var mf unsafe.Pointer
	if err := hrErr("GetMixFormat", comCall(ac, slotACGetMixFormat, uintptr(unsafe.Pointer(&mf)))); err != nil || mf == nil {
		err = errors.Join(err, errors.New("no mix format"))
		ready(err)
		return err
	}
	f, ferr := mixFormat(mf)
	hr := comCall(ac, slotACInitialize, 0 /* shared */, streamflagsLoopback, loopbackBuf, 0, uintptr(mf), 0)
	procCoTaskMemFree.Call(uintptr(mf))
	if ferr != nil {
		ready(ferr)
		return ferr
	}
	if err := hrErr("loopback Initialize", hr); err != nil {
		ready(err)
		return err
	}
	if p.capSvc, err = service(ac, &iidIAudioCaptureClient); err != nil {
		ready(err)
		return err
	}
	if err := hrErr("loopback Start", comCall(ac, slotACStart)); err != nil {
		ready(err)
		return err
	}
	p.capStarted = true
	ready(nil)
	conv := NewConverter(f)
	fb := f.frameBytes()
	check := time.Now()
	for {
		select {
		case <-s.stop:
			return nil
		default:
		}
		time.Sleep(loopbackPoll)
		if time.Since(check) >= defaultCheck {
			check = time.Now()
			if now := defaultID(p.en, eRender, eConsole); now != "" && now != id {
				return errDefaultChanged
			}
		}
		for {
			var next uint32
			if err := hrErr("loopback GetNextPacketSize", comCall(p.capSvc, slotGetNextPacketSize, uintptr(unsafe.Pointer(&next)))); err != nil {
				if now := defaultID(p.en, eRender, eConsole); now != "" && now != id {
					return errDefaultChanged // the old device went away
				}
				return err
			}
			if next == 0 {
				break
			}
			var data unsafe.Pointer
			var frames, flags uint32
			hr := comCall(p.capSvc, slotGetBuffer, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)),
				uintptr(unsafe.Pointer(&flags)), 0, 0)
			if uint32(hr) == audclntSBufferEmpty {
				break
			}
			if err := hrErr("loopback GetBuffer", hr); err != nil {
				return err
			}
			buf := make([]byte, int(frames)*fb)
			if flags&bufferflagsSilent == 0 && data != nil {
				copy(buf, unsafe.Slice((*byte)(data), len(buf)))
			}
			if err := hrErr("loopback ReleaseBuffer", comCall(p.capSvc, slotReleaseBuffer, uintptr(frames))); err != nil {
				return err
			}
			if out := conv.Convert(buf); len(out) > 0 {
				onPCM(out)
			}
		}
	}
}

// StartRender plays PCM16LE of rate / channels written with Write on the render endpoint id ("" = the default
// output) until Stop. id must be an enumerated endpoint. Writes are dropped while the player is behind; at most
// 160 ms is queued in the device buffer.
func StartRender(id string, rate, channels int) (Player, error) {
	if rate < 8000 || rate > 192000 || channels < 1 || channels > 2 {
		return nil, errors.New("audio: unsupported render format")
	}
	if id != "" {
		if err := withCOM(func() error { return enumerated(id, eRender) }); err != nil {
			return nil, err
		}
	}
	fb := channels * 2
	wf := waveFormatEx{formatTag: waveFormatPCM, channels: uint16(channels), samplesPerSec: uint32(rate),
		avgBytesPerSec: uint32(rate * fb), blockAlign: uint16(fb), bitsPerSample: 16}
	target, prime := uint32(rate*160/1000), uint32(rate*60/1000)
	s := &stream{stop: make(chan struct{}), done: make(chan struct{}), pcm: make(chan []byte, 64)}
	err := s.run("render", func(p *pipe, ready func(error)) error {
		dev := id
		if dev == "" {
			if dev = defaultID(p.en, eRender, eConsole); dev == "" {
				return errors.New("no playback device")
			}
		}
		var err error
		if p.renDev, err = getDevice(p.en, dev); err != nil {
			return err
		}
		var ac unsafe.Pointer
		if err := hrErr("Activate IAudioClient", comCall(p.renDev, slotDevActivate, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0,
			uintptr(unsafe.Pointer(&ac)))); err != nil {
			return err
		}
		if ac == nil {
			return errors.New("Activate IAudioClient: nil")
		}
		p.renClient = ac
		if err := hrErr("render Initialize", comCall(ac, slotACInitialize, 0, uintptr(streamflagsAutoConvert|streamflagsSRCDefault),
			renderBufFmt, 0, uintptr(unsafe.Pointer(&wf)), 0)); err != nil {
			return err
		}
		if err := hrErr("render GetBufferSize", comCall(ac, slotACGetBufferSize, uintptr(unsafe.Pointer(&p.renFrames)))); err != nil {
			return err
		}
		if p.renSvc, err = service(ac, &iidIAudioRenderClient); err != nil {
			return err
		}
		w := fmtWriter{p: p, fb: fb, target: target, prime: prime}
		if err := w.write(nil, 0); err != nil {
			return err
		}
		if err := hrErr("render Start", comCall(ac, slotACStart)); err != nil {
			return err
		}
		p.renRun = true
		ready(nil)
		for {
			select {
			case <-s.stop:
				return nil
			case b := <-s.pcm:
				if n := len(b) / fb; n > 0 {
					if err := w.write(b, uint32(n)); err != nil {
						return err
					}
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// fmtWriter is pipe.write for a frame size other than pcmFormat's.
type fmtWriter struct {
	p             *pipe
	fb            int
	target, prime uint32
}

func (w fmtWriter) write(data []byte, frames uint32) error {
	p := w.p
	var padding uint32
	if err := hrErr("render GetCurrentPadding", comCall(p.renClient, slotACGetCurrentPadding, uintptr(unsafe.Pointer(&padding)))); err != nil {
		return err
	}
	var prime uint32
	if padding == 0 {
		prime = w.prime
	}
	limit := min(w.target, p.renFrames)
	if padding+prime >= limit {
		return nil
	}
	n := min(frames, limit-padding-prime)
	total := prime + n
	if total == 0 {
		return nil
	}
	var buf unsafe.Pointer
	if err := hrErr("render GetBuffer", comCall(p.renSvc, slotGetBuffer, uintptr(total), uintptr(unsafe.Pointer(&buf)))); err != nil {
		return err
	}
	flags := uintptr(0)
	if n == 0 || buf == nil {
		flags = bufferflagsSilent
	} else {
		dst := unsafe.Slice((*byte)(buf), int(total)*w.fb)
		clear(dst[:int(prime)*w.fb])
		copy(dst[int(prime)*w.fb:], data[:int(n)*w.fb])
	}
	return hrErr("render ReleaseBuffer", comCall(p.renSvc, slotReleaseBuffer, uintptr(total), flags))
}
