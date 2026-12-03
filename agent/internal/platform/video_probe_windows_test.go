// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestVideoProbe captures the primary monitor with Desktop Duplication, converts and encodes it with the hardware
// and then the software H.264 encoder, and reports timings. Run on real hardware with
//
//	ORBIT_PROBE=1 ORBIT_PROBE_DIR=<dir> video.test.exe -test.run VideoProbe -test.v
//
// ORBIT_PROBE_DIR receives out-hw.h264 / out-sw.h264 (check them with ffprobe).
func TestVideoProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	user32.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, as the manifest
	mons, err := Monitors()
	if err != nil || len(mons) == 0 {
		t.Fatalf("Monitors: %v %v", mons, err)
	}
	m := mons[0]
	t.Logf("monitor: %+v (of %d)", m, len(mons))
	handles0 := probeHandles()

	for _, sw := range []bool{false, true} {
		probeEncodePass(t, m, sw)
	}
	for _, sw := range []bool{false, true} {
		probeEncodeSize(t, m, sw, 2560, 1440)
		probeBitrate(t, sw)
	}

	// Open/close cycles: no leaks, no hardware sessions lost.
	for i := range 5 {
		d, err := OpenDuplicator(m)
		if err != nil {
			t.Fatalf("cycle %d: OpenDuplicator: %v", i, err)
		}
		if _, _, err := d.Next(image.Rect(0, 0, m.Width, m.Height), 50*time.Millisecond); err != nil {
			t.Errorf("cycle %d: Next: %v (%s)", i, err, d.(*ddDuplicator).api)
		}
		d.Close()
		for _, sw := range []bool{false, true} {
			enc, err := OpenH264(EncoderOptions{W: 1280, H: 720, FPS: 60, Kbps: 4000, Software: sw})
			if err != nil {
				t.Fatalf("cycle %d: OpenH264(sw=%v): %v", i, sw, err)
			}
			if !sw && !enc.Info().Hardware {
				t.Errorf("cycle %d: hardware encoder unavailable (%s)", i, enc.Info().Name)
			}
			nv := make([]byte, 1280*720*3/2)
			for j := range 3 {
				if _, err := enc.Encode(nv, time.Duration(j)*time.Second/60, j == 0); err != nil {
					t.Errorf("cycle %d: Encode: %v", i, err)
				}
			}
			enc.Close()
		}
		t.Logf("cycle %d: %d handles", i, probeHandles())
	}
	t.Logf("handles: %d before, %d after the passes and 5 open/close cycles", handles0, probeHandles())
}

func probeEncodePass(t *testing.T, m Monitor, sw bool) {
	label := map[bool]string{false: "hw", true: "sw"}[sw]
	d, err := OpenDuplicator(m)
	if err != nil {
		t.Fatalf("OpenDuplicator: %v", err)
	}
	defer func() { d.Close() }()
	t.Logf("[%s] duplicator: %s", label, d.(*ddDuplicator).api)
	W, H := m.Width&^1, m.Height&^1
	openStart := time.Now()
	enc, err := OpenH264(EncoderOptions{W: W, H: H, FPS: 60, Kbps: 8000, Software: sw})
	if err != nil {
		t.Fatalf("[%s] OpenH264: %v", label, err)
	}
	defer enc.Close()
	info := enc.Info()
	t.Logf("[%s] encoder %q hardware=%v %dx%d, opened in %v, accepted: %v", label, info.Name, info.Hardware, W, H,
		time.Since(openStart).Round(time.Millisecond), enc.(*mfEncoder).notes)
	if sw == info.Hardware {
		t.Errorf("[%s] got hardware=%v", label, info.Hardware)
	}

	const frames = 180
	full := image.Rect(0, 0, m.Width, m.Height)
	sub := image.Rect(100, 100, 1380, 820) // 1280×720
	var acq, acqChanged, conv, encd []time.Duration
	var stream bytes.Buffer
	var sizes, keySizes []int
	var nv []byte
	changes, held, keys := 0, 0, 0
	codec := ""
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	start := time.Now()
	for i := range frames {
		region := full
		if i >= 120 && i < 150 {
			region = sub
		}
		t0 := time.Now()
		f, changed, err := d.Next(region, 0)
		if errors.Is(err, ErrCaptureLost) {
			t.Logf("[%s] frame %d: %v, reopening", label, i, err)
			d.Close()
			if d, err = OpenDuplicator(m); err != nil {
				t.Fatalf("reopen: %v", err)
			}
			f, changed, err = d.Next(region, 100*time.Millisecond)
		}
		if err != nil {
			t.Fatalf("[%s] frame %d: Next: %v", label, i, err)
		}
		acq = append(acq, time.Since(t0))
		if changed {
			changes++
			acqChanged = append(acqChanged, time.Since(t0))
		}
		if (i == 120 || i == 150) && !changed {
			t.Errorf("[%s] frame %d: region change not reported as changed", label, i)
		}
		if i == 120 && (f.W != 1280 || f.H != 720) {
			t.Errorf("[%s] sub-region frame is %dx%d", label, f.W, f.H)
		}

		t1 := time.Now()
		nv = BGRAToNV12(nv, f, W, H)
		conv = append(conv, time.Since(t1))
		probeMotion(nv, W, H, i)
		if i == 60 {
			if err := enc.SetBitrate(4000); err != nil {
				t.Errorf("[%s] SetBitrate: %v", label, err)
			}
		}
		key := i == 0 || i == 90
		t2 := time.Now()
		au, err := enc.Encode(nv, time.Since(start), key)
		encd = append(encd, time.Since(t2))
		if err != nil {
			t.Fatalf("[%s] frame %d: Encode: %v", label, i, err)
		}
		if au == nil {
			held++
		} else {
			if !isAnnexB(au) {
				t.Errorf("[%s] frame %d: not Annex B: % x", label, i, au[:min(8, len(au))])
			}
			if key != IsKeyAU(au) && !(i > 0 && IsKeyAU(au)) {
				t.Errorf("[%s] frame %d: key=%v but IsKeyAU=%v", label, i, key, IsKeyAU(au))
			}
			if IsKeyAU(au) {
				keys++
				keySizes = append(keySizes, len(au))
				if !hasNAL(au, 7) || !hasNAL(au, 8) {
					t.Errorf("[%s] frame %d: key frame without SPS/PPS: %v", label, i, nalTypes(au))
				}
				if c := AVCCodec(au); codec == "" {
					codec = c
				}
			}
			if i < 3 || key {
				t.Logf("[%s] frame %d: %d bytes, NALs %v", label, i, len(au), nalTypes(au))
			}
			sizes = append(sizes, len(au))
			stream.Write(au)
		}
		<-tick.C
	}
	elapsed := time.Since(start)
	t.Logf("[%s] %d frames in %v (%.1f fps), %d desktop changes, %d held back, %d key frames %v, codec %s",
		label, frames, elapsed.Round(time.Millisecond), frames/elapsed.Seconds(), changes, held, keys, keySizes, codec)
	t.Logf("[%s] acquire p50 %v p95 %v (changed: p50 %v p95 %v) · convert p50 %v p95 %v · encode p50 %v p95 %v max %v",
		label, pct(acq, 50), pct(acq, 95), pct(acqChanged, 50), pct(acqChanged, 95), pct(conv, 50), pct(conv, 95),
		pct(encd, 50), pct(encd, 95), pct(encd, 100))
	first, second := sizes[:min(60, len(sizes))], sizes[min(61, len(sizes)):]
	t.Logf("[%s] %d bytes total, %.0f kbps; AU bytes p50 %d max %d; frames 0-59 %.0f kbps, 61+ (4000 kbps target) %.0f kbps",
		label, stream.Len(), float64(stream.Len())*8/elapsed.Seconds()/1000, ipct(sizes, 50), ipct(sizes, 100),
		kbps(first), kbps(second))
	if codec == "" {
		t.Errorf("[%s] no SPS seen", label)
	}
	probeDirtyStaging(t, d, full, sub)
	if dir := os.Getenv("ORBIT_PROBE_DIR"); dir != "" {
		p := filepath.Join(dir, "out-"+label+".h264")
		if err := os.WriteFile(p, stream.Bytes(), 0o644); err != nil {
			t.Errorf("write: %v", err)
		} else {
			t.Logf("[%s] wrote %s", label, p)
		}
	}
}

// probeEncodeSize encodes 120 captured frames resampled to w×h (the monitor may be smaller) and reports timings.
func probeEncodeSize(t *testing.T, m Monitor, sw bool, w, h int) {
	d, err := OpenDuplicator(m)
	if err != nil {
		t.Fatalf("OpenDuplicator: %v", err)
	}
	defer d.Close()
	enc, err := OpenH264(EncoderOptions{W: w, H: h, FPS: 60, Kbps: 12000, Software: sw})
	if err != nil {
		t.Fatalf("OpenH264 %dx%d: %v", w, h, err)
	}
	defer enc.Close()
	var conv, encd []time.Duration
	var nv []byte
	bytesOut, keyOK := 0, true
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()
	start := time.Now()
	for i := range 120 {
		f, _, err := d.Next(image.Rect(0, 0, m.Width, m.Height), 0)
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		t0 := time.Now()
		nv = BGRAToNV12(nv, f, w, h)
		conv = append(conv, time.Since(t0))
		probeMotion(nv, w, h, i)
		t1 := time.Now()
		au, err := enc.Encode(nv, time.Since(start), i == 0)
		encd = append(encd, time.Since(t1))
		if err != nil {
			t.Fatalf("Encode %dx%d: %v", w, h, err)
		}
		if i == 0 && (!IsKeyAU(au) || !hasNAL(au, 7)) {
			keyOK = false
		}
		bytesOut += len(au)
		<-tick.C
	}
	t.Logf("[%dx%d %s] %q: scale %dx%d→%dx%d p50 %v p95 %v · encode p50 %v p95 %v max %v · %.0f kbps, first AU key+SPS=%v",
		w, h, map[bool]string{false: "hw", true: "sw"}[sw], enc.Info().Name, m.Width, m.Height, w, h, pct(conv, 50), pct(conv, 95),
		pct(encd, 50), pct(encd, 95), pct(encd, 100), float64(bytesOut)*8/time.Since(start).Seconds()/1000, keyOK)
	if !keyOK {
		t.Errorf("%dx%d: first AU is not a key frame with SPS", w, h)
	}
}

// probeBitrate checks that SetBitrate takes effect while streaming: noise (which fills any bitrate) at 8000 kbps,
// then 1500 kbps.
func probeBitrate(t *testing.T, sw bool) {
	enc, err := OpenH264(EncoderOptions{W: 1920, H: 1080, FPS: 60, Kbps: 8000, Software: sw})
	if err != nil {
		t.Fatalf("OpenH264: %v", err)
	}
	defer enc.Close()
	nv := bytes.Repeat([]byte{128}, 1920*1080*3/2)
	var win []int
	n := 0
	for i := range 240 {
		probeMotion(nv, 1920, 1080, i)
		if i == 120 {
			if err := enc.SetBitrate(1500); err != nil {
				t.Errorf("SetBitrate: %v", err)
			}
		}
		au, err := enc.Encode(nv, time.Duration(i)*time.Second/60, i == 0)
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		if n += len(au); i%30 == 29 {
			win, n = append(win, n*8*2/1000), 0
		}
	}
	t.Logf("[%s] SetBitrate 8000→1500 kbps at 2 s: kbps per 0.5 s %v", map[bool]string{false: "hw", true: "sw"}[sw], win)
	if before, after := win[3], win[len(win)-1]; after > before/2 || after > 2500 {
		t.Errorf("SetBitrate(1500) had no effect: %d kbps before, %d after", before, after)
	}
}

// probeDirtyStaging checks that a frame updated through dirty rectangles equals a full copy of the same
// desktop image (retargeting copies everything).
func probeDirtyStaging(t *testing.T, d Duplicator, full, sub image.Rectangle) {
	dd := d.(*ddDuplicator)
	for range 50 {
		f, _, err := d.Next(full, 0)
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		n := dd.images
		a := slices.Clone(f.Pix)
		d.Next(sub, 0)
		g, _, _ := d.Next(full, 0)
		if dd.images != n {
			continue // the desktop changed in between
		}
		for y := range f.H {
			if !bytes.Equal(a[y*f.Stride:y*f.Stride+f.W*4], g.Pix[y*g.Stride:y*g.Stride+g.W*4]) {
				t.Errorf("dirty-rect frame differs from a full copy at row %d", y)
				return
			}
		}
		t.Logf("dirty-rect staging matches a full copy (%d images)", n)
		return
	}
	t.Logf("dirty-rect staging not checked: the desktop never stood still")
}

// probeMotion draws a moving bar and a block of fresh noise into an NV12 frame, so a still desktop still gives
// the encoder work and the noise fills any bitrate (the SetBitrate check).
func probeMotion(nv []byte, w, h, i int) {
	for y := h / 3; y < h/3+120; y++ {
		x0 := (i * 23) % (w - 200)
		row := nv[y*w:]
		for x := x0; x < x0+200; x++ {
			row[x] = byte(16 + (x*3+y+i*5)%219)
		}
	}
	r := uint32(i*2654435761 + 1)
	for y := h / 2; y < h/2+200; y++ {
		row := nv[y*w : y*w+320]
		for x := range row {
			r ^= r << 13
			r ^= r >> 17
			r ^= r << 5
			row[x] = byte(16 + r%219)
		}
	}
}

func nalTypes(au []byte) []int {
	var out []int
	for _, n := range SplitNALs(au) {
		out = append(out, int(n[0]&0x1f))
	}
	return out
}

func pct(ds []time.Duration, p int) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(ds))
	return s[min(len(s)-1, len(s)*p/100)].Round(10 * time.Microsecond)
}

func ipct(v []int, p int) int {
	if len(v) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(v))
	return s[min(len(s)-1, len(s)*p/100)]
}

func kbps(sizes []int) float64 {
	n := 0
	for _, s := range sizes {
		n += s
	}
	return float64(n) * 8 / (float64(max(1, len(sizes))) / 60) / 1000
}

func probeHandles() uint32 {
	var n uint32
	kernel32.NewProc("GetProcessHandleCount").Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n)))
	return n
}
