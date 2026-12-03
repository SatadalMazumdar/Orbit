// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"cmp"
	"image"
	"image/color"
	"math"
	"net/http"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/platform"
)

// --demo only: realistic notifications, messages, contacts and calls for the demo Pixel 8, a fake desktop for
// the screen viewer, and GET/POST /api/demo/ring (loopback only, like all of demo) to make Pixel 8 ring.
// Devices and their ids come from registry/demo.go.

const (
	demoPixel     = "android-3f2a9c71d0e4b5a6"
	demoPixelName = "Pixel 8"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		if s.opt.Demo {
			s.mux.HandleFunc("GET /api/demo/ring", s.demoRing)
			s.mux.HandleFunc("POST /api/demo/ring", s.demoRing)
		}
	})
}

// seedDemo fills the feed and Pixel 8's caches with timestamps relative to now (called once by Start).
func (s *Server) seedDemo() {
	now := s.now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	mins := func(n int) time.Duration { return time.Duration(n) * time.Minute }

	type note struct {
		age                   time.Duration
		pkg, app, title, text string
	}
	feed := []note{ // newest first; the OTP is masked the way the phone's Otp.redact does
		{mins(2), "com.whatsapp", "WhatsApp", "Mom", "Dinner at 8?"},
		{mins(5), "com.google.android.calendar", "Calendar", "Standup in 10 min", "10:30 – 10:45 · Google Meet"},
		{mins(9), "in.swiggy.android", "Swiggy", "Your order is on the way", "Ravi is 6 mins away with your order from Meghana Foods."},
		{mins(14), "com.google.android.apps.messaging", "Messages", "HDFC Bank",
			"•••••• is the OTP for your txn of INR 1,249.00 at SWIGGY on card ••••••. Valid for 5 mins. Do not share it with anyone."},
		{mins(26), "com.google.android.gm", "Gmail", "Priya Sharma", "Q4 roadmap review · Attached the deck for tomorrow, have a look before standup?"},
	}
	s.feedMu.Lock()
	s.feed = s.feed[:0]
	for _, n := range feed {
		s.feed = append(s.feed, model.FeedItem{ID: config.RandomHex(8), From: demoPixel, FromName: demoPixelName, Time: ago(n.age),
			Key: "0|" + n.pkg + "|" + config.RandomHex(4), Pkg: n.pkg, App: n.app, Title: n.title, Text: n.text})
	}
	s.feedMu.Unlock()

	msg := func(age time.Duration, in bool, body string) model.SMSMessage {
		return model.SMSMessage{Body: body, Time: ago(age), Inbound: in}
	}
	s.sms.replace(demoPixel, []model.SMSThread{
		{ThreadID: "12", Address: "+91 98450 12345", Name: "Mom", Messages: []model.SMSMessage{
			msg(mins(2), true, "Dinner at 8? Making your favourite paneer"),
			msg(mins(64), false, "Leaving office at 7:15, will pick up curd on the way"),
			msg(mins(190), true, "Did you eat lunch?"),
			msg(mins(185), false, "Yes! Had biryani with the team"),
		}},
		{ThreadID: "31", Address: "+91 99000 54321", Name: "Rahul", Messages: []model.SMSMessage{
			msg(mins(33), true, "Cool, ₹200 each. UPI me later"),
			msg(mins(35), false, "I'm in. Bringing Arjun too"),
			msg(mins(41), true, "Bro, football tonight at 9? Booking the turf"),
		}},
		{ThreadID: "7", Address: "AX-HDFCBK", Messages: []model.SMSMessage{
			msg(mins(14), true, "•••••• is the OTP for your txn of INR 1,249.00 at SWIGGY on card ••••••. Valid for 5 mins. Do not share it with anyone."),
			msg(mins(13), true, "INR 1,249.00 spent on HDFC Bank Card x4821 at SWIGGY. Avl limit: INR 1,86,410.50. Not you? Call 18002586161"),
		}},
		{ThreadID: "4", Address: "VM-AIRTEL", Messages: []model.SMSMessage{
			msg(mins(310), true, "You've used 80% of today's 2GB data. Recharge with ₹349 for unlimited 5G: airtel.in/5g"),
		}},
	}, now)

	num := func(n, label string) []model.ContactNumber { return []model.ContactNumber{{Number: n, Label: label}} }
	s.cts.replace(demoPixel, model.ContactsSyncBody{
		Contacts: []model.Contact{
			{ID: "1", Name: "Mom", Starred: true, Numbers: num("+91 98450 12345", "mobile")},
			{ID: "2", Name: "Dad", Starred: true, Numbers: num("+91 98450 67890", "mobile")},
			{ID: "3", Name: "Rahul Verma", Starred: true, Numbers: num("+91 99000 54321", "mobile")},
			{ID: "4", Name: "Priya Sharma", Numbers: []model.ContactNumber{{Number: "+91 98860 11223", Label: "mobile"},
				{Number: "+91 80 4718 2200", Label: "work"}}},
			{ID: "5", Name: "Arjun Mehta", Numbers: num("+91 97400 33445", "mobile")},
			{ID: "6", Name: "Ananya Iyer", Numbers: num("+91 90080 55667", "mobile")},
			{ID: "7", Name: "Karthik Rao", Numbers: num("+91 98440 77889", "work")},
			{ID: "8", Name: "Neha Kapoor", Numbers: num("+91 99720 99001", "mobile")},
			{ID: "9", Name: "Dr. Suresh (Clinic)", Numbers: num("+91 80 4123 4567", "work")},
		},
		Recents: []model.RecentCall{
			{Number: "+91 99000 54321", Type: model.RecentMissed, Time: ago(mins(50))},
			{Number: "+91 98450 12345", Type: model.RecentOut, Time: ago(mins(68)), DurationSec: 272},
			{Number: "+91 98860 11223", Type: model.RecentIn, Time: ago(mins(195)), DurationSec: 734},
			{Number: "+91 98440 77889", Type: model.RecentOut, Time: ago(26 * time.Hour), DurationSec: 95},
			{Number: "+91 140 455 0011", Type: model.RecentMissed, Time: ago(29 * time.Hour)},
		},
	}, now)

	// "seen …" in Settings → Pair & permissions
	s.authMu.Lock()
	if s.seenAt == nil {
		s.seenAt = map[string]time.Time{}
	}
	s.seenAt[demoPixel] = ago(40 * time.Second)
	s.seenAt["5e6f7a8b9c0d1e2f"] = ago(4 * time.Second)
	s.seenAt["android-9b1c4e7f20a35d68"] = ago(3 * time.Hour)
	s.authMu.Unlock()
}

// demoRing: /api/demo/ring?in=<seconds, default 3>&name=<contact, default Mom>&number= — Pixel 8 rings after the
// delay (the dashboard shows the incoming-call card on its next /api/calls poll).
func (s *Server) demoRing(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	delay, err := queryNum(q, "in", 3, 0, 300)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name, number := cmp.Or(strings.TrimSpace(q.Get("name")), "Mom"), strings.TrimSpace(q.Get("number"))
	if number == "" {
		if cs, _, _, _ := s.cts.get(demoPixel, name, s.now()); len(cs) > 0 {
			name, number = cs[0].Name, cs[0].Numbers[0].Number
		} else {
			number = "+91 98765 43210"
		}
	}
	s.opt.After(time.Duration(delay*float64(time.Second)), func() {
		s.calls.op.Lock()
		defer s.calls.op.Unlock()
		s.calls.set(func() { delete(s.calls.m, demoPixel) })
		s.calls.apply(demoPixel, demoPixelName, model.CallBody{CallID: config.RandomHex(4), State: model.CallRinging,
			Number: number, Name: name, Incoming: true, Time: s.now()})
		logf("demo: %s rings", demoPixelName)
		s.callsChanged()
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": name + " calls " + demoPixelName + " in " +
		time.Duration(delay*float64(time.Second)).String()})
}

// demoCall stands in for doCall in demo: no phone; the call book alone changes.
func (s *Server) demoCall(d model.Device, act, number, _ string) (string, *apiError) {
	s.calls.op.Lock()
	defer s.calls.op.Unlock()
	defer s.callsChanged()
	e := s.calls.get(d.ID)
	now := s.now()
	switch act {
	case model.CallDecline, model.CallHangup:
		s.calls.set(func() { delete(s.calls.m, d.ID) })
		return map[string]string{model.CallDecline: "Declining the call on ", model.CallHangup: "Hanging up on "}[act] + d.Name, nil
	case model.CallAnswer:
		if e == nil {
			return "", &apiError{http.StatusConflict, "No call on " + d.Name}
		}
		s.calls.set(func() {
			if e.info.State == model.CallRinging {
				e.info.State, e.info.Since, e.at = model.CallOffhook, now, now
			}
		})
		return "Answering on " + d.Name, nil
	case model.CallDial:
		number = strings.TrimSpace(number)
		if !validNumber(number) {
			return "", &apiError{http.StatusBadRequest, "enter a phone number"}
		}
		if e != nil {
			return "", &apiError{http.StatusConflict, d.Name + " is already in a call"}
		}
		s.calls.put(d.ID, &callEntry{info: model.CallInfo{PhoneID: d.ID, PhoneName: d.Name, State: model.CallOffhook,
			Number: number, Since: now}, at: now, confirmed: true})
		return "Calling " + number + " on " + d.Name, nil
	}
	return "", &apiError{http.StatusNotFound, "unknown call action"}
}

// ---- fake desktop for the screen viewer ----------------------------------------------------------------

type demoScreen struct{}

func (demoScreen) Monitors() ([]platform.Monitor, error) {
	return []platform.Monitor{{Width: 1920, Height: 1080, Primary: true}}, nil
}

func (demoScreen) Open(m platform.Monitor, scale float64) (platform.Grabber, error) {
	w, h := max(1, int(float64(m.Width)*scale)), max(1, int(float64(m.Height)*scale))
	g := &demoGrabber{bg: image.NewRGBA(image.Rect(0, 0, w, h)), frame: image.NewRGBA(image.Rect(0, 0, w, h)),
		k: float64(w) / 1920, t0: time.Now()}
	paintDesktop(pen{g.bg, g.k})
	return g, nil
}

func (demoScreen) Input(platform.Monitor, []platform.InputEvent) error { return nil }

// demoGrabber serves the painted desktop with a slowly drifting mouse pointer so the stream looks live.
type demoGrabber struct {
	bg, frame *image.RGBA
	k         float64
	t0        time.Time
}

func (g *demoGrabber) Grab() (*image.RGBA, error) {
	copy(g.frame.Pix, g.bg.Pix)
	t := time.Since(g.t0).Seconds()
	x, y := 760+260*math.Sin(t*0.5), 520+170*math.Sin(t*0.8+1)
	arrow := []float64{0, 0, 0, 26, 7, 20, 12, 31, 16, 29, 11, 19, 19, 19}
	p := pen{g.frame, g.k}
	for _, o := range [][2]float64{{-1.5, 0}, {1.5, 0}, {0, -1.5}, {0, 1.5}} {
		p.poly(x+o[0], y+o[1], arrow, rgba(0, 0, 0, 230))
	}
	p.poly(x, y, arrow, rgba(255, 255, 255, 255))
	return g.frame, nil
}

func (g *demoGrabber) Close() {}

func rgba(r, g, b, a uint8) color.NRGBA { return color.NRGBA{r, g, b, a} }

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), l(a.A, b.A)}
}

// pen draws in 1920×1080 design pixels, scaled by k onto img.
type pen struct {
	img *image.RGBA
	k   float64
}

func (p pen) blend(x, y int, c color.NRGBA, cov float64) {
	if !(image.Point{x, y}.In(p.img.Rect)) || cov <= 0 {
		return
	}
	i, a := p.img.PixOffset(x, y), min(cov, 1)*float64(c.A)/255
	for j, v := range [3]uint8{c.R, c.G, c.B} {
		p.img.Pix[i+j] = uint8(float64(p.img.Pix[i+j])*(1-a) + float64(v)*a + 0.5)
	}
	p.img.Pix[i+3] = 255
}

// fill paints a rounded rectangle; f gives the colour at (u, v) in 0..1 across it.
func (p pen) fill(x0, y0, x1, y1, r float64, f func(u, v float64) color.NRGBA) {
	x0, y0, x1, y1, r = x0*p.k, y0*p.k, x1*p.k, y1*p.k, r*p.k
	for y := int(math.Floor(y0)); y < int(math.Ceil(y1)); y++ {
		for x := int(math.Floor(x0)); x < int(math.Ceil(x1)); x++ {
			cx, cy := float64(x)+0.5, float64(y)+0.5
			dx, dy := max(x0+r-cx, cx-(x1-r), 0), max(y0+r-cy, cy-(y1-r), 0)
			cov := min(cx-x0+0.5, x1-cx+0.5, cy-y0+0.5, y1-cy+0.5, 1)
			if dx > 0 && dy > 0 {
				cov = min(cov, r-math.Hypot(dx, dy)+0.5)
			}
			p.blend(x, y, f((cx-x0)/(x1-x0), (cy-y0)/(y1-y0)), cov)
		}
	}
}

func (p pen) box(x0, y0, x1, y1, r float64, c color.NRGBA) {
	p.fill(x0, y0, x1, y1, r, func(float64, float64) color.NRGBA { return c })
}

func (p pen) grad(x0, y0, x1, y1, r float64, a, b color.NRGBA) {
	p.fill(x0, y0, x1, y1, r, func(u, v float64) color.NRGBA { return mix(a, b, (u+v)/2) })
}

func (p pen) dot(cx, cy, r float64, c color.NRGBA) { p.box(cx-r, cy-r, cx+r, cy+r, r, c) }

// shadow is a soft drop shadow under a window.
func (p pen) shadow(x0, y0, x1, y1, r float64) {
	for i := 8.0; i >= 1; i-- {
		p.box(x0-i*2, y0-i*2+8, x1+i*2, y1+i*2+8, r+i*2, rgba(0, 0, 0, 9))
	}
}

// lines draws placeholder text: bars of the given widths, gap apart.
func (p pen) lines(x, y, h, gap float64, c color.NRGBA, widths ...float64) {
	for i, w := range widths {
		p.box(x, y+float64(i)*gap, x+w, y+float64(i)*gap+h, h/2, c)
	}
}

// poly fills the polygon pts (x,y pairs, design pixels relative to ox,oy) with the even-odd rule.
func (p pen) poly(ox, oy float64, pts []float64, c color.NRGBA) {
	xs, ys := make([]float64, len(pts)/2), make([]float64, len(pts)/2)
	lx, ly, hx, hy := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i := range xs {
		xs[i], ys[i] = (ox+pts[2*i])*p.k, (oy+pts[2*i+1])*p.k
		lx, ly, hx, hy = min(lx, xs[i]), min(ly, ys[i]), max(hx, xs[i]), max(hy, ys[i])
	}
	for y := int(ly); y <= int(hy); y++ {
		for x := int(lx); x <= int(hx); x++ {
			px, py, in := float64(x)+0.5, float64(y)+0.5, false
			for i, j := 0, len(xs)-1; i < len(xs); j, i = i, i+1 {
				if (ys[i] > py) != (ys[j] > py) && px < (xs[j]-xs[i])*(py-ys[i])/(ys[j]-ys[i])+xs[i] {
					in = !in
				}
			}
			if in {
				p.blend(x, y, c, 1)
			}
		}
	}
}

// paintDesktop paints a Windows-like desktop: wallpaper, icons, a browser, a music player, a weather widget, an
// Orbit toast and the taskbar.
func paintDesktop(p pen) {
	white, ink, faint := rgba(255, 255, 255, 255), rgba(51, 65, 85, 255), rgba(203, 213, 225, 255)
	// wallpaper: indigo → teal with two soft glows
	p.fill(0, 0, 1920, 1080, 0, func(u, v float64) color.NRGBA {
		c := mix(rgba(30, 27, 75, 255), rgba(15, 118, 110, 255), u*0.65+v*0.35)
		c = mix(c, rgba(192, 132, 252, 255), 0.55*math.Max(0, 1-math.Hypot(u-0.78, v-0.22)/0.42))
		return mix(c, rgba(251, 146, 60, 255), 0.35*math.Max(0, 1-math.Hypot(u-0.12, v-0.95)/0.35))
	})
	// desktop icons
	for i, c := range []color.NRGBA{rgba(96, 165, 250, 255), rgba(250, 204, 21, 255), rgba(74, 222, 128, 255), rgba(244, 114, 182, 255)} {
		y := 36 + float64(i)*112
		p.grad(40, y, 100, y+56, 12, c, mix(c, white, 0.35))
		p.box(38, y+68, 102, y+78, 5, rgba(255, 255, 255, 200))
	}

	// browser window
	p.shadow(160, 70, 1190, 870, 12)
	p.box(160, 70, 1190, 870, 12, white)
	p.box(160, 70, 1190, 118, 12, rgba(226, 232, 240, 255))
	p.box(160, 100, 1190, 118, 0, rgba(226, 232, 240, 255))
	p.box(172, 80, 430, 118, 10, white)
	p.dot(194, 99, 8, rgba(99, 102, 241, 255))
	p.box(212, 94, 380, 104, 5, faint)
	p.box(1060, 93, 1074, 95, 0, ink)
	p.box(1100, 87, 1112, 89, 0, ink)
	p.box(1100, 87, 1102, 101, 0, ink)
	p.box(1110, 87, 1112, 101, 0, ink)
	p.box(1100, 99, 1112, 101, 0, ink)
	p.box(1140, 87, 1160, 103, 3, rgba(239, 68, 68, 255))
	p.box(160, 118, 1190, 164, 0, white)
	p.dot(190, 141, 10, rgba(226, 232, 240, 255))
	p.dot(220, 141, 10, rgba(226, 232, 240, 255))
	p.box(250, 125, 1040, 157, 16, rgba(241, 245, 249, 255))
	p.dot(272, 141, 6, rgba(34, 197, 94, 255))
	p.box(288, 136, 560, 146, 5, faint)
	p.box(160, 164, 1190, 165, 0, rgba(226, 232, 240, 255))
	p.dot(214, 200, 14, rgba(124, 58, 237, 255))
	p.box(238, 194, 330, 206, 6, ink)
	p.lines(820, 195, 10, 0, faint, 70)
	p.lines(910, 195, 10, 0, faint, 70)
	p.box(1010, 186, 1140, 214, 14, rgba(79, 70, 229, 255))
	p.grad(200, 236, 1150, 470, 18, rgba(99, 102, 241, 255), rgba(6, 182, 212, 255))
	p.box(250, 290, 700, 318, 14, white)
	p.box(250, 332, 600, 360, 14, white)
	p.lines(250, 384, 12, 22, rgba(255, 255, 255, 190), 420, 360)
	p.box(250, 420, 410, 450, 15, white)
	p.dot(960, 352, 78, rgba(255, 255, 255, 60))
	p.dot(1030, 300, 40, rgba(255, 255, 255, 80))
	for i, c := range [][2]color.NRGBA{
		{rgba(251, 146, 60, 255), rgba(244, 63, 94, 255)},
		{rgba(52, 211, 153, 255), rgba(14, 165, 233, 255)},
		{rgba(192, 132, 252, 255), rgba(236, 72, 153, 255)},
	} {
		x := 200 + float64(i)*322
		p.box(x, 500, x+306, 700, 14, rgba(241, 245, 249, 255))
		p.grad(x, 500, x+306, 614, 14, c[0], c[1])
		p.box(x, 600, x+306, 614, 0, rgba(241, 245, 249, 255))
		p.lines(x+18, 620, 12, 24, ink, 200)
		p.lines(x+18, 650, 9, 18, faint, 260, 180)
	}
	p.lines(200, 736, 11, 26, faint, 900, 860, 920, 640, 780)

	// music player (dark), overlapping the browser
	p.shadow(1080, 300, 1580, 840, 14)
	p.box(1080, 300, 1580, 840, 14, rgba(17, 24, 39, 255))
	p.dot(1104, 324, 6, rgba(75, 85, 99, 255))
	p.dot(1124, 324, 6, rgba(75, 85, 99, 255))
	p.fill(1110, 350, 1330, 570, 12, func(u, v float64) color.NRGBA {
		c := mix(rgba(249, 115, 22, 255), rgba(219, 39, 119, 255), (u+v)/2)
		return mix(c, rgba(253, 224, 71, 255), 0.6*math.Max(0, 1-math.Hypot(u-0.3, v-0.3)/0.35))
	})
	p.box(1352, 380, 1540, 400, 10, white)
	p.lines(1352, 416, 12, 26, rgba(156, 163, 175, 255), 130, 96)
	p.box(1352, 520, 1440, 552, 16, rgba(34, 197, 94, 255))
	p.box(1110, 594, 1550, 598, 2, rgba(55, 65, 81, 255))
	p.box(1110, 594, 1374, 598, 2, rgba(34, 197, 94, 255))
	p.dot(1374, 596, 7, white)
	p.dot(1330, 636, 22, white)
	p.poly(1323, 625, []float64{0, 0, 0, 22, 17, 11}, rgba(17, 24, 39, 255))
	p.dot(1270, 636, 10, rgba(156, 163, 175, 255))
	p.dot(1390, 636, 10, rgba(156, 163, 175, 255))
	for i, c := range []color.NRGBA{rgba(56, 189, 248, 255), rgba(167, 139, 250, 255), rgba(251, 113, 133, 255)} {
		y := 684 + float64(i)*50
		p.grad(1110, y, 1148, y+38, 6, c, mix(c, rgba(17, 24, 39, 255), 0.4))
		p.box(1164, y+6, 1164+170-float64(i)*30, y+16, 5, rgba(229, 231, 235, 255))
		p.box(1164, y+24, 1164+100+float64(i)*14, y+32, 4, rgba(107, 114, 128, 255))
		p.box(1510, y+14, 1550, y+24, 5, rgba(107, 114, 128, 255))
	}

	// weather widget (glass)
	p.box(1630, 60, 1880, 230, 20, rgba(255, 255, 255, 46))
	p.dot(1690, 120, 30, rgba(251, 191, 36, 255))
	p.dot(1714, 136, 22, rgba(255, 255, 255, 235))
	p.dot(1736, 130, 18, rgba(255, 255, 255, 235))
	p.box(1760, 96, 1850, 132, 12, white)
	p.lines(1660, 176, 10, 22, rgba(255, 255, 255, 190), 160, 110)

	// Orbit toast
	p.shadow(1560, 900, 1890, 1010, 14)
	p.box(1560, 900, 1890, 1010, 14, rgba(31, 41, 55, 240))
	p.grad(1580, 920, 1628, 968, 12, rgba(99, 102, 241, 255), rgba(14, 165, 233, 255))
	p.dot(1604, 944, 9, white)
	p.box(1644, 924, 1780, 936, 6, white)
	p.lines(1644, 950, 9, 20, rgba(156, 163, 175, 255), 210, 150)

	// taskbar
	p.box(0, 1032, 1920, 1080, 0, rgba(15, 23, 42, 215))
	icons := []color.NRGBA{rgba(59, 130, 246, 255), rgba(148, 163, 184, 255), rgba(250, 204, 21, 255), rgba(14, 165, 233, 255),
		rgba(30, 41, 59, 255), rgba(34, 197, 94, 255), rgba(139, 92, 246, 255)}
	for i, c := range icons {
		x := 960 - float64(len(icons))*26 + float64(i)*52
		p.grad(x+6, 1038, x+42, 1074, 8, c, mix(c, white, 0.25))
		if i == 0 { // Start
			for _, o := range [][2]float64{{12, 1044}, {25, 1044}, {12, 1057}, {25, 1057}} {
				p.box(x+o[0], o[1], x+o[0]+11, o[1]+11, 2, white)
			}
		}
		if i == 3 || i == 5 {
			p.box(x+18, 1076, x+30, 1079, 1.5, rgba(148, 163, 184, 255))
		}
	}
	p.box(1720, 1046, 1760, 1056, 5, rgba(255, 255, 255, 140))
	p.box(1790, 1042, 1870, 1052, 5, rgba(255, 255, 255, 220))
	p.box(1800, 1058, 1870, 1066, 4, rgba(255, 255, 255, 160))
}
