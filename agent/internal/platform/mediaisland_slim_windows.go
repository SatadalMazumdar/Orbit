// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"orbit/internal/model"
)

// The island's slim layouts (island.layout minimal / compact, IslandLayouts; classic is mediaisland_windows.go's
// own card):
//
//	minimal bar   ( ◉ Midnight City                    ◎ )      what plays, a waiting card or the date; the ring
//	compact bar   ( ◎ )                                         just the battery ring
//	open          (🔒 ☾ 🔔 ▢)  ( [art] Midnight City      ⏮ ⏯ ⏭  ◎ ⚙ )
//	                           (       M83 · on Pixel 8              )
//	                           (       ━━━━━━━━━━──────              )
//	+ a card                   ( (⏱) Focus 2/4      24:13 [Pause][Stop] )   buttons inline when they fit
//
// The battery ring (◎, islandbattery.go) has an arc per device; the mouse on it names them in the text column.
// The shortcuts float in their own pill beside the island (left, or right when the screen's edge is too near):
// drawn into the same layered window (mw.comp), their targets relative to the card's corner like the rest, so
// hit-testing, hover and the leave delay work across both; the mouse on a shortcut names it in the text column.

// mediaTargetRect is the drawn rect of the first target with act.
func mediaTargetRect(act string) (rect, bool) {
	for _, t := range mw.targets {
		if t.act == act {
			return t.r, true
		}
	}
	return rect{}, false
}

// mediaTarget draws a target's background into c (moved by dx, dy) and returns its label.
func mediaTarget(c *pillCanvas, px []uint32, t miTarget, hot bool, lk islandLook, cardAcc uint32, now time.Time, dx, dy int32) label {
	s := func(v int32) int32 { return pxAt(v, mw.dpi) }
	r := rect{t.r.Left + dx, t.r.Top + dy, t.r.Right + dx, t.r.Bottom + dy}
	bg, fg, font, glyph, spin := uint32(0), lk.fg, mfIcon, t.icon, false
	switch t.kind {
	case tkChip:
		font, glyph = mfChip, t.text
		bg = lk.btn
		if t.sel {
			bg = lk.accent
			fg = readableOn(bg)
		}
		if hot {
			bg = mix(bg, lk.fg, 0.1)
		}
	case tkCardBtn:
		font, glyph, bg = mfChip, t.text, lk.btn
		if t.sel {
			bg = cardAcc
			fg = readableOn(bg)
		}
		if hot {
			bg = mix(bg, lk.fg, 0.1)
		}
	case tkQuiet: // ⚙ / ×: only a glyph until hovered
		fg = lk.quiet
		if hot {
			bg, fg = lk.btnHot, lk.fg
		}
	case tkPlay:
		bg, fg = lk.fg, mix(lk.body0, lk.body1, 0.5)
		if hot {
			bg = mix(bg, lk.accent, 0.3)
		}
		if t.r.Bottom-t.r.Top >= s(36) {
			font = mfIconBig
		}
	case tkControl:
		if hot {
			bg = lk.btnHot
		}
	case tkShortcut:
		font, bg = mfIconBig, lk.btn
		if t.side { // the floating pill: only glyphs until hovered
			bg = 0
		}
		if hot {
			bg = lk.btnHot
		}
		look := mw.sc.lookOf(now, mw.more)
		if t.act != actMore {
			look = mw.sc.look(now, strings.TrimPrefix(t.act, actSc))
		}
		switch look {
		case scArmed:
			bg, fg = lk.bad, 0xFFFFFF
			if hot {
				bg = mix(bg, 0xFFFFFF, 0.12)
			}
		case scRunning:
			fg, spin = lk.quiet, true
		case scOK:
			bg, fg, glyph = lk.ok, 0xFFFFFF, mglyphCheck
		case scFailed:
			bg, fg, glyph = lk.bad, 0xFFFFFF, mglyphFail
		}
	}
	if mw.busy == t.act {
		bg, fg = mix(bg, lk.body0, 0.5), mix(fg, lk.body0, 0.45)
	}
	if bg != 0 {
		c.fillRound(px, r, float64(r.Bottom-r.Top)/2, bg, false)
	}
	if spin { // a running shortcut: an arc turning around its button
		cx, cy := float64(r.Left+r.Right)/2, float64(r.Top+r.Bottom)/2
		turn := float64(now.UnixMilli()%900) / 900 * 2 * math.Pi
		c.strokeArc(px, cx, cy, float64(r.Right-r.Left)/2-float64(s(2)), float64(s(2)), turn, 1.4*math.Pi, lk.accent, 1)
	}
	return label{font, fg, glyph, r, dtText | dtCenter}
}

// batteryColor is an arc's colour: charging green, low amber, very low red, else the text's.
func batteryColor(b IslandBattery, lk islandLook) uint32 {
	switch batteryTone(b) {
	case 1:
		return lk.ok
	case 2:
		if mw.dark {
			return 0xF59E0B
		}
		return 0xD97706
	case 3:
		return lk.bad
	}
	return mix(lk.fg, mix(lk.body0, lk.body1, 0.5), 0.08)
}

// mediaRing draws the battery ring into r (a square): one arc per device, outer first, on a faint track.
func mediaRing(c *pillCanvas, px []uint32, r rect, lk islandLook) {
	list := mw.batts
	R := float64(r.Right-r.Left) / 2
	cx, cy := float64(r.Left+r.Right)/2, float64(r.Top+r.Bottom)/2
	radii, wd := batteryRadii(len(list), R)
	track := mix(mix(lk.body0, lk.body1, 0.5), lk.fg, 0.14)
	for i, b := range list {
		c.fillArc(px, cx, cy, radii[i], wd, 0, 2*math.Pi, track)
		c.fillArc(px, cx, cy, radii[i], wd, 0, batteryArc(b.Level), batteryColor(b, lk))
	}
}

// mediaBarLayout draws the slim bar (minimal: what plays, a waiting card or the date, and the ring; compact: the
// ring alone) and returns its labels, and the art's rect when what plays shows (drawn by mediaRender).
func mediaBarLayout(px []uint32, W, H int32, lk islandLook, now time.Time) ([]label, rect, bool) {
	s := func(v int32) int32 { return pxAt(v, mw.dpi) }
	right := W - s(12)
	if mediaRingOn() {
		d := H - 2*s(4)
		r := rect{W - s(5) - d, (H - d) / 2, W - s(5), (H-d)/2 + d}
		if mediaLayout() == LayoutCompact {
			r = rect{(W - d) / 2, (H - d) / 2, (W-d)/2 + d, (H-d)/2 + d}
		}
		mediaRing(&mw.pillCanvas, px, r, lk)
		right = r.Left - s(8)
	}
	if mediaLayout() == LayoutCompact {
		return nil, rect{}, false
	}
	it := mw.item
	switch {
	case len(mw.cards) > 0: // a card waits: its icon in its colour and its title
		c := mw.cards[0]
		ic := rect{s(7), (H - s(16)) / 2, s(23), (H + s(16)) / 2}
		return []label{{mfIcon, cardAccent(c, mw.dark, lk.accent), islandGlyph(cardIcon(c)), ic, dtText | dtCenter},
			{mfChip, lk.fg, cardTitle(c), rect{ic.Right + s(7), 0, right, H}, dtText}}, rect{}, false
	case it != nil:
		a := H - 2*s(5)
		art := rect{s(6), (H - a) / 2, s(6) + a, (H-a)/2 + a}
		col := lk.fg
		if !it.Playing {
			col = lk.sub
		}
		return []label{{mfChip, col, mediaName(it), rect{art.Right + s(8), 0, right, H}, dtText}}, art, true
	}
	if b, ok := batteryLowest(mw.batts); ok && mediaRingOn() { // nothing else to say: a battery running low
		t := CleanDisplay(b.Name, 16) + " " + strconv.Itoa(b.Level) + "%"
		return []label{{mfChip, batteryColor(b, lk), t, rect{s(12), 0, right, H}, dtText}}, rect{}, false
	}
	return []label{{mfChip, lk.sub, currentIslandIdle(now).Title, rect{s(12), 0, right, H}, dtText}}, rect{}, false
}

// mediaSlimLayout lays the open island's media part out (mSlimExpH from oy): the art, the text column, ⏮ ⏯ ⏭,
// the battery ring and ⚙ at the right. It returns the art and the text column.
func mediaSlimLayout(W, oy int32) (art, text rect) {
	first := len(mw.targets)
	defer func() { // laid out from 0; moved under the island card
		for i := first; i < len(mw.targets); i++ {
			t := &mw.targets[i]
			t.r = rectDown(t.r, oy)
			if t.hit.Right > t.hit.Left {
				t.hit = rectDown(t.hit, oy)
			}
		}
		art, text = rectDown(art, oy), rectDown(text, oy)
	}()
	s := func(v int32) int32 { return pxAt(v, mw.dpi) }
	it := mw.item
	T := s(mSlimExpH)
	pad, a := s(10), s(44)
	art = rect{pad, (T - a) / 2, pad + a, (T-a)/2 + a}
	x := W - s(8)
	cw := s(26)
	gear := rect{x - cw, (T - cw) / 2, x, (T-cw)/2 + cw}
	mw.targets = append(mw.targets, miTarget{r: gear, hit: grow(gear, s(2), s(4)), act: actSettings, icon: mglyphGear, kind: tkQuiet})
	x = gear.Left - s(6)
	if mediaRingOn() {
		d := s(mSlimRing)
		r := rect{x - d, (T - d) / 2, x, (T-d)/2 + d}
		mw.targets = append(mw.targets, miTarget{r: r, hit: grow(r, s(3), s(6)), act: actBattery, kind: tkOpen})
		x = r.Left - s(12)
	}
	if it != nil {
		add := func(act, icon string, size int32, kind tKind) {
			r := rect{x - size, (T - size) / 2, x, (T-size)/2 + size}
			mw.targets = append(mw.targets, miTarget{r: r, hit: grow(r, s(1), max(s(16)-size/2, 0)), act: act, icon: icon, kind: kind})
			x -= size + s(2)
		}
		if it.CanNext {
			add(model.MediaNext, mglyphNext, s(30), tkControl)
		}
		add(model.MediaPlayPause, playGlyph(it), s(34), tkPlay)
		if it.CanPrev {
			add(model.MediaPrevious, mglyphPrev, s(30), tkControl)
		}
	}
	text = rect{art.Right + s(12), 0, x - s(10), T}
	if it != nil {
		mw.targets = append(mw.targets, miTarget{r: rect{art.Left, art.Top, max(text.Right, art.Right), art.Bottom}, act: actOpen})
	}
	return art, text
}

// mediaSlimText is the open island's text column: what plays (or the idle text) with its progress; the batteries
// while the mouse is on the ring; a floating shortcut's name or how its run went.
func mediaSlimText(px []uint32, text rect, oy int32, hoverAct string, lk islandLook, now time.Time) []label {
	s := func(v int32) int32 { return pxAt(v, mw.dpi) }
	it := mw.item
	idle := currentIslandIdle(now)
	title, sub, subCol := idle.Title, idle.Sub, lk.sub
	if it != nil {
		title, sub = mediaName(it), mediaSub(it)
		if mw.err != "" {
			sub, subCol = mw.err, lk.bad
		}
	}
	p, prog := mediaProgress(it, now)
	if mediaFloatOn() {
		hover := ""
		if id, ok := strings.CutPrefix(hoverAct, actSc); ok {
			hover = id
		}
		list := append(append([]IslandShortcut(nil), mw.row...), mw.more...)
		t, sb, look := mw.sc.caption(now, list, hover)
		if t == "" && hoverAct == actMore {
			t, sb = strconv.Itoa(len(mw.more))+" more", "Click to pick one"
		}
		if t != "" {
			title, sub, subCol, prog = t, sb, lk.sub, false
			switch look {
			case scArmed, scFailed:
				subCol = lk.bad
			case scOK:
				subCol = lk.ok
			}
		}
	}
	if hoverAct == actBattery && len(mw.batts) > 0 { // a column per device: its name, and its level in its colour
		var labels []label
		cw := (text.Right - text.Left) / int32(len(mw.batts))
		cy := (text.Top + text.Bottom) / 2
		for i, bt := range mw.batts {
			x := text.Left + int32(i)*cw
			lvl := strconv.Itoa(bt.Level) + "%"
			labels = append(labels, label{mfSmall, lk.sub, CleanDisplay(bt.Name, 16), rect{x, cy - s(18), x + cw - s(8), cy - s(2)}, dtText},
				label{mfTitle, batteryColor(bt, lk), lvl, rect{x, cy - s(2), x + cw - s(8), cy + s(18)}, dtText})
			if bt.Charging { // a bolt after the level
				lx := x + mediaTextWidth(mfTitle, lvl) + s(3)
				labels = append(labels, label{mfIcon, batteryColor(bt, lk), string(rune(islandGlyphDefault)), rect{lx, cy - s(1), lx + s(16), cy + s(18)}, dtText | dtCenter})
			}
		}
		return labels
	}
	cy := (text.Top + text.Bottom) / 2
	if !prog {
		cy += s(3)
	}
	if sub == "" {
		return []label{{mfTitle, lk.fg, title, text, dtText}}
	}
	if prog {
		th := float64(s(3))
		y := float64(cy+s(20)) - th/2
		x0, x1 := float64(text.Left)+1, float64(text.Right)
		mw.fillBar(px, x0, x1, y, th, lk.track)
		mw.fillBar(px, x0, x0+(x1-x0)*p, y, th, lk.accent)
	}
	return []label{{mfTitle, lk.fg, title, rect{text.Left, cy - s(20), text.Right, cy - s(1)}, dtText},
		{mfSub, subCol, sub, rect{text.Left, cy - s(1), text.Right, cy + s(15)}, dtText}}
}

// slimCardButtons are a slim card's button widths, and whether they fit inline at its right (else they get a row
// under its text).
func slimCardButtons(c IslandCard, W int32) ([]int32, bool) {
	s := func(v int32) int32 { return pxAt(v, mw.dpi) }
	want := make([]int32, len(c.Buttons))
	total := int32(0)
	for i, b := range c.Buttons {
		want[i] = max(mediaTextWidth(mfChip, CleanDisplay(b.Label, 24))+2*s(14), s(56))
		total += want[i] + s(6)
	}
	if len(want) > 0 && total-s(6) <= W*42/100 {
		return want, true
	}
	tx := s(12) + s(32) + s(12)
	return fitButtons(want, W-s(12)-tx, s(8), s(56)), false
}

// cardSlim: the card shows in the slim layout's one-line section (cards with progress keep their own).
func cardSlim(c IslandCard) bool {
	_, prog := cardProgress(c)
	return mediaSlim() && !prog && !cardWide(c)
}

// mediaSlimCardSection lays out and draws the first island card in a slim layout: a round icon, the title and
// text, the countdown, the buttons (inline at the right when they fit) and "+N" (cards waiting); a hairline under
// it when the media part follows.
func mediaSlimCardSection(px []uint32, W int32, lk islandLook, now time.Time) []label {
	s := func(v int32) int32 { return pxAt(v, mw.dpi) }
	c := mw.cards[0]
	acc := cardAccent(c, mw.dark, lk.accent)
	mid := mix(lk.body0, lk.body1, 0.5)
	pad, T, d := s(12), s(mSlimCardH), s(32)
	var labels []label
	ic := rect{pad, (T - d) / 2, pad + d, (T-d)/2 + d}
	mw.fillRound(px, ic, float64(d)/2, mix(mid, acc, 0.24), false)
	labels = append(labels, label{mfIcon, acc, islandGlyph(cardIcon(c)), ic, dtText | dtCenter})
	right := W - pad
	if more := cardMore(mw.cards); more != "" {
		w := mediaTextWidth(mfSmall, more) + s(12)
		r := rect{right - w, (T - s(18)) / 2, right, (T-s(18))/2 + s(18)}
		mw.fillRound(px, r, float64(r.Bottom-r.Top)/2, lk.btn, false)
		labels = append(labels, label{mfSmall, lk.sub, more, r, dtText | dtCenter})
		right = r.Left - s(8)
	}
	ws, inline := slimCardButtons(c, W)
	bh := s(mSlimCardBtn)
	addBtn := func(b IslandButton, r rect) {
		mw.targets = append(mw.targets, miTarget{r: r, hit: grow(r, s(3), s(4)), act: actCardBtn + b.ID,
			text: CleanDisplay(b.Label, 24), sel: b.Primary, kind: tkCardBtn, card: c.ID})
	}
	if inline {
		x := right
		for _, w := range ws {
			x -= w + s(6)
		}
		x += s(6)
		right = x - s(12)
		for i, b := range c.Buttons {
			addBtn(b, rect{x, (T - bh) / 2, x + ws[i], (T-bh)/2 + bh})
			x += ws[i] + s(6)
		}
	}
	if cd := cardCountdown(c.Ends, now); cd != "" {
		w := mediaTextWidth(mfBig, cd)
		labels = append(labels, label{mfBig, acc, cd, rect{right - w, 0, right, T}, dtText | dtRight})
		right -= w + s(12)
	}
	tx := ic.Right + s(12)
	revealed := mw.inside
	if t := cardText(c, revealed); t != "" {
		font, col := mfSub, lk.sub
		if c.Secret { // a code reads better large (and keeps its size when it shows)
			font = mfTitle
			if revealed {
				col = lk.fg
			}
		}
		labels = append(labels, label{mfTitle, lk.fg, cardTitle(c), rect{tx, T/2 - s(19), right, T/2 + s(1)}, dtText},
			label{font, col, t, rect{tx, T/2 + s(1), right, T/2 + s(18)}, dtText})
	} else {
		labels = append(labels, label{mfTitle, lk.fg, cardTitle(c), rect{tx, 0, right, T}, dtText})
	}
	if !inline {
		x, by := tx, T-s(4)
		for i, b := range c.Buttons {
			addBtn(b, rect{x, by, x + ws[i], by + bh})
			x += ws[i] + s(8)
		}
	}
	if mediaOn() { // the media part follows: a hairline between the two
		y := float64(s(mediaCardH(c))) - 0.5
		mw.fillBar(px, float64(pad), float64(W-pad), y, 1, mix(mid, lk.fg, 0.1))
	}
	return labels
}

// mediaFloatLayout lays the floating shortcuts out: a pill beside the open island (mw.sideR, relative to the card's
// corner), level with its first row, with Home's shortcuts and ⋯ as targets.
func mediaFloatLayout(W, H int32) {
	s := func(v int32) int32 { return pxAt(v, mw.dpi) }
	n := len(mw.row)
	if len(mw.more) > 0 {
		n++
	}
	btn, pad, gap := s(mFloatBtn), s(mFloatPad), s(mFloatGap)
	sw, sh := 2*pad+int32(n)*btn+int32(n-1)*gap, s(mFloatH)
	band := min(H, s(mSlimExpH))
	top := (band - sh) / 2
	if !mediaTop() {
		top = H - band + (band-sh)/2
	}
	left := -s(mFloatSep) - sw
	if !mediaSideLeft(sw + s(mFloatSep)) {
		left = W + s(mFloatSep)
	}
	mw.sideR = rect{left, top, left + sw, top + sh}
	for i := range n {
		x := left + pad + int32(i)*(btn+gap)
		r := rect{x, top + pad, x + btn, top + pad + btn}
		t := miTarget{r: r, hit: grow(r, gap/2, pad), kind: tkShortcut, act: actMore, icon: mglyphMore, side: true}
		if i < len(mw.row) {
			sc := mw.row[i]
			t.act, t.icon, t.text = actSc+sc.ID, islandGlyph(sc.Icon), scLabel(sc)
		}
		mw.targets = append(mw.targets, t)
	}
}

// mediaSideLeft: the floating shortcuts go left of the island (need device px), unless its monitor's edge is too
// near there and not on the right.
func mediaSideLeft(need int32) bool {
	r, _ := mediaRect()
	mon := monitorAt(mw.mons, r.cx(), r.cy())
	need += pxAt(mShadow, mw.dpi)
	return r.L-need >= mon.Work.L || r.R+need > mon.Work.R
}

// mediaSideRender draws the floating shortcuts' pill on its shadow and puts it and the card (mw.out) together into
// mw.comp, the frame that goes on screen (mediaFinal); ca fades the pill with the content. Without the pill the card
// alone goes on screen.
func mediaSideRender(lk islandLook, now time.Time, ca float64) {
	sr := mw.sideR
	mw.final, mw.offX, mw.offY = nil, 0, 0
	if sr.Right <= sr.Left || mw.out.bmp == 0 {
		return
	}
	s := func(v int32) float64 { return float64(pxAt(v, mw.dpi)) }
	sw, sh := sr.Right-sr.Left, sr.Bottom-sr.Top
	c := &mw.sideC
	if !c.ensure(sw, sh) {
		return
	}
	px := c.begin()
	rad := float64(sh) / 2
	fw, fh := float64(sw), float64(sh)
	c.fillRoundShade(px, rect{0, 0, sw, sh}, rad, func(x, y int32) uint32 {
		return mix(lk.edge0, lk.edge1, float64(y)/fh)
	}, 0, true)
	c.fillRoundShade(px, rect{1, 1, sw - 1, sh - 1}, rad-1, func(x, y int32) uint32 {
		t := min(max(0.78*float64(x)/fw+0.22*float64(y)/fh, 0), 1)
		return mix(lk.body0, lk.body1, t*t*(3-2*t))
	}, 0, false)
	var labels []label
	for ti, t := range mw.targets {
		if t.side {
			labels = append(labels, mediaTarget(c, px, t, ti == mw.hover, lk, lk.accent, now, -sr.Left, -sr.Top))
		}
	}
	procSetBkMode.Call(c.mem, 1) // TRANSPARENT
	old, _, _ := procSelectObject.Call(c.mem, mw.fonts[mfTitle])
	for _, l := range labels {
		drawText(c.mem, mw.fonts[l.font], l.color, l.text, l.r, l.flags)
	}
	procSelectObject.Call(c.mem, old)
	c.finish(px)
	strength := 0.16
	if mw.dark {
		strength = 0.42
	}
	m := mw.shM
	if !c.shadowInto(&mw.sideOut, m, rad, s(3), s(5), strength) {
		return
	}
	W, H := mw.curW, mw.curH
	ox, oy := min(-m, sr.Left-m), min(-m, sr.Top-m)
	ex, ey := max(W+m, sr.Right+m), max(H+m, sr.Bottom+m)
	if !mw.comp.ensure(ex-ox, ey-oy) {
		return
	}
	procGdiFlush.Call()
	dst := unsafe.Slice((*uint32)(mw.comp.bits), int(mw.comp.bw)*int(mw.comp.bh))
	clear(dst)
	over := func(src *pillCanvas, x0, y0 int32, k float64) {
		sp := unsafe.Slice((*uint32)(src.bits), int(src.bw)*int(src.bh))
		for y := range src.bh {
			row := (y+y0)*mw.comp.bw + x0
			for x := range src.bw {
				p := sp[y*src.bw+x]
				if p == 0 {
					continue
				}
				if k < 1 { // premultiplied: every channel scales
					p = scalePM(p, k)
				}
				a := p >> 24
				i := row + x
				if a == 0xFF || dst[i] == 0 {
					dst[i] = p
					continue
				}
				dst[i] = addPM(p, scalePM(dst[i], float64(255-a)/255))
			}
		}
	}
	over(&mw.out, -m-ox, -m-oy, 1)
	over(&mw.sideOut, sr.Left-m-ox, sr.Top-m-oy, ca)
	mw.offX, mw.offY = -m-ox, -m-oy
	mw.final = &mw.comp
}

// scalePM scales a premultiplied BGRA pixel by k (0..1).
func scalePM(p uint32, k float64) uint32 {
	ch := func(sh uint) uint32 { return uint32(float64(p>>sh&0xFF)*k + 0.5) }
	return ch(24)<<24 | ch(16)<<16 | ch(8)<<8 | ch(0)
}

// addPM adds two premultiplied pixels (saturating).
func addPM(a, b uint32) uint32 {
	ch := func(sh uint) uint32 { return min(a>>sh&0xFF+b>>sh&0xFF, 0xFF) }
	return ch(24)<<24 | ch(16)<<16 | ch(8)<<8 | ch(0)
}
