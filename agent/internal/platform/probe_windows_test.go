// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestProbe prints what this machine reports. Strictly read-only: no dialogs, windows, registry writes
// or folder creation (the *Dir paths are computed, not ensured). Run on real hardware with
//
//	ORBIT_PROBE=1 orbit-probe.test.exe -test.run TestProbe -test.v
func TestProbe(t *testing.T) {
	if os.Getenv("ORBIT_PROBE") != "1" {
		t.Skip("set ORBIT_PROBE=1 to probe this machine")
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	timed := func(name string, f func() any) {
		start := time.Now()
		v := f()
		t.Logf("%-18s %s   (%v)", name+":", js(v), time.Since(start).Round(time.Millisecond))
	}

	t.Logf("Hostname:          %s", Hostname())
	t.Logf("ConfigDir:         %s", configDir())
	t.Logf("DataDir:           %s", dataDir())
	t.Logf("InstallDir:        %s", InstallDir())
	t.Logf("InstalledExe:      %s", InstalledExe())
	t.Logf("TailscaleCLI(\"\"):  %s", TailscaleCLI(""))
	timed("Battery", func() any { return Battery() })
	timed("Network", func() any { return Network() })
	timed("Network (cached)", func() any { return Network() })
	timed("WakeInfos", func() any { return WakeInfos() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	timed("Accessories", func() any { return Accessories(ctx) })
	t.Logf("Uptime:            %v", Uptime().Round(time.Second))
	t.Logf("HibernateAvail.:   %v", HibernateAvailable())
	t.Logf("Autostart:         %v", Autostart())
	t.Logf("IsInstalled:       %v", IsInstalled())

	// Raw inputs behind the picks above.
	for _, n := range adapters() {
		var ips []string
		for _, a := range n.ipv4 {
			ips = append(ips, a.String())
		}
		t.Logf("  nic #%-3d %-28q %-44q type=%-3d up=%-5v gw=%-5v hw=%v/%v virtual=%-5v physical=%-5v mac=%s ipv4=%v",
			n.index, n.name, n.desc, n.ifType, n.up, n.gateway, n.hwKnown, n.hardware, n.virtual(), n.physical(), n.mac, ips)
	}
	if h, ifs := wlanInterfaces(); h != 0 {
		procWlanCloseHandle.Call(uintptr(h), 0)
		for _, w := range ifs {
			t.Logf("  wlan %s %q state=%d", w.guid.String(), w.desc, w.state)
		}
	} else {
		t.Logf("  wlan: no WLAN service/handle")
	}
	t.Logf("  firewall rule state: %d (0 unknown, 1 missing, 2 differs, 3 ok)", firewallRule(InstalledExe(), 47800))
	start := time.Now()
	rows, err := btRows(ctx)
	timed("BluetoothRadio", func() any { return BluetoothRadio() })
	timed("BondedPhones", func() any { p, err := BondedPhones(ctx); return map[string]any{"phones": p, "err": fmt.Sprint(err)} })
	t.Logf("  bluetooth raw (%v, err=%v): %s", time.Since(start).Round(time.Millisecond), err, js(rows))
}
