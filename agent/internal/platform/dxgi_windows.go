// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"errors"
	"fmt"
	"image"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DXGI Desktop Duplication of one monitor (PROTOCOL 20.6). The D3D11 device lives on the adapter that drives
// the monitor (DuplicateOutput fails across GPUs). Each new desktop image is copied on the GPU into last, then
// the requested region into a staging texture that is mapped for the CPU. The desktop image never contains the
// pointer. Rotated monitors are not handled: the image comes in the panel's native orientation. No COM
// apartment is needed (D3D11/DXGI are not apartment bound), so any goroutine may call Next.

var (
	ddDXGI              = windows.NewLazySystemDLL("dxgi.dll")
	ddProcCreateFactory = ddDXGI.NewProc("CreateDXGIFactory1")
	ddProcCreateDevice  = windows.NewLazySystemDLL("d3d11.dll").NewProc("D3D11CreateDevice")

	ddIIDFactory1  = mustGUID("{770AAE78-F26F-4DBA-A829-253C83D1B387}")
	ddIIDOutput1   = mustGUID("{00CDDEA8-939B-4B83-A340-A685226666CC}")
	ddIIDOutput5   = mustGUID("{80A07424-AB52-42EB-833C-0C42FD282D98}")
	ddIIDTexture2D = mustGUID("{6F15AAF2-D208-4E89-9AB4-489535D34F9C}")
)

const (
	ddSlotEnumAdapters1         = 12 // IDXGIFactory1
	ddSlotEnumOutputs           = 7  // IDXGIAdapter
	ddSlotOutputGetDesc         = 7  // IDXGIOutput
	ddSlotDuplicateOutput       = 22 // IDXGIOutput1
	ddSlotDuplicateOutput1      = 26 // IDXGIOutput5
	ddSlotDuplGetDesc           = 7  // IDXGIOutputDuplication
	ddSlotAcquireNextFrame      = 8
	ddSlotGetFrameDirtyRects    = 9
	ddSlotGetFrameMoveRects     = 10
	ddSlotReleaseFrame          = 14
	ddSlotCreateTexture2D       = 5  // ID3D11Device
	ddSlotTexGetDesc            = 10 // ID3D11Texture2D
	ddSlotMap                   = 14 // ID3D11DeviceContext
	ddSlotUnmap                 = 15
	ddSlotCopySubresourceRegion = 46
	ddSlotCopyResource          = 47

	ddDriverTypeUnknown = 0
	ddCreateBGRASupport = 0x20
	ddSDKVersion        = 7
	ddFormatBGRA        = 87 // DXGI_FORMAT_B8G8R8A8_UNORM
	ddUsageStaging      = 3
	ddCPUAccessRead     = 0x20000
	ddMapRead           = 1

	ddErrNotFound      = 0x887A0002
	ddErrWaitTimeout   = 0x887A0027
	ddErrNotAvailable  = 0x887A0022 // DXGI_ERROR_NOT_CURRENTLY_AVAILABLE
	ddErrSessionDiscon = 0x887A0028
	ddErrAccessDenied  = 0x80070005 // E_ACCESSDENIED: secure desktop (UAC, lock screen)
)

type ddOutputDesc struct {
	DeviceName               [32]uint16
	Left, Top, Right, Bottom int32
	Attached                 int32
	Rotation                 uint32
	Monitor                  uintptr
}

type ddDuplDesc struct {
	Width, Height              uint32
	RefreshNum, RefreshDen     uint32
	Format, Scanline, Scaling  uint32
	Rotation                   uint32
	DesktopImageInSystemMemory int32
}

type ddFrameInfo struct {
	LastPresentTime           int64
	LastMouseUpdateTime       int64
	AccumulatedFrames         uint32
	RectsCoalesced            int32
	ProtectedContentMaskedOut int32
	PointerX, PointerY        int32
	PointerVisible            int32
	TotalMetadataBufferSize   uint32
	PointerShapeBufferSize    uint32
}

type ddTexDesc struct {
	Width, Height, MipLevels, ArraySize, Format, SampleCount, SampleQuality uint32
	Usage, BindFlags, CPUAccessFlags, MiscFlags                             uint32
}

type ddMapped struct {
	Data                 unsafe.Pointer
	RowPitch, DepthPitch uint32
}

type ddBox struct{ Left, Top, Front, Right, Bottom, Back uint32 }

type ddRect struct{ Left, Top, Right, Bottom int32 }

type ddMoveRect struct {
	SrcX, SrcY int32
	Dst        ddRect
}

type ddDuplicator struct {
	mu                sync.Mutex
	device, ctx, dupl unsafe.Pointer
	w, h              int            // desktop image size
	last              unsafe.Pointer // DEFAULT texture: the latest desktop image
	have              bool           // last holds an image
	staging           unsafe.Pointer // region-sized, CPU readable
	sw, sh            int
	staged            image.Rectangle   // the region staging holds (empty: nothing valid)
	dirty             []image.Rectangle // desktop areas changed since staging was updated
	dirtyAll          bool
	meta              []byte
	mapped            bool
	region            image.Rectangle // of the mapped frame
	frame             Frame
	api               string // how it duplicates (the probe logs it)
	images            int    // desktop images kept
}

// OpenDuplicator starts duplicating m (physical desktop px, as Monitors returns them).
func OpenDuplicator(m Monitor) (Duplicator, error) {
	if err := ddProcCreateFactory.Find(); err != nil {
		return nil, ErrUnsupported
	}
	var factory unsafe.Pointer
	hr, _, _ := ddProcCreateFactory.Call(uintptr(unsafe.Pointer(&ddIIDFactory1)), uintptr(unsafe.Pointer(&factory)))
	if err := hrErr("CreateDXGIFactory1", hr); err != nil {
		return nil, err
	}
	defer release(factory)
	adapter, output, err := ddFindOutput(factory, m)
	if err != nil {
		return nil, err
	}
	defer release(adapter)
	defer release(output)

	d := &ddDuplicator{}
	var level uint32
	hr, _, _ = ddProcCreateDevice.Call(uintptr(adapter), ddDriverTypeUnknown, 0, ddCreateBGRASupport, 0, 0, ddSDKVersion,
		uintptr(unsafe.Pointer(&d.device)), uintptr(unsafe.Pointer(&level)), uintptr(unsafe.Pointer(&d.ctx)))
	if err := hrErr("D3D11CreateDevice", hr); err != nil {
		return nil, err
	}
	// DuplicateOutput1 (Windows 10 1703+) asked for BGRA converts an HDR / advanced colour desktop (FP16) to SDR;
	// plain DuplicateOutput is the fallback.
	hr = 0x80004002 // E_NOINTERFACE
	if out5, err := queryInterface(output, &ddIIDOutput5); err == nil {
		formats := [1]uint32{ddFormatBGRA}
		hr = comCall(out5, ddSlotDuplicateOutput1, uintptr(d.device), 0, 1, uintptr(unsafe.Pointer(&formats[0])), uintptr(unsafe.Pointer(&d.dupl)))
		release(out5)
	}
	d.api = "DuplicateOutput1"
	if int32(hr) < 0 {
		d.api = fmt.Sprintf("DuplicateOutput (DuplicateOutput1: 0x%08X)", uint32(hr))
		out1, err := queryInterface(output, &ddIIDOutput1)
		if err != nil {
			d.Close()
			return nil, fmt.Errorf("IDXGIOutput1: %w", err)
		}
		hr = comCall(out1, ddSlotDuplicateOutput, uintptr(d.device), uintptr(unsafe.Pointer(&d.dupl)))
		release(out1)
	}
	if err := hrErr("DuplicateOutput", hr); err != nil {
		d.Close()
		switch uint32(hr) {
		case ddErrAccessDenied, ddErrNotAvailable, ddErrSessionDiscon:
			return nil, fmt.Errorf("%w: %v", ErrCaptureLost, err)
		}
		return nil, err
	}
	var dd ddDuplDesc
	comCall(d.dupl, ddSlotDuplGetDesc, uintptr(unsafe.Pointer(&dd)))
	d.w, d.h = int(dd.Width), int(dd.Height)
	return d, nil
}

// ddFindOutput returns the adapter and output whose desktop rectangle is m's.
func ddFindOutput(factory unsafe.Pointer, m Monitor) (adapter, output unsafe.Pointer, err error) {
	var seen []string
	for i := 0; ; i++ {
		var a unsafe.Pointer
		if hr := comCall(factory, ddSlotEnumAdapters1, uintptr(i), uintptr(unsafe.Pointer(&a))); uint32(hr) == ddErrNotFound {
			break
		} else if err := hrErr("EnumAdapters1", hr); err != nil {
			return nil, nil, err
		}
		for j := 0; ; j++ {
			var o unsafe.Pointer
			if hr := comCall(a, ddSlotEnumOutputs, uintptr(j), uintptr(unsafe.Pointer(&o))); int32(hr) < 0 {
				break
			}
			var od ddOutputDesc
			if hr := comCall(o, ddSlotOutputGetDesc, uintptr(unsafe.Pointer(&od))); int32(hr) >= 0 && od.Attached != 0 {
				if int(od.Left) == m.X && int(od.Top) == m.Y && int(od.Right-od.Left) == m.Width && int(od.Bottom-od.Top) == m.Height {
					return a, o, nil
				}
				seen = append(seen, fmt.Sprintf("%d,%d %dx%d", od.Left, od.Top, od.Right-od.Left, od.Bottom-od.Top))
			}
			release(o)
		}
		release(a)
	}
	return nil, nil, fmt.Errorf("desktop duplication: no output at %d,%d %dx%d (outputs: %v)", m.X, m.Y, m.Width, m.Height, seen)
}

func (d *ddDuplicator) Next(region image.Rectangle, timeout time.Duration) (Frame, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dupl == nil {
		return Frame{}, false, ErrCaptureLost
	}
	region = region.Intersect(image.Rect(0, 0, d.w, d.h))
	if region.Empty() {
		return Frame{}, false, errors.New("screen capture: empty region")
	}
	if !d.have { // the first image comes at once; don't hand out an empty one
		timeout = max(timeout, 250*time.Millisecond)
	}
	changed, err := d.acquire(timeout)
	if err != nil {
		return Frame{}, false, err
	}
	if d.last == nil {
		return Frame{}, false, nil
	}
	if !changed && d.mapped && region == d.region {
		return d.frame, false, nil
	}
	changed = changed || region != d.region
	d.unmap()
	rw, rh := region.Dx(), region.Dy()
	if d.staging == nil || d.sw != rw || d.sh != rh {
		release(d.staging)
		d.staging = nil
		desc := ddTexDesc{Width: uint32(rw), Height: uint32(rh), MipLevels: 1, ArraySize: 1, Format: ddFormatBGRA,
			SampleCount: 1, Usage: ddUsageStaging, CPUAccessFlags: ddCPUAccessRead}
		hr := comCall(d.device, ddSlotCreateTexture2D, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&d.staging)))
		if err := hrErr("CreateTexture2D", hr); err != nil {
			d.staging = nil
			return Frame{}, false, fmt.Errorf("%w: %v", ErrCaptureLost, err)
		}
		d.sw, d.sh, d.staged = rw, rh, image.Rectangle{}
	}
	d.stage(region)
	var m ddMapped
	if err := hrErr("Map", comCall(d.ctx, ddSlotMap, uintptr(d.staging), 0, ddMapRead, 0, uintptr(unsafe.Pointer(&m)))); err != nil {
		return Frame{}, false, fmt.Errorf("%w: %v", ErrCaptureLost, err) // device removed or reset
	}
	d.mapped, d.region = true, region
	d.frame = Frame{Pix: unsafe.Slice((*byte)(m.Data), int(m.RowPitch)*rh), Stride: int(m.RowPitch), W: rw, H: rh, BGRA: true}
	return d.frame, changed, nil
}

// stage brings staging up to date with region of last. Reading back over PCIe is the slow part (a 1080p frame
// takes ~5 ms on a PCIe x8 GPU at idle clocks), so only what changed since the last update is copied.
func (d *ddDuplicator) stage(region image.Rectangle) {
	copyRect := func(r image.Rectangle) {
		box := ddBox{uint32(r.Min.X), uint32(r.Min.Y), 0, uint32(r.Max.X), uint32(r.Max.Y), 1}
		comCall(d.ctx, ddSlotCopySubresourceRegion, uintptr(d.staging), 0, uintptr(r.Min.X-region.Min.X),
			uintptr(r.Min.Y-region.Min.Y), 0, uintptr(d.last), 0, uintptr(unsafe.Pointer(&box)))
	}
	if d.dirtyAll || d.staged != region || len(d.dirty) > 64 {
		copyRect(region)
	} else {
		for _, r := range d.dirty {
			if r = r.Intersect(region); !r.Empty() {
				copyRect(r)
			}
		}
	}
	d.staged, d.dirty, d.dirtyAll = region, d.dirty[:0], false
}

// acquire waits up to timeout for a new desktop image and copies it into last. Pointer-only updates do not
// count: it keeps waiting for the rest of timeout.
func (d *ddDuplicator) acquire(timeout time.Duration) (bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		ms := max(0, (time.Until(deadline)+time.Millisecond-1)/time.Millisecond)
		var info ddFrameInfo
		var res unsafe.Pointer
		hr := comCall(d.dupl, ddSlotAcquireNextFrame, uintptr(ms), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&res)))
		if uint32(hr) == ddErrWaitTimeout {
			return false, nil
		}
		if err := hrErr("AcquireNextFrame", hr); err != nil {
			return false, fmt.Errorf("%w: %v", ErrCaptureLost, err) // ACCESS_LOST, INVALID_CALL, device removed, …
		}
		// A pointer-only update's resource is not a desktop image (on an HDR desktop it is even FP16).
		fresh := info.AccumulatedFrames > 0 || info.LastPresentTime != 0

		if fresh {
			tex, err := queryInterface(res, &ddIIDTexture2D)
			if err == nil {
				err = d.keep(tex)
				release(tex)
			}
			if err == nil {
				d.collectDirty(info.TotalMetadataBufferSize)
			}
			if err != nil {
				release(res)
				comCall(d.dupl, ddSlotReleaseFrame)
				return false, err
			}
		}
		release(res)
		if err := hrErr("ReleaseFrame", comCall(d.dupl, ddSlotReleaseFrame)); err != nil {
			return false, fmt.Errorf("%w: %v", ErrCaptureLost, err)
		}
		if fresh {
			return true, nil
		}
		if time.Until(deadline) <= 0 {
			return false, nil
		}
	}
}

// keep copies the desktop image tex into last, created on first use like tex.
func (d *ddDuplicator) keep(tex unsafe.Pointer) error {
	if d.last == nil {
		var desc ddTexDesc
		comCall(tex, ddSlotTexGetDesc, uintptr(unsafe.Pointer(&desc)))
		if desc.Format != ddFormatBGRA {
			return fmt.Errorf("desktop duplication: unsupported desktop format %d", desc.Format)
		}
		desc = ddTexDesc{Width: desc.Width, Height: desc.Height, MipLevels: 1, ArraySize: 1, Format: ddFormatBGRA, SampleCount: 1}
		hr := comCall(d.device, ddSlotCreateTexture2D, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&d.last)))
		if err := hrErr("CreateTexture2D", hr); err != nil {
			d.last = nil
			return fmt.Errorf("%w: %v", ErrCaptureLost, err)
		}
		d.w, d.h = int(desc.Width), int(desc.Height)
	}
	comCall(d.ctx, ddSlotCopyResource, uintptr(d.last), uintptr(tex))
	d.have = true
	d.images++
	return nil
}

// collectDirty adds the acquired frame's moved and dirty rectangles to d.dirty.
func (d *ddDuplicator) collectDirty(size uint32) {
	if size == 0 || d.dirtyAll {
		d.dirtyAll = true
		return
	}
	if uint32(cap(d.meta)) < size {
		d.meta = make([]byte, size)
	}
	buf := d.meta[:size]
	var n uint32
	hr := comCall(d.dupl, ddSlotGetFrameMoveRects, uintptr(size), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if int32(hr) < 0 {
		d.dirtyAll = true
		return
	}
	for _, m := range unsafe.Slice((*ddMoveRect)(unsafe.Pointer(&buf[0])), n/uint32(unsafe.Sizeof(ddMoveRect{}))) {
		d.dirty = append(d.dirty, image.Rect(int(m.Dst.Left), int(m.Dst.Top), int(m.Dst.Right), int(m.Dst.Bottom)))
	}
	hr = comCall(d.dupl, ddSlotGetFrameDirtyRects, uintptr(size), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if int32(hr) < 0 {
		d.dirtyAll = true
		return
	}
	for _, r := range unsafe.Slice((*ddRect)(unsafe.Pointer(&buf[0])), n/uint32(unsafe.Sizeof(ddRect{}))) {
		d.dirty = append(d.dirty, image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)))
	}
}

func (d *ddDuplicator) unmap() {
	if d.mapped {
		comCall(d.ctx, ddSlotUnmap, uintptr(d.staging), 0)
		d.mapped = false
		d.frame = Frame{}
	}
}

func (d *ddDuplicator) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx != nil {
		d.unmap()
	}
	for _, p := range []*unsafe.Pointer{&d.staging, &d.last, &d.dupl, &d.ctx, &d.device} {
		release(*p)
		*p = nil
	}
}
