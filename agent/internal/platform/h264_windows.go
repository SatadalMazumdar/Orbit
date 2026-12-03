// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"cmp"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// H.264 encoding through a Media Foundation transform (PROTOCOL 20.6): the GPU's hardware encoder (async MFT)
// first, else Microsoft's software encoder (sync MFT). Every MF call runs on one goroutine locked to an OS
// thread in the multithreaded apartment, so callers need no COM setup; Encode gives up after encodeTimeout
// instead of hanging on a stuck driver (the encoder is then unusable: reopen it).

var (
	mfplat                   = windows.NewLazySystemDLL("mfplat.dll")
	mfProcStartup            = mfplat.NewProc("MFStartup")
	mfProcCreateMediaType    = mfplat.NewProc("MFCreateMediaType")
	mfProcCreateSample       = mfplat.NewProc("MFCreateSample")
	mfProcCreateMemoryBuffer = mfplat.NewProc("MFCreateMemoryBuffer")
	mfProcTEnumEx            = mfplat.NewProc("MFTEnumEx")

	mfCategoryVideoEncoder = mustGUID("{F79EAC7D-E545-4387-BDEE-D647D7BDE42A}")
	mfMediaTypeVideo       = mustGUID("{73646976-0000-0010-8000-00AA00389B71}")
	mfFormatNV12           = mustGUID("{3231564E-0000-0010-8000-00AA00389B71}")
	mfFormatH264           = mustGUID("{34363248-0000-0010-8000-00AA00389B71}")
	mfCLSIDMSH264Encoder   = mustGUID("{6CA50344-051A-4DED-9779-A43305165E35}")

	mfMTMajorType         = mustGUID("{48EBA18E-F8C9-4687-BF11-0A74C9F96A8F}")
	mfMTSubtype           = mustGUID("{F7E34C9A-42E8-4714-B74B-CB29D72C35E5}")
	mfMTFrameSize         = mustGUID("{1652C33D-D6B2-4012-B834-72030849A37D}")
	mfMTFrameRate         = mustGUID("{C459A2E8-3D2C-4E44-B132-FEE5156C7BB0}")
	mfMTPixelAspect       = mustGUID("{C6376A1E-8D0A-4027-BE45-6D9A0AD39BB6}")
	mfMTInterlaceMode     = mustGUID("{E2724BB8-E676-4806-B4B2-A8D6EFB44CCD}")
	mfMTAvgBitrate        = mustGUID("{20332624-FB0D-4D9E-BD0D-CBF6786C102E}")
	mfMTMPEG2Profile      = mustGUID("{AD76A80B-2D5C-4E0B-B375-64E520137036}")
	mfMTSequenceHeader    = mustGUID("{3C036DE7-3AD0-4C9E-9216-EE6D6AC21CB3}")
	mfMTYUVMatrix         = mustGUID("{3E23D450-2C75-4D25-A00E-B91670D12327}")
	mfMTNominalRange      = mustGUID("{C21B8EE5-B956-4071-8DAF-325EDF5CAB11}")
	mfMTPrimaries         = mustGUID("{DBFBE4D7-0740-4EE0-8192-850AB0E21935}")
	mfMTTransferFunction  = mustGUID("{5FB0FCE9-BE5C-4935-A811-EC838F8EED93}")
	mfMTDefaultStride     = mustGUID("{644B4E48-1E02-4516-B0EB-C01CA9D49AC6}")
	mfFriendlyName        = mustGUID("{314FFBAE-5B41-4C95-9C19-4E7D586FACE3}")
	mfTransformCLSID      = mustGUID("{6821C42B-65A4-4E82-99BC-9A88205ECD0C}")
	mfTransformAsync      = mustGUID("{F81A699A-649A-497D-8C73-29F8FED6AD7A}")
	mfTransformAsyncUnlck = mustGUID("{E5666D6B-3422-4EB6-A421-DA7DB1F8E207}")
	mfLowLatency          = mustGUID("{9C27891A-ED7A-40E1-88E8-B22727A024EE}")

	mfIIDTransform      = mustGUID("{BF94C121-5B05-4E6F-8000-BA598961414D}")
	mfIIDEventGenerator = mustGUID("{2CD0BD52-BCD5-4B89-B62C-EADC0C031E7D}")
	mfIIDShutdown       = mustGUID("{97EC2EA4-0E42-4937-97AC-9D6D328824E1}")
	mfIIDCodecAPI       = mustGUID("{901DB4C7-31CE-41A2-85DC-8FA0BF41B8DA}")

	capiLowLatency     = mustGUID("{9C27891A-ED7A-40E1-88E8-B22727A024EE}")
	capiRateControl    = mustGUID("{1C0608E9-370C-4710-8A58-CB6181C42423}")
	capiMeanBitRate    = mustGUID("{F7222374-2144-4815-B550-A37F8E12EE52}")
	capiMaxBitRate     = mustGUID("{9651EAE4-39B9-4EBF-85EF-D7F444EC7465}")
	capiQualityVsSpeed = mustGUID("{98332DF8-03CD-476B-89FA-3F9E442DEC9F}")
	capiBPictures      = mustGUID("{8D390AAC-DC5C-4200-B57F-814D04BABAB2}")
	capiGOPSize        = mustGUID("{95F31B26-95A4-41AA-9303-246A7FC6EEF1}")
	capiForceKeyFrame  = mustGUID("{398C1B98-8353-475A-9EF2-8F265D260345}")
	capiBufferSize     = mustGUID("{0DB96574-B6A4-4C8B-8106-3773DE0310CD}") // VBV: the most one frame may burst
)

// vbvBits is the rate control buffer: about two frames' worth of bits, so no frame (a scroll, a key frame) is much
// bigger than the bitrate allows and the delay on a slow path stays even instead of spiking.
func vbvBits(kbps, fps int) uint64 { return uint64(kbps) * 1000 * 2 / uint64(max(fps, 1)) }

const (
	mfVersion      = 0x00020070
	mfStartupLite  = 1
	mfEncodeWait   = 500 * time.Millisecond // Encode / SetBitrate give up after this
	mfCloseWait    = 2 * time.Second
	mfEventNoWait  = 1
	mfEnumSync     = 0x01
	mfEnumHardware = 0x04
	mfEnumLocal    = 0x10
	mfEnumSorted   = 0x40

	// IMFAttributes
	mfSlotGetUINT32          = 7
	mfSlotGetBlobSize        = 14
	mfSlotGetBlob            = 15
	mfSlotGetAllocatedString = 13
	mfSlotGetGUID            = 10
	mfSlotSetUINT32          = 21
	mfSlotSetUINT64          = 22
	mfSlotSetGUID            = 24
	// IMFActivate
	mfSlotActivateObject = 33
	mfSlotShutdownObject = 34
	// IMFTransform
	mfSlotGetStreamIDs         = 5
	mfSlotGetOutputStreamInfo  = 7
	mfSlotGetAttributes        = 8
	mfSlotGetOutputAvailable   = 14
	mfSlotSetInputType         = 15
	mfSlotSetOutputType        = 16
	mfSlotGetOutputCurrentType = 18
	mfSlotProcessMessage       = 23
	mfSlotProcessInput         = 24
	mfSlotProcessOutput        = 25
	// IMFSample
	mfSlotSetSampleTime     = 36
	mfSlotSetSampleDuration = 38
	mfSlotConvertToContig   = 41
	mfSlotAddBuffer         = 42
	// IMFMediaBuffer
	mfSlotLock             = 3
	mfSlotUnlock           = 4
	mfSlotSetCurrentLength = 6
	// IMFMediaEventGenerator / IMFMediaEvent / IMFShutdown / ICodecAPI
	mfSlotGetEvent       = 3
	mfSlotEventGetType   = 33
	mfSlotEventGetStatus = 35
	mfSlotShutdown       = 3
	capiSlotSetValue     = 9

	mfMsgFlush          = 0
	mfMsgBeginStreaming = 0x10000000
	mfMsgEndStreaming   = 0x10000001
	mfMsgEndOfStream    = 0x10000002
	mfMsgStartOfStream  = 0x10000003

	mfProvidesSamples    = 0x100
	mfCanProvideSamples  = 0x200
	mfEventError         = 1
	mfEventNeedInput     = 601
	mfEventHaveOutput    = 602
	mfInterlaceProgress  = 2
	mfRateLowDelayVBR    = 4
	mfRateCBR            = 0
	mfErrNeedMoreInput   = 0xC00D6D72
	mfErrStreamChange    = 0xC00D6D61
	mfErrNotAccepting    = 0xC00D36B5
	mfErrRPCChangedMode  = 0x80010106
	mfVariantBool        = 11
	mfVariantUI4         = 19
	mfVariantTrue        = 0xFFFF
	mfClsctxInprocServer = 1
)

type mfRegType struct{ Major, Sub windows.GUID }

type mfOutputData struct {
	StreamID uint32
	Sample   unsafe.Pointer
	Status   uint32
	Events   unsafe.Pointer
}

type mfStreamInfo struct{ Flags, Size, Alignment uint32 }

// mfVariant is an OLE VARIANT (24 bytes on 64-bit Windows).
type mfVariant struct {
	VT       uint16
	_        [3]uint16
	Val      uint64
	Reserved uint64
}

type mfInput struct{ sample, buf unsafe.Pointer }

type mfEncoder struct {
	opts EncoderOptions
	info EncoderInfo

	reqs   chan func()
	quit   chan struct{}
	done   chan struct{} // the worker exited
	once   sync.Once
	failed error // set by the caller's goroutine once a call timed out

	// Owned by the worker.
	activate, mft, codec, events unsafe.Pointer
	async, streaming             bool
	inID, outID                  uint32
	provides                     bool
	outSize                      uint32
	outSample                    mfInput
	inputs                       []mfInput
	needInput                    int
	seqHeader                    []byte
	pending                      [][]byte
	notes                        []string // what the encoder accepted (the probe logs it)
}

var mfStartupOnce = sync.OnceValue(func() error {
	if err := mfProcStartup.Find(); err != nil {
		return ErrUnsupported
	}
	hr, _, _ := mfProcStartup.Call(mfVersion, mfStartupLite)
	return hrErr("MFStartup", hr)
})

// OpenH264 opens a low-latency H.264 encoder: the first hardware encoder that accepts the settings, else
// Microsoft's software encoder.
func OpenH264(o EncoderOptions) (VideoEncoder, error) {
	if o.W <= 0 || o.H <= 0 || o.W%2 != 0 || o.H%2 != 0 {
		return nil, fmt.Errorf("h264: bad size %dx%d", o.W, o.H)
	}
	o.FPS = max(1, cmp.Or(o.FPS, 60))
	o.Kbps = max(1, cmp.Or(o.Kbps, 8000))
	e := &mfEncoder{opts: o, reqs: make(chan func()), quit: make(chan struct{}), done: make(chan struct{})}
	started := make(chan error, 1)
	go e.run(started)
	if err := <-started; err != nil {
		return nil, err
	}
	return e, nil
}

// run is the worker: it opens the encoder, then runs requests until Close. The OS thread is never unlocked,
// so it ends with the goroutine.
func (e *mfEncoder) run(started chan<- error) {
	runtime.LockOSThread()
	defer close(e.done)
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err == nil || err == syscall.Errno(1) {
		defer windows.CoUninitialize()
	} else if err != syscall.Errno(mfErrRPCChangedMode) {
		started <- fmt.Errorf("h264: CoInitializeEx: %w", err)
		return
	}
	if err := e.open(); err != nil {
		e.teardown()
		started <- err
		return
	}
	started <- nil
	for {
		select {
		case f := <-e.reqs:
			f()
		case <-e.quit:
			e.teardown()
			return
		}
	}
}

// call runs f on the worker and waits up to wait for it.
func (e *mfEncoder) call(wait time.Duration, f func() error) error {
	if e.failed != nil {
		return e.failed
	}
	res := make(chan error, 1)
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case e.reqs <- func() { res <- f() }:
	case <-e.done:
		return errors.New("h264: encoder closed")
	case <-t.C:
		e.failed = errors.New("h264: encoder stalled")
		return e.failed
	}
	select {
	case err := <-res:
		return err
	case <-t.C:
		e.failed = fmt.Errorf("h264: %s did not answer within %v", e.info.Name, wait)
		return e.failed
	}
}

func (e *mfEncoder) Info() EncoderInfo { return e.info }

func (e *mfEncoder) Encode(nv12 []byte, at time.Duration, key bool) ([]byte, error) {
	if n := e.opts.W * e.opts.H * 3 / 2; len(nv12) < n {
		return nil, fmt.Errorf("h264: frame is %d bytes, want %d", len(nv12), n)
	}
	var au []byte // read only after the worker answered (a timed-out call may still write it)
	if err := e.call(mfEncodeWait, func() error {
		var err error
		au, err = e.encode(nv12, at, key)
		return err
	}); err != nil {
		return nil, err
	}
	return au, nil
}

func (e *mfEncoder) SetBitrate(kbps int) error {
	return e.call(mfEncodeWait, func() error {
		if err := e.codecSet(&capiMeanBitRate, mfVariantUI4, uint64(kbps)*1000); err != nil {
			return fmt.Errorf("h264: set bitrate: %w", err)
		}
		e.codecSet(&capiMaxBitRate, mfVariantUI4, uint64(kbps)*1000)
		if e.info.Hardware { // Microsoft's software encoder overshoots far more with a small buffer (measured)
			e.codecSet(&capiBufferSize, mfVariantUI4, vbvBits(kbps, e.opts.FPS))
		}
		e.opts.Kbps = kbps
		return nil
	})
}

func (e *mfEncoder) Close() {
	e.once.Do(func() {
		close(e.quit)
		select {
		case <-e.done:
			return
		case <-time.After(mfCloseWait):
		}
		// The worker is stuck inside the MFT (a hung driver): shutting it down from here unblocks GetEvent.
		if mft := e.mft; mft != nil {
			if s, err := queryInterface(mft, &mfIIDShutdown); err == nil {
				comCall(s, mfSlotShutdown)
				release(s)
			}
		}
		select {
		case <-e.done:
		case <-time.After(mfCloseWait):
		}
	})
}

// ---- opening ------------------------------------------------------------------------------------------------

func (e *mfEncoder) open() error {
	if err := mfStartupOnce(); err != nil {
		return err
	}
	var errs []error
	if !e.opts.Software {
		acts, err := mfEnum(mfEnumHardware | mfEnumSorted)
		if err != nil {
			errs = append(errs, err)
		}
		for i, a := range acts {
			if e.mft == nil {
				if err := e.tryActivate(a, true); err != nil {
					errs = append(errs, err)
				} else {
					acts[i] = nil // kept
				}
			}
			release(acts[i])
		}
		if e.mft != nil {
			return nil
		}
	}
	acts, err := mfEnum(mfEnumSync | mfEnumLocal | mfEnumSorted)
	if err != nil {
		errs = append(errs, err)
	}
	// Microsoft's encoder first: other sync H.264 MFTs (codec packs) are unknown quantities.
	slices.SortStableFunc(acts, func(a, b unsafe.Pointer) int {
		ma, mb := mfGetGUID(a, &mfTransformCLSID) == mfCLSIDMSH264Encoder, mfGetGUID(b, &mfTransformCLSID) == mfCLSIDMSH264Encoder
		switch {
		case ma && !mb:
			return -1
		case mb && !ma:
			return 1
		}
		return 0
	})
	for i, a := range acts {
		if e.mft == nil {
			if err := e.tryActivate(a, false); err != nil {
				errs = append(errs, err)
			} else {
				acts[i] = nil
			}
		}
		release(acts[i])
	}
	if e.mft != nil {
		return nil
	}
	// Not registered for enumeration (some N editions with the Media Feature Pack): create it directly.
	var mft unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&mfCLSIDMSH264Encoder)), 0, mfClsctxInprocServer,
		uintptr(unsafe.Pointer(&mfIIDTransform)), uintptr(unsafe.Pointer(&mft)))
	if err := hrErr("CoCreateInstance(H264 Encoder MFT)", hr); err != nil {
		errs = append(errs, err)
		return fmt.Errorf("h264: no encoder works: %w", errors.Join(errs...))
	}
	e.info = EncoderInfo{Name: "H264 Encoder MFT"}
	if err := e.configure(mft); err != nil {
		e.teardown()
		errs = append(errs, err)
		return fmt.Errorf("h264: no encoder works: %w", errors.Join(errs...))
	}
	return nil
}

// mfEnum lists the activation objects of the NV12 → H.264 encoders matching flags.
func mfEnum(flags uint32) ([]unsafe.Pointer, error) {
	in := mfRegType{mfMediaTypeVideo, mfFormatNV12}
	out := mfRegType{mfMediaTypeVideo, mfFormatH264}
	cat := mfCategoryVideoEncoder
	var arr unsafe.Pointer
	var n uint32
	var hr uintptr
	if runtime.GOARCH == "arm64" { // a 16-byte struct by value travels in two registers
		g := (*[2]uintptr)(unsafe.Pointer(&cat))
		hr, _, _ = mfProcTEnumEx.Call(g[0], g[1], uintptr(flags), uintptr(unsafe.Pointer(&in)), uintptr(unsafe.Pointer(&out)),
			uintptr(unsafe.Pointer(&arr)), uintptr(unsafe.Pointer(&n)))
	} else { // x64: by reference to a copy
		hr, _, _ = mfProcTEnumEx.Call(uintptr(unsafe.Pointer(&cat)), uintptr(flags), uintptr(unsafe.Pointer(&in)),
			uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&arr)), uintptr(unsafe.Pointer(&n)))
	}
	if err := hrErr("MFTEnumEx", hr); err != nil {
		return nil, err
	}
	if arr == nil {
		return nil, nil
	}
	acts := slices.Clone(unsafe.Slice((*unsafe.Pointer)(arr), n))
	windows.CoTaskMemFree(arr)
	return acts, nil
}

// tryActivate creates the MFT behind a and configures it; on success the encoder owns a.
func (e *mfEncoder) tryActivate(a unsafe.Pointer, hardware bool) error {
	name := mfGetString(a, &mfFriendlyName)
	var mft unsafe.Pointer
	if err := hrErr("ActivateObject", comCall(a, mfSlotActivateObject, uintptr(unsafe.Pointer(&mfIIDTransform)), uintptr(unsafe.Pointer(&mft)))); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	e.info = EncoderInfo{Name: name, Hardware: hardware}
	if err := e.configure(mft); err != nil {
		e.teardown()
		comCall(a, mfSlotShutdownObject) // the caller releases a
		e.info = EncoderInfo{}
		return fmt.Errorf("%s: %w", name, err)
	}
	e.activate = a
	return nil
}

// configure unlocks an async MFT, sets the codec properties and media types and starts streaming. On error the
// caller tears down (e.mft is set first so teardown releases it).
func (e *mfEncoder) configure(mft unsafe.Pointer) error {
	e.mft = mft
	var attrs unsafe.Pointer
	if int32(comCall(mft, mfSlotGetAttributes, uintptr(unsafe.Pointer(&attrs)))) >= 0 && attrs != nil {
		if v, ok := mfGetU32(attrs, &mfTransformAsync); ok && v != 0 {
			e.async = true
			mfSetU32(attrs, &mfTransformAsyncUnlck, 1)
		}
		mfSetU32(attrs, &mfLowLatency, 1)
		release(attrs)
	}
	if e.async {
		ev, err := queryInterface(mft, &mfIIDEventGenerator)
		if err != nil {
			return fmt.Errorf("async MFT without events: %w", err)
		}
		e.events = ev
	}
	var in, out uint32
	if int32(comCall(mft, mfSlotGetStreamIDs, 1, uintptr(unsafe.Pointer(&in)), 1, uintptr(unsafe.Pointer(&out)))) >= 0 {
		e.inID, e.outID = in, out
	}
	if c, err := queryInterface(mft, &mfIIDCodecAPI); err == nil {
		e.codec = c
	}

	o := e.opts
	type setting struct {
		name string
		api  *windows.GUID
		vt   uint16
		val  uint64
	}
	const quality = 33 // leaning to speed: NVENC 1080p took ~3.6 ms at 0, ~4.7 ms at 50, ~6.2 ms at 100
	settings := []setting{
		{"lowlatency", &capiLowLatency, mfVariantBool, mfVariantTrue},
		// CBR: NVIDIA's MFT ignores bitrate changes while streaming in LowDelayVBR (measured), not in CBR, and
		// pads nothing on a still screen.
		{"rc=cbr", &capiRateControl, mfVariantUI4, mfRateCBR},
		{"rc=lowdelayvbr", &capiRateControl, mfVariantUI4, mfRateLowDelayVBR},
		{"bitrate", &capiMeanBitRate, mfVariantUI4, uint64(o.Kbps) * 1000},
		{"maxbitrate", &capiMaxBitRate, mfVariantUI4, uint64(o.Kbps) * 1000},
		{"vbv", &capiBufferSize, mfVariantUI4, vbvBits(o.Kbps, o.FPS)},
		{"bframes=0", &capiBPictures, mfVariantUI4, 0},
		{"gop", &capiGOPSize, mfVariantUI4, uint64(o.FPS) * 30},
		{"quality", &capiQualityVsSpeed, mfVariantUI4, quality},
	}
	applied := map[string]bool{}
	apply := func() {
		for _, s := range settings {
			if applied[s.name] || (s.name == "rc=lowdelayvbr" && applied["rc=cbr"]) || (s.name == "vbv" && !e.info.Hardware) {
				continue
			}
			if e.codecSet(s.api, s.vt, s.val) == nil {
				applied[s.name] = true
			}
		}
	}
	apply()

	var err error
outType:
	for _, profile := range []uint32{100, 77, 66} {
		for _, color := range []bool{true, false} {
			if err = e.setOutputType(profile, color); err == nil {
				e.notes = append(e.notes, fmt.Sprintf("profile=%d", profile))
				if color {
					e.notes = append(e.notes, "vui=bt709")
				}
				break outType
			}
		}
	}
	if err != nil {
		return err
	}
	if err := e.setInputType(); err != nil {
		return err
	}
	apply() // some encoders only take properties once the types are set
	for _, s := range settings {
		if applied[s.name] {
			e.notes = append(e.notes, s.name)
		}
	}
	if e.async {
		e.notes = append(e.notes, "async")
	}

	var si mfStreamInfo
	if err := hrErr("GetOutputStreamInfo", comCall(mft, mfSlotGetOutputStreamInfo, uintptr(e.outID), uintptr(unsafe.Pointer(&si)))); err != nil {
		return err
	}
	e.provides = si.Flags&(mfProvidesSamples|mfCanProvideSamples) != 0
	e.outSize = max(si.Size, uint32(o.W*o.H*3/2))
	if err := hrErr("BEGIN_STREAMING", comCall(mft, mfSlotProcessMessage, mfMsgBeginStreaming, 0)); err != nil {
		return err
	}
	e.streaming = true
	return hrErr("START_OF_STREAM", comCall(mft, mfSlotProcessMessage, mfMsgStartOfStream, 0))
}

// setOutputType sets H.264 output; color also asks for BT.709 limited range in the VUI.
func (e *mfEncoder) setOutputType(profile uint32, color bool) error {
	o := e.opts
	t, err := mfVideoType(&mfFormatH264, o.W, o.H, o.FPS)
	if err != nil {
		return err
	}
	defer release(t)
	mfSetU32(t, &mfMTAvgBitrate, uint32(o.Kbps)*1000)
	mfSetU32(t, &mfMTMPEG2Profile, profile)
	if color {
		mfSetBT709(t)
	}
	return hrErr(fmt.Sprintf("SetOutputType(H264 profile %d)", profile), comCall(e.mft, mfSlotSetOutputType, uintptr(e.outID), uintptr(t), 0))
}

func (e *mfEncoder) setInputType() error {
	var err error
	for _, color := range []bool{true, false} {
		if err = e.trySetInputType(color); err == nil {
			if color {
				e.notes = append(e.notes, "bt709")
			}
			return nil
		}
	}
	return err
}

// trySetInputType sets NV12 input; color also describes it as BT.709 limited range.
func (e *mfEncoder) trySetInputType(color bool) error {
	o := e.opts
	t, err := mfVideoType(&mfFormatNV12, o.W, o.H, o.FPS)
	if err != nil {
		return err
	}
	defer release(t)
	mfSetU32(t, &mfMTDefaultStride, uint32(o.W))
	if color {
		mfSetBT709(t)
	}
	return hrErr("SetInputType(NV12)", comCall(e.mft, mfSlotSetInputType, uintptr(e.inID), uintptr(t), 0))
}

// mfSetBT709 describes a media type as BT.709 limited range.
func mfSetBT709(t unsafe.Pointer) {
	mfSetU32(t, &mfMTYUVMatrix, 1)        // MFVideoTransferMatrix_BT709
	mfSetU32(t, &mfMTNominalRange, 2)     // MFNominalRange_16_235
	mfSetU32(t, &mfMTPrimaries, 2)        // MFVideoPrimaries_BT709
	mfSetU32(t, &mfMTTransferFunction, 5) // MFVideoTransFunc_709
}

// mfVideoType creates a progressive square-pixel video media type.
func mfVideoType(sub *windows.GUID, w, h, fps int) (unsafe.Pointer, error) {
	var t unsafe.Pointer
	hr, _, _ := mfProcCreateMediaType.Call(uintptr(unsafe.Pointer(&t)))
	if err := hrErr("MFCreateMediaType", hr); err != nil {
		return nil, err
	}
	mfSetGUID(t, &mfMTMajorType, &mfMediaTypeVideo)
	mfSetGUID(t, &mfMTSubtype, sub)
	mfSetU64(t, &mfMTFrameSize, uint64(w)<<32|uint64(h))
	mfSetU64(t, &mfMTFrameRate, uint64(fps)<<32|1)
	mfSetU64(t, &mfMTPixelAspect, 1<<32|1)
	mfSetU32(t, &mfMTInterlaceMode, mfInterlaceProgress)
	return t, nil
}

// ---- encoding -----------------------------------------------------------------------------------------------

func (e *mfEncoder) encode(nv12 []byte, at time.Duration, key bool) ([]byte, error) {
	in, temp, err := e.inputSample(nv12[:e.opts.W*e.opts.H*3/2])
	if err != nil {
		return nil, err
	}
	if temp {
		defer release(in.buf)
		defer release(in.sample)
	}
	comCall(in.sample, mfSlotSetSampleTime, uintptr(int64(at/100)))
	comCall(in.sample, mfSlotSetSampleDuration, uintptr(int64(1e7)/int64(e.opts.FPS)))
	if key {
		if err := e.codecSet(&capiForceKeyFrame, mfVariantUI4, 1); err != nil {
			return nil, fmt.Errorf("h264: force key frame: %w", err)
		}
	}
	if e.async {
		err = e.encodeAsync(in.sample)
	} else {
		err = e.encodeSync(in.sample)
	}
	if err != nil {
		return nil, err
	}
	if len(e.pending) == 0 {
		return nil, nil
	}
	au := e.pending[0]
	e.pending = e.pending[1:]
	return au, nil
}

// encodeSync feeds a sync MFT, then drains it until it wants more input.
func (e *mfEncoder) encodeSync(sample unsafe.Pointer) error {
	for tries := 0; ; tries++ {
		hr := comCall(e.mft, mfSlotProcessInput, uintptr(e.inID), uintptr(sample), 0)
		if uint32(hr) == mfErrNotAccepting && tries < 3 {
			if err := e.drainSync(); err != nil {
				return err
			}
			continue
		}
		if err := hrErr("ProcessInput", hr); err != nil {
			return err
		}
		break
	}
	return e.drainSync()
}

func (e *mfEncoder) drainSync() error {
	for {
		more, err := e.output()
		if err != nil || !more {
			return err
		}
	}
}

// encodeAsync waits for the MFT to ask for input, feeds it and waits for the frame's output.
func (e *mfEncoder) encodeAsync(sample unsafe.Pointer) error {
	if err := e.pollEvents(); err != nil {
		return err
	}
	for e.needInput == 0 {
		if err := e.event(0); err != nil {
			return err
		}
	}
	if err := hrErr("ProcessInput", comCall(e.mft, mfSlotProcessInput, uintptr(e.inID), uintptr(sample), 0)); err != nil {
		return err
	}
	e.needInput--
	for n := len(e.pending); len(e.pending) == n; {
		if err := e.event(0); err != nil {
			return err
		}
	}
	return nil
}

// pollEvents handles the events already queued.
func (e *mfEncoder) pollEvents() error {
	for {
		var ev unsafe.Pointer
		hr := comCall(e.events, mfSlotGetEvent, mfEventNoWait, uintptr(unsafe.Pointer(&ev)))
		if int32(hr) < 0 {
			return nil // MF_E_NO_EVENTS_AVAILABLE
		}
		if err := e.handleEvent(ev); err != nil {
			return err
		}
	}
}

// event waits for one event of the async MFT and handles it.
func (e *mfEncoder) event(flags uintptr) error {
	var ev unsafe.Pointer
	if err := hrErr("GetEvent", comCall(e.events, mfSlotGetEvent, flags, uintptr(unsafe.Pointer(&ev)))); err != nil {
		return err
	}
	return e.handleEvent(ev)
}

func (e *mfEncoder) handleEvent(ev unsafe.Pointer) error {
	var typ uint32
	var status uintptr
	comCall(ev, mfSlotEventGetType, uintptr(unsafe.Pointer(&typ)))
	comCall(ev, mfSlotEventGetStatus, uintptr(unsafe.Pointer(&status)))
	release(ev)
	if err := hrErr(fmt.Sprintf("encoder event %d", typ), uintptr(uint32(status))); err != nil {
		return err
	}
	switch typ {
	case mfEventNeedInput:
		e.needInput++
	case mfEventHaveOutput:
		_, err := e.output()
		return err
	case mfEventError:
		return errors.New("h264: encoder error event")
	}
	return nil
}

// output runs ProcessOutput once; more is false when the MFT needs more input.
func (e *mfEncoder) output() (more bool, err error) {
	buf := mfOutputData{StreamID: e.outID}
	if !e.provides {
		if e.outSample.sample == nil {
			s, err := mfNewSample(e.outSize)
			if err != nil {
				return false, err
			}
			e.outSample = s
		}
		comCall(e.outSample.buf, mfSlotSetCurrentLength, 0)
		buf.Sample = e.outSample.sample
	}
	var status uint32
	hr := comCall(e.mft, mfSlotProcessOutput, 0, 1, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&status)))
	release(buf.Events)
	if e.provides && buf.Sample != nil {
		defer release(buf.Sample)
	}
	switch uint32(hr) {
	case mfErrNeedMoreInput:
		return false, nil
	case mfErrStreamChange: // take the encoder's new output type
		var t unsafe.Pointer
		if err := hrErr("GetOutputAvailableType", comCall(e.mft, mfSlotGetOutputAvailable, uintptr(e.outID), 0, uintptr(unsafe.Pointer(&t)))); err != nil {
			return false, err
		}
		defer release(t)
		e.seqHeader = nil
		return true, hrErr("SetOutputType", comCall(e.mft, mfSlotSetOutputType, uintptr(e.outID), uintptr(t), 0))
	}
	if err := hrErr("ProcessOutput", hr); err != nil {
		return false, err
	}
	if buf.Sample == nil {
		return true, nil
	}
	au, err := mfSampleBytes(buf.Sample)
	if err != nil {
		return false, err
	}
	if len(au) > 0 {
		e.pending = append(e.pending, e.annexB(au))
	}
	return true, nil
}

// annexB makes an encoder's output an Annex B access unit with SPS and PPS in front of every IDR.
func (e *mfEncoder) annexB(au []byte) []byte {
	if !isAnnexB(au) {
		if b := avccToAnnexB(nil, au); b != nil {
			au = b
		}
	}
	if IsKeyAU(au) && !hasNAL(au, 7) {
		if e.seqHeader == nil {
			var t unsafe.Pointer
			if int32(comCall(e.mft, mfSlotGetOutputCurrentType, uintptr(e.outID), uintptr(unsafe.Pointer(&t)))) >= 0 {
				e.seqHeader = seqHeaderAnnexB(mfGetBlob(t, &mfMTSequenceHeader))
				release(t)
			}
		}
		if e.seqHeader != nil {
			au = append(slices.Clip(e.seqHeader), au...)
		}
	}
	return au
}

// inputSample copies nv12 into a sample the MFT no longer holds (pooled); temp: the caller releases it.
func (e *mfEncoder) inputSample(nv12 []byte) (in mfInput, temp bool, err error) {
	found := false
	for _, s := range e.inputs {
		if mfRefs(s.sample) == 1 && mfRefs(s.buf) == 2 { // ours (+ the sample's hold on its buffer)
			in, found = s, true
			break
		}
	}
	if !found {
		if in, err = mfNewSample(uint32(len(nv12))); err != nil {
			return in, false, err
		}
		if len(e.inputs) < 4 {
			e.inputs = append(e.inputs, in)
		} else {
			temp = true
		}
	}
	var p unsafe.Pointer
	var maxLen, cur uint32
	if err := hrErr("IMFMediaBuffer::Lock", comCall(in.buf, mfSlotLock, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&maxLen)), uintptr(unsafe.Pointer(&cur)))); err != nil {
		return in, temp, err
	}
	copy(unsafe.Slice((*byte)(p), maxLen), nv12)
	comCall(in.buf, mfSlotUnlock)
	comCall(in.buf, mfSlotSetCurrentLength, uintptr(len(nv12)))
	return in, temp, nil
}

// mfRefs is obj's reference count.
func mfRefs(obj unsafe.Pointer) uintptr {
	n := comCall(obj, 1) // AddRef
	comCall(obj, slotRelease)
	return n - 1
}

// mfNewSample creates a sample holding one memory buffer of size bytes.
func mfNewSample(size uint32) (mfInput, error) {
	var s mfInput
	hr, _, _ := mfProcCreateMemoryBuffer.Call(uintptr(size), uintptr(unsafe.Pointer(&s.buf)))
	if err := hrErr("MFCreateMemoryBuffer", hr); err != nil {
		return s, err
	}
	hr, _, _ = mfProcCreateSample.Call(uintptr(unsafe.Pointer(&s.sample)))
	if err := hrErr("MFCreateSample", hr); err != nil {
		release(s.buf)
		return mfInput{}, err
	}
	if err := hrErr("AddBuffer", comCall(s.sample, mfSlotAddBuffer, uintptr(s.buf))); err != nil {
		release(s.sample)
		release(s.buf)
		return mfInput{}, err
	}
	return s, nil
}

// mfSampleBytes copies a sample's data.
func mfSampleBytes(sample unsafe.Pointer) ([]byte, error) {
	var buf unsafe.Pointer
	if err := hrErr("ConvertToContiguousBuffer", comCall(sample, mfSlotConvertToContig, uintptr(unsafe.Pointer(&buf)))); err != nil {
		return nil, err
	}
	defer release(buf)
	var p unsafe.Pointer
	var maxLen, cur uint32
	if err := hrErr("IMFMediaBuffer::Lock", comCall(buf, mfSlotLock, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&maxLen)), uintptr(unsafe.Pointer(&cur)))); err != nil {
		return nil, err
	}
	out := slices.Clone(unsafe.Slice((*byte)(p), cur))
	comCall(buf, mfSlotUnlock)
	return out, nil
}

// codecSet sets an ICodecAPI property.
func (e *mfEncoder) codecSet(api *windows.GUID, vt uint16, val uint64) error {
	if e.codec == nil {
		return errors.New("no ICodecAPI")
	}
	v := mfVariant{VT: vt, Val: val}
	return hrErr("ICodecAPI::SetValue", comCall(e.codec, capiSlotSetValue, uintptr(unsafe.Pointer(api)), uintptr(unsafe.Pointer(&v))))
}

// teardown stops streaming and releases everything (worker only).
func (e *mfEncoder) teardown() {
	if e.mft != nil && e.streaming {
		comCall(e.mft, mfSlotProcessMessage, mfMsgEndOfStream, 0)
		comCall(e.mft, mfSlotProcessMessage, mfMsgFlush, 0)
		comCall(e.mft, mfSlotProcessMessage, mfMsgEndStreaming, 0)
		e.streaming = false
	}
	for _, s := range append(e.inputs, e.outSample) {
		release(s.sample)
		release(s.buf)
	}
	e.inputs, e.outSample = nil, mfInput{}
	release(e.codec)
	release(e.events)
	e.codec, e.events = nil, nil
	if e.activate != nil {
		comCall(e.activate, mfSlotShutdownObject)
		release(e.mft)
		release(e.activate)
	} else if e.mft != nil {
		if s, err := queryInterface(e.mft, &mfIIDShutdown); err == nil {
			comCall(s, mfSlotShutdown)
			release(s)
		}
		release(e.mft)
	}
	e.mft, e.activate = nil, nil
	e.async, e.needInput, e.pending, e.seqHeader, e.notes = false, 0, nil, nil, nil
}

// ---- IMFAttributes helpers ------------------------------------------------------------------------------------

func mfSetU32(obj unsafe.Pointer, key *windows.GUID, v uint32) error {
	return hrErr("SetUINT32", comCall(obj, mfSlotSetUINT32, uintptr(unsafe.Pointer(key)), uintptr(v)))
}

func mfSetU64(obj unsafe.Pointer, key *windows.GUID, v uint64) error {
	return hrErr("SetUINT64", comCall(obj, mfSlotSetUINT64, uintptr(unsafe.Pointer(key)), uintptr(v)))
}

func mfSetGUID(obj unsafe.Pointer, key, v *windows.GUID) error {
	return hrErr("SetGUID", comCall(obj, mfSlotSetGUID, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(v))))
}

func mfGetU32(obj unsafe.Pointer, key *windows.GUID) (uint32, bool) {
	var v uint32
	ok := int32(comCall(obj, mfSlotGetUINT32, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&v)))) >= 0
	return v, ok
}

func mfGetGUID(obj unsafe.Pointer, key *windows.GUID) windows.GUID {
	var g windows.GUID
	comCall(obj, mfSlotGetGUID, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&g)))
	return g
}

func mfGetString(obj unsafe.Pointer, key *windows.GUID) string {
	var p *uint16
	var n uint32
	if int32(comCall(obj, mfSlotGetAllocatedString, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&n)))) < 0 || p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	windows.CoTaskMemFree(unsafe.Pointer(p))
	return s
}

func mfGetBlob(obj unsafe.Pointer, key *windows.GUID) []byte {
	var n uint32
	if int32(comCall(obj, mfSlotGetBlobSize, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&n)))) < 0 || n == 0 {
		return nil
	}
	b := make([]byte, n)
	if int32(comCall(obj, mfSlotGetBlob, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&b[0])), uintptr(n), uintptr(unsafe.Pointer(&n)))) < 0 {
		return nil
	}
	return b[:n]
}
