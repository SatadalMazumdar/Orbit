// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// Location on macOS: one fix from Core Location (Wi-Fi based on most Macs) through a CLLocationManager that lives
// on the main thread for the whole run, with a delegate class defined once. Orbit is a menu bar agent that takes
// fixes in the background (an accessory disconnected, "where is my laptop"), so it asks for "always"
// authorization; macOS shows its usual "Orbit would like to use your current location" prompt once
// (NSLocationUsageDescription in Info.plist). Location Services off, denied or restricted, an unbundled binary,
// or no fix in time: nil, nil.

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"orbit/internal/cocoa"
	"orbit/internal/model"
)

const (
	locWait     = 15 * time.Second
	locMaxAge   = 10 * time.Minute // older cached fixes are ignored
	locAccuracy = 100.0            // kCLLocationAccuracyHundredMeters

	clAuthNotDetermined  = 0
	clAuthAlways         = 3
	clAuthWhenInUse      = 4
	clErrLocationUnknown = 0
	clErrDenied          = 1
)

type locEvent struct {
	kind   int // locAuth, locFix, locFail
	status int32
	fix    model.Location
	code   int64
	msg    string
}

const (
	locAuth = iota
	locFix
	locFail
)

var loc struct {
	sync.Mutex    // one fix at a time
	mgr        ID // CLLocationManager (main thread only)

	evMu   sync.Mutex
	events chan locEvent // the waiting Location call, nil when none
}

func locSend(ev locEvent) {
	loc.evMu.Lock()
	ch := loc.events
	loc.evMu.Unlock()
	if ch != nil {
		select {
		case ch <- ev:
		default:
		}
	}
}

func locWaiter(ch chan locEvent) {
	loc.evMu.Lock()
	loc.events = ch
	loc.evMu.Unlock()
}

type clCoordinate struct{ Lat, Lon float64 } // CLLocationCoordinate2D

func locDelegateClass() ID {
	return cocoa.Define("OrbitLocationDelegate", "NSObject", []string{"CLLocationManagerDelegate"},
		cocoa.Method{Sel: "locationManager:didUpdateLocations:", Fn: func(self ID, _ cocoa.SEL, mgr, locs ID) {
			defer cocoa.Recover("location fix")
			l := cocoa.Send(locs, "lastObject")
			if l == 0 {
				return
			}
			c := cocoa.Get[clCoordinate](l, "coordinate")
			acc := cocoa.Get[float64](l, "horizontalAccuracy")
			at := time.Now()
			if ts := cocoa.Get[float64](cocoa.Send(l, "timestamp"), "timeIntervalSince1970"); ts > 0 {
				at = time.Unix(0, int64(ts*1e9))
			}
			locSend(locEvent{kind: locFix, fix: model.Location{Lat: c.Lat, Lon: c.Lon, AccuracyM: acc, Time: at.UTC(), Source: "macos"}})
		}},
		cocoa.Method{Sel: "locationManager:didFailWithError:", Fn: func(self ID, _ cocoa.SEL, mgr, err ID) {
			defer cocoa.Recover("location error")
			locSend(locEvent{kind: locFail, code: cocoa.Get[int64](err, "code"),
				msg: cocoa.GoString(cocoa.Send(err, "localizedDescription"))})
		}},
		cocoa.Method{Sel: "locationManagerDidChangeAuthorization:", Fn: func(self ID, _ cocoa.SEL, mgr ID) {
			defer cocoa.Recover("location authorization")
			locSend(locEvent{kind: locAuth, status: cocoa.Get[int32](mgr, "authorizationStatus")})
		}},
	)
}

// Location takes one fix (see above); nil, nil when there is none.
func Location(ctx context.Context) (*model.Location, error) {
	if cocoa.Load("CoreLocation") == 0 || cocoa.Class("CLLocationManager") == 0 {
		return nil, nil
	}
	usable := false
	cocoa.Pool(func() { // off the main thread: Apple warns that this can block
		bundled := cocoa.Send(cocoa.Send(cocoa.Class("NSBundle"), "mainBundle"), "bundleIdentifier") != 0
		usable = bundled && cocoa.Get[bool](cocoa.Class("CLLocationManager"), "locationServicesEnabled")
	})
	if !usable {
		return nil, nil
	}
	loc.Lock()
	defer loc.Unlock()
	ctx, cancel := context.WithTimeout(ctx, locWait)
	defer cancel()
	ch := make(chan locEvent, 8)
	locWaiter(ch)
	defer locWaiter(nil)

	var mgr ID
	var status int32
	cocoa.Main(func() {
		if loc.mgr == 0 {
			m := cocoa.New("CLLocationManager")
			if m == 0 {
				return
			}
			cocoa.Send(m, "setDelegate:", cocoa.Send(locDelegateClass(), "new")) // the manager's delegate is weak: kept forever
			cocoa.Send(m, "setDesiredAccuracy:", locAccuracy)
			loc.mgr = m
		}
		mgr = loc.mgr
		status = cocoa.Get[int32](mgr, "authorizationStatus")
	})
	if mgr == 0 {
		return nil, nil
	}
	asked, requested := false, false
	// next acts on an authorization status; true when there will be no fix (denied, restricted).
	next := func(status int32) bool {
		switch status {
		case clAuthAlways, clAuthWhenInUse:
			if !requested {
				requested = true
				cocoa.Main(func() { cocoa.Send(mgr, "requestLocation") })
			}
		case clAuthNotDetermined:
			if !asked {
				asked = true
				cocoa.Main(func() { cocoa.Send(mgr, "requestAlwaysAuthorization") })
			}
		default:
			return true
		}
		return false
	}
	if next(status) {
		return nil, nil
	}
	for {
		select {
		case <-ctx.Done():
			if requested {
				cocoa.Async(func() { cocoa.Send(mgr, "stopUpdatingLocation") }) // cancels requestLocation
			}
			return nil, nil
		case ev := <-ch:
			switch ev.kind {
			case locAuth:
				if next(ev.status) {
					return nil, nil
				}
			case locFix:
				f := ev.fix
				if math.IsNaN(f.Lat) || math.IsNaN(f.Lon) || math.Abs(f.Lat) > 90 || math.Abs(f.Lon) > 180 ||
					(f.Lat == 0 && f.Lon == 0) || f.AccuracyM < 0 || time.Since(f.Time) > locMaxAge {
					continue // invalid (negative accuracy) or stale
				}
				f.AccuracyM = math.Round(f.AccuracyM)
				return &f, nil
			case locFail:
				switch ev.code {
				case clErrDenied, clErrLocationUnknown:
					return nil, nil
				}
				return nil, fmt.Errorf("core location: %s (%d)", ev.msg, ev.code)
			}
		}
	}
}
