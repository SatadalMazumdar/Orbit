// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"log"
	"math"
	"strconv"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"orbit/internal/model"
)

// The dashboard window's taskbar button (ITaskbarList3, window thread only): an overlay badge with the unread
// phone notifications and a thumbnail toolbar (previous / play-pause / next) for this PC's media session. The
// state lives here so it survives the window closing; the window applies it when Explorer announces its button
// (TaskbarButtonCreated: on open, when the flyout turns back into the window, after an Explorer restart).

var (
	clsidTaskbarList = mustGUID("{56FDF344-FD6D-11D0-958A-006097C9A090}")
	iidITaskbarList3 = mustGUID("{EA1AFB91-9E28-4B86-90E9-9E9F8A5EEFAF}")

	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procCreateBitmap           = gdi32.NewProc("CreateBitmap")
	procCreateIconIndirect     = user32.NewProc("CreateIconIndirect")

	// wmTaskbarCreated is "TaskbarButtonCreated" (0 if it couldn't be registered).
	wmTaskbarCreated = func() uint32 {
		r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(wstr("TaskbarButtonCreated"))))
		return uint32(r)
	}()
)

const (
	wmCommand     = 0x0111
	wmTaskbarSync = 0x8000 + 6 // WM_APP+6: badge or media state changed
	thbnClicked   = 0x1800

	slotTBHrInit          = 3 // ITaskbarList3
	slotTBThumbBarAdd     = 15
	slotTBThumbBarUpdate  = 16
	slotTBSetOverlayIcon  = 18
	thbIcon, thbTooltip   = 0x2, 0x4
	thbFlags              = 0x8
	thbfEnabled           = 0
	thbfDisabled          = 0x1
	thbfHidden            = 0x8
	idThumbPrev           = 1
	idThumbPlay           = 2
	idThumbNext           = 3
	badgeMax              = 9
	dtCenterVCenterSingle = 0x1 | 0x4 | 0x20 | 0x800 // DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX
)

// thumbButton is THUMBBUTTON.
type thumbButton struct {
	Mask   uint32
	ID     uint32
	Bitmap uint32
	Icon   uintptr
	Tip    [260]uint16
	Flags  uint32
}

var taskbarState struct {
	sync.Mutex
	unread int
	media  TaskbarMedia
}

// SetTaskbarBadge shows unread (capped "9+") as an overlay on the dashboard's taskbar button; 0 removes it.
func SetTaskbarBadge(unread int) {
	taskbarState.Lock()
	changed := taskbarState.unread != unread
	taskbarState.unread = unread
	taskbarState.Unlock()
	if changed {
		postTaskbarSync()
	}
}

// SetTaskbarMedia sets the thumbnail toolbar's media buttons.
func SetTaskbarMedia(m TaskbarMedia) {
	taskbarState.Lock()
	changed := taskbarState.media != m
	taskbarState.media = m
	taskbarState.Unlock()
	if changed {
		postTaskbarSync()
	}
}

// TaskbarShown: the dashboard is open as a normal window (it has a taskbar button and a thumbnail toolbar).
func TaskbarShown() bool {
	win.Lock()
	defer win.Unlock()
	return win.hwnd != 0 && !win.flyMode
}

func postTaskbarSync() {
	win.Lock()
	if win.hwnd != 0 {
		procPostMessageW.Call(win.hwnd, wmTaskbarSync, 0, 0)
	}
	win.Unlock()
}

// taskbarButton is the window's ITaskbarList3 state (window thread only).
type taskbarButton struct {
	list    unsafe.Pointer
	buttons bool       // the thumbnail toolbar exists
	icons   [4]uintptr // previous, play, pause, next
	badge   uintptr    // current overlay icon
	shown   int        // the count on it (-1: unknown)
	media   TaskbarMedia
	synced  bool // media applied at least once
}

// created runs on TaskbarButtonCreated: (re)creates the toolbar and the overlay.
func (t *taskbarButton) created(hwnd uintptr) {
	if t.list == nil {
		l, err := coCreate(&clsidTaskbarList, &iidITaskbarList3)
		if err != nil {
			log.Printf("taskbar: %v", err)
			return
		}
		if err := hrErr("ITaskbarList3.HrInit", comCall(l, slotTBHrInit)); err != nil {
			log.Printf("taskbar: %v", err)
			release(l)
			return
		}
		t.list = l
	}
	if t.icons[0] == 0 {
		t.makeIcons(dpiForWindow(hwnd))
	}
	t.shown = -1
	m := t.current()
	btns := t.thumbButtons(m)
	hr := comCall(t.list, slotTBThumbBarAdd, hwnd, uintptr(len(btns)), uintptr(unsafe.Pointer(&btns[0])))
	if int32(hr) < 0 { // already added for this window (the button came back): update instead
		hr = comCall(t.list, slotTBThumbBarUpdate, hwnd, uintptr(len(btns)), uintptr(unsafe.Pointer(&btns[0])))
	}
	t.buttons = int32(hr) >= 0
	if !t.buttons {
		log.Printf("taskbar: %v", hrErr("ThumbBarAddButtons", hr))
	}
	t.media, t.synced = m, t.buttons
	t.sync(hwnd)
}

func (t *taskbarButton) current() TaskbarMedia {
	taskbarState.Lock()
	defer taskbarState.Unlock()
	return taskbarState.media
}

// sync applies the latest badge and media state.
func (t *taskbarButton) sync(hwnd uintptr) {
	if t.list == nil {
		return
	}
	taskbarState.Lock()
	unread, media := taskbarState.unread, taskbarState.media
	taskbarState.Unlock()
	if t.buttons && (!t.synced || media != t.media) {
		btns := t.thumbButtons(media)
		if int32(comCall(t.list, slotTBThumbBarUpdate, hwnd, uintptr(len(btns)), uintptr(unsafe.Pointer(&btns[0])))) >= 0 {
			t.media, t.synced = media, true
		}
	}
	n := min(max(unread, 0), badgeMax+1)
	if n == t.shown {
		return
	}
	var icon uintptr
	desc := ""
	if n > 0 {
		icon = badgeIcon(int32(n), metric(smCxSmIcon, dpiForWindow(hwnd)))
		desc = strconv.Itoa(unread) + " unread notifications"
		if unread == 1 {
			desc = "1 unread notification"
		}
	}
	var d *uint16
	if desc != "" {
		d = wstr(desc)
	}
	if hr := comCall(t.list, slotTBSetOverlayIcon, hwnd, icon, uintptr(unsafe.Pointer(d))); int32(hr) < 0 {
		log.Printf("taskbar: %v", hrErr("SetOverlayIcon", hr))
		if icon != 0 {
			procDestroyIcon.Call(icon)
		}
		return
	}
	if t.badge != 0 {
		procDestroyIcon.Call(t.badge)
	}
	t.badge, t.shown = icon, n
}

func (t *taskbarButton) thumbButtons(m TaskbarMedia) [3]thumbButton {
	flag := func(show, enabled bool) uint32 {
		switch {
		case !show:
			return thbfHidden
		case !enabled:
			return thbfDisabled
		}
		return thbfEnabled
	}
	play, tip := t.icons[1], "Play"
	if m.Playing {
		play, tip = t.icons[2], "Pause"
	}
	var b [3]thumbButton
	for i, s := range []struct {
		id      uint32
		icon    uintptr
		tip     string
		enabled bool
	}{
		{idThumbPrev, t.icons[0], "Previous", m.CanPrev},
		{idThumbPlay, play, tip, true},
		{idThumbNext, t.icons[3], "Next", m.CanNext},
	} {
		b[i] = thumbButton{Mask: thbIcon | thbTooltip | thbFlags, ID: s.id, Icon: s.icon, Flags: flag(m.Has, s.enabled)}
		copy(b[i].Tip[:len(b[i].Tip)-1], windows.StringToUTF16(s.tip))
	}
	return b
}

// command handles a WM_COMMAND from the thumbnail toolbar; false if it wasn't one.
func (t *taskbarButton) command(wp uintptr) bool {
	if wp>>16&0xFFFF != thbnClicked {
		return false
	}
	action := ""
	switch wp & 0xFFFF {
	case idThumbPrev:
		action = model.MediaPrevious
	case idThumbPlay:
		action = model.MediaPlayPause
	case idThumbNext:
		action = model.MediaNext
	default:
		return false
	}
	if f := OnTaskbarMedia; f != nil {
		go f(action)
	}
	return true
}

// free releases the COM object and the icons (window teardown).
func (t *taskbarButton) free() {
	if t.list != nil {
		release(t.list)
		t.list = nil
	}
	for i, h := range t.icons {
		if h != 0 {
			procDestroyIcon.Call(h)
			t.icons[i] = 0
		}
	}
	if t.badge != 0 {
		procDestroyIcon.Call(t.badge)
		t.badge = 0
	}
	t.buttons, t.shown = false, -1
}

// ---- icons ---------------------------------------------------------------------------------------------

// makeIcons draws the media glyphs at the small-icon size (white on dark taskbars, near-black on light).
func (t *taskbarButton) makeIcons(dpi uint32) {
	size := int(metric(smCxSmIcon, dpi))
	if size <= 0 {
		size = 16
	}
	col := uint32(0xFAFAFA)
	if systemLight() {
		col = 0x18181B
	}
	for i, shape := range []func(x, y float64) bool{glyphPrev, glyphPlay, glyphPause, glyphNext} {
		t.icons[i] = iconFromPixels(size, rasterize(size, shape, col))
	}
}

func systemLight() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("SystemUsesLightTheme")
	return err == nil && v == 1
}

// Glyphs in the unit square (lucide-like proportions).
func glyphPlay(x, y float64) bool { return inTriangle(x, y, 0.30, 0.18, 0.30, 0.82, 0.82, 0.50) }
func glyphPause(x, y float64) bool {
	return y >= 0.20 && y <= 0.80 && ((x >= 0.24 && x <= 0.42) || (x >= 0.58 && x <= 0.76))
}
func glyphNext(x, y float64) bool {
	return inTriangle(x, y, 0.20, 0.20, 0.20, 0.80, 0.64, 0.50) || (x >= 0.68 && x <= 0.80 && y >= 0.20 && y <= 0.80)
}
func glyphPrev(x, y float64) bool { return glyphNext(1-x, y) }

func inTriangle(px, py, ax, ay, bx, by, cx, cy float64) bool {
	s := func(x1, y1, x2, y2, x3, y3 float64) float64 { return (x1-x3)*(y2-y3) - (x2-x3)*(y1-y3) }
	d1, d2, d3 := s(px, py, ax, ay, bx, by), s(px, py, bx, by, cx, cy), s(px, py, cx, cy, ax, ay)
	neg, pos := d1 < 0 || d2 < 0 || d3 < 0, d1 > 0 || d2 > 0 || d3 > 0
	return !(neg && pos)
}

// rasterize draws shape in rgb with 4×4 supersampling into straight-alpha ARGB pixels.
func rasterize(size int, shape func(x, y float64) bool, rgb uint32) []uint32 {
	px := make([]uint32, size*size)
	const ss = 4
	for y := range size {
		for x := range size {
			hit := 0
			for sy := range ss {
				for sx := range ss {
					if shape((float64(x)+(float64(sx)+0.5)/ss)/float64(size), (float64(y)+(float64(sy)+0.5)/ss)/float64(size)) {
						hit++
					}
				}
			}
			if hit > 0 {
				px[y*size+x] = uint32(hit*255/(ss*ss))<<24 | rgb&0xFFFFFF
			}
		}
	}
	return px
}

// badgeIcon is the overlay: a red (danger) disc with the count ("9+" above 9) in white.
func badgeIcon(n, size int32) uintptr {
	if size <= 0 {
		size = 16
	}
	text := strconv.Itoa(int(n))
	if n > badgeMax {
		text = strconv.Itoa(badgeMax) + "+"
	}
	cover := textCoverage(int(size), text)
	sz := int(size)
	px := make([]uint32, sz*sz)
	r := float64(sz) / 2
	const ss = 4
	for y := range sz {
		for x := range sz {
			hit := 0
			for sy := range ss {
				for sx := range ss {
					dx, dy := float64(x)+(float64(sx)+0.5)/ss-r, float64(y)+(float64(sy)+0.5)/ss-r
					if math.Hypot(dx, dy) <= r-0.25 {
						hit++
					}
				}
			}
			if hit == 0 {
				continue
			}
			a := uint32(hit * 255 / (ss * ss))
			t := uint32(0)
			if cover != nil {
				t = uint32(cover[y*sz+x])
			}
			mix := func(bg, fg uint32) uint32 { return (bg*(255-t) + fg*t) / 255 }
			px[y*sz+x] = a<<24 | mix(0xEF, 0xFF)<<16 | mix(0x44, 0xFF)<<8 | mix(0x44, 0xFF) // #ef4444 → white
		}
	}
	return iconFromPixels(sz, px)
}

// textCoverage renders text (bold Segoe UI, grayscale antialiasing) centred in a size×size bitmap and returns
// its coverage 0–255 per pixel (nil on failure).
func textCoverage(size int, text string) []uint8 {
	dib, bits := newDIB(size)
	if dib == 0 {
		return nil
	}
	defer procDeleteObject.Call(dib)
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return nil
	}
	defer procDeleteDC.Call(dc)
	old, _, _ := procSelectObject.Call(dc, dib)
	defer procSelectObject.Call(dc, old)
	h := size * 3 / 4
	if len(text) > 1 {
		h = size * 3 / 5
	}
	const fwBold, antialiased = 700, 4
	font, _, _ := procCreateFontW.Call(uintptr(-int32(h)), 0, 0, 0, fwBold, 0, 0, 0, 1, 0, 0, antialiased, 0,
		uintptr(unsafe.Pointer(wstr("Segoe UI"))))
	if font != 0 {
		oldF, _, _ := procSelectObject.Call(dc, font)
		defer func() { procSelectObject.Call(dc, oldF); procDeleteObject.Call(font) }()
	}
	procSetBkMode.Call(dc, 1) // TRANSPARENT
	procSetTextColor.Call(dc, 0xFFFFFF)
	rc := rect{0, 0, int32(size), int32(size)}
	t := wstr(text)
	procDrawTextW.Call(dc, uintptr(unsafe.Pointer(t)), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), dtCenterVCenterSingle)
	procGdiFlush.Call()
	src := unsafe.Slice((*uint32)(bits), size*size)
	out := make([]uint8, size*size)
	for i, p := range src {
		out[i] = uint8(max(p>>16&0xFF, p>>8&0xFF, p&0xFF))
	}
	return out
}

// newDIB creates a top-down 32-bit DIB section (zeroed).
func newDIB(size int) (uintptr, unsafe.Pointer) {
	bi := bitmapInfoHeader{Width: int32(size), Height: -int32(size), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	h, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if h == 0 || bits == nil {
		return 0, nil
	}
	return h, bits
}

// iconFromPixels makes an HICON from straight-alpha ARGB pixels (0 on failure).
func iconFromPixels(size int, px []uint32) uintptr {
	dib, bits := newDIB(size)
	if dib == 0 {
		return 0
	}
	defer procDeleteObject.Call(dib)
	copy(unsafe.Slice((*uint32)(bits), size*size), px)
	mask, _, _ := procCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, 0)
	if mask == 0 {
		return 0
	}
	defer procDeleteObject.Call(mask)
	ii := iconInfo{Icon: 1, MaskBmp: mask, ColorBitmap: dib}
	h, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return h
}
