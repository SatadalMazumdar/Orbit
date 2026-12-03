// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unsafe"
)

// TestProbe lists this machine's audio endpoints and outputs. Strictly read-only: it only
// enumerates endpoints and reads their properties / topology; it never changes defaults, connects
// Bluetooth or opens audio streams. Run on real hardware with
//
//	ORBIT_PROBE=1 orbit-audio-probe.test.exe -test.run TestProbe -test.v
//
// ORBIT_PROBE_RAW=1 also dumps every endpoint property; ORBIT_PROBE_ALL=1 includes disabled / absent ones.
func TestProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	js := func(v any) string { b, _ := json.MarshalIndent(v, "  ", "  "); return string(b) }
	groups, err := Groups()
	t.Logf("Groups (err=%v):\n  %s", err, js(groups))
	outs, err := Outputs()
	t.Logf("Outputs (err=%v, default %q):\n  %s", err, OutputName(), js(outs))

	// Raw view: every endpoint in every state with all its properties and KS filters.
	err = withCOM(func() error {
		en, err := newEnumerator()
		if err != nil {
			return err
		}
		defer release(en)
		for _, flow := range []int{eRender, eCapture} {
			var coll unsafe.Pointer
			if err := hrErr("EnumAudioEndpoints", comCall(en, slotEnumAudioEndpoints, uintptr(flow), stateMaskAll,
				uintptr(unsafe.Pointer(&coll)))); err != nil {
				return err
			}
			var n uint32
			comCall(coll, slotCollGetCount, uintptr(unsafe.Pointer(&n)))
			for i := uint32(0); i < n; i++ {
				var dev unsafe.Pointer
				if int32(comCall(coll, slotCollItem, uintptr(i), uintptr(unsafe.Pointer(&dev)))) < 0 {
					continue
				}
				e, _ := describe(dev)
				if e.state&(stateActive|stateUnplugged) == 0 && os.Getenv("ORBIT_PROBE_ALL") != "1" {
					release(dev)
					continue
				}
				t.Logf("%s state=%d %q\n    id=%s\n    filters=%q\n    devnode=%s parent=%s phone=%v btName=%q",
					flowName(flow), e.state, e.name, e.id, filterIDs(dev), e.devnode, parentInstance(e.devnode), e.phone, btName(e))
				var store unsafe.Pointer
				if os.Getenv("ORBIT_PROBE_RAW") == "1" && int32(comCall(dev, slotDevOpenPropertyStore, 0, uintptr(unsafe.Pointer(&store)))) >= 0 && store != nil {
					var c uint32
					comCall(store, slotPSGetCount, uintptr(unsafe.Pointer(&c)))
					for j := uint32(0); j < c; j++ {
						var k propKey
						if int32(comCall(store, slotPSGetAt, uintptr(j), uintptr(unsafe.Pointer(&k)))) < 0 {
							continue
						}
						var v propVariant
						if int32(comCall(store, slotPSGetValue, uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&v)))) < 0 {
							continue
						}
						if val := v.value(); val != nil {
							t.Logf("      %s,%d = %v", k.fmtid.String(), k.pid, val)
						} else {
							t.Logf("      %s,%d = <vt %d>", k.fmtid.String(), k.pid, v.vt)
						}
						v.clear()
					}
					release(store)
				}
				release(dev)
			}
			release(coll)
		}
		return nil
	})
	if err != nil {
		t.Logf("raw: %v", err)
	}
	// ORBIT_PROBE_IDS="{0.0.0.00000000}.{…},…": look endpoints up by id (GetDevice), e.g. ones the registry
	// lists under MMDevices\Audio but EnumAudioEndpoints doesn't return.
	if ids := os.Getenv("ORBIT_PROBE_IDS"); ids != "" {
		withCOM(func() error {
			en, err := newEnumerator()
			if err != nil {
				return err
			}
			defer release(en)
			for _, id := range strings.Split(ids, ",") {
				dev, err := getDevice(en, strings.TrimSpace(id))
				if err != nil {
					t.Logf("GetDevice %s: %v", id, err)
					continue
				}
				e, err := describe(dev)
				t.Logf("GetDevice %s: state=%d %q iface=%q devnode=%s phone=%v filters=%q err=%v", id, e.state, e.name, e.iface,
					e.devnode, e.phone, filterIDs(dev), err)
				release(dev)
			}
			return nil
		})
	}
}
