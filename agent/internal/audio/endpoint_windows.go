// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package audio

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// endpoint is one IMMDevice with the properties Groups / Outputs / the streams need.
type endpoint struct {
	id, flow  string
	state     uint32
	name      string // PKEY_Device_FriendlyName, e.g. "Headset (Pixel 7 Hands-Free AG Audio)"
	iface     string // PKEY_DeviceInterface_FriendlyName, e.g. "Pixel 7 Hands-Free AG Audio"
	desc      string // PKEY_Device_DeviceDesc, e.g. "Headset"
	container string // PKEY_Device_ContainerId
	devnode   string // PnP instance id of the device behind the endpoint, e.g. `BTHHFENUM\BTHHFPAUDIO\8&…`
	phone     bool   // a phone's Bluetooth Hands-Free endpoint (see classify)
	filters   []string
}

func newEnumerator() (unsafe.Pointer, error) {
	return coCreate(&clsidMMDeviceEnumerator, &iidIMMDeviceEnumerator)
}

func flowName(flow int) string {
	if flow == eCapture {
		return "capture"
	}
	return "render"
}

// scan lists the endpoints of flow whose state is in mask. withFilters also resolves the KS filter
// device ids each endpoint is connected to (see filterIDs).
func scan(en unsafe.Pointer, flow int, mask uint32, withFilters bool) ([]endpoint, error) {
	var coll unsafe.Pointer
	if err := hrErr("EnumAudioEndpoints", comCall(en, slotEnumAudioEndpoints, uintptr(flow), uintptr(mask),
		uintptr(unsafe.Pointer(&coll)))); err != nil {
		return nil, err
	}
	defer release(coll)
	var n uint32
	if err := hrErr("IMMDeviceCollection.GetCount", comCall(coll, slotCollGetCount, uintptr(unsafe.Pointer(&n)))); err != nil {
		return nil, err
	}
	out := make([]endpoint, 0, n)
	for i := uint32(0); i < n; i++ {
		var dev unsafe.Pointer
		if int32(comCall(coll, slotCollItem, uintptr(i), uintptr(unsafe.Pointer(&dev)))) < 0 || dev == nil {
			continue
		}
		e, err := describe(dev)
		if err == nil && withFilters {
			e.filters = filterIDs(dev)
		}
		release(dev)
		if err == nil {
			e.flow = flowName(flow)
			out = append(out, e)
		}
	}
	return out, nil
}

func describe(dev unsafe.Pointer) (endpoint, error) {
	var e endpoint
	var idp *uint16
	if err := hrErr("IMMDevice.GetId", comCall(dev, slotDevGetID, uintptr(unsafe.Pointer(&idp)))); err != nil {
		return e, err
	}
	e.id = coTaskString(idp)
	comCall(dev, slotDevGetState, uintptr(unsafe.Pointer(&e.state)))
	var store unsafe.Pointer
	if int32(comCall(dev, slotDevOpenPropertyStore, 0 /* STGM_READ */, uintptr(unsafe.Pointer(&store)))) >= 0 && store != nil {
		e.name = propString(store, &pkeyDeviceFriendlyName)
		e.iface = propString(store, &pkeyDeviceInterfaceFriendlyName)
		e.desc = propString(store, &pkeyDeviceDeviceDesc)
		e.container = strings.ToLower(propString(store, &pkeyDeviceContainerID))
		e.devnode = propString(store, &pkeyEndpointDevnode)
		if i := strings.Index(e.devnode, "}."); strings.HasPrefix(e.devnode, "{") && i > 0 {
			e.devnode = e.devnode[i+2:] // "{1}.BTHHFENUM\…" → "BTHHFENUM\…"
		}
		release(store)
	}
	if e.name == "" {
		e.name = e.id
	}
	if e.devnode == "" { // property missing: derive it from the KS filter path `{2}.\\?\bthhfenum#bthhfpaudio#8&…#{guid}\wave`
		for _, f := range filterIDs(dev) {
			if i := strings.Index(f, `\\?\`); i >= 0 {
				if parts := strings.Split(f[i+4:], "#"); len(parts) >= 4 {
					e.devnode = strings.ToUpper(strings.Join(parts[:3], `\`))
					break
				}
			}
		}
	}
	classify(&e)
	return e, nil
}

// filterIDs returns the device ids of the KS filters the endpoint's connectors are wired to, e.g.
// `{2}.\\?\bthhfenum#{0000111e-…}…` for a Bluetooth Hands-Free endpoint (IDeviceTopology → IConnector →
// GetDeviceIdConnectedTo; the same walk ToothTray does with GetConnectedTo → IPart → GetTopologyObject).
func filterIDs(dev unsafe.Pointer) []string {
	var topo unsafe.Pointer
	if int32(comCall(dev, slotDevActivate, uintptr(unsafe.Pointer(&iidIDeviceTopology)), clsctxAll, 0,
		uintptr(unsafe.Pointer(&topo)))) < 0 || topo == nil {
		return nil
	}
	defer release(topo)
	var n uint32
	if int32(comCall(topo, slotTopoGetConnectorCount, uintptr(unsafe.Pointer(&n)))) < 0 {
		return nil
	}
	var ids []string
	for i := uint32(0); i < n; i++ {
		var conn unsafe.Pointer
		if int32(comCall(topo, slotTopoGetConnector, uintptr(i), uintptr(unsafe.Pointer(&conn)))) < 0 || conn == nil {
			continue
		}
		var p *uint16
		if int32(comCall(conn, slotConnGetDeviceIDConnectedTo, uintptr(unsafe.Pointer(&p)))) >= 0 {
			if s := coTaskString(p); s != "" {
				ids = append(ids, s)
			}
		}
		release(conn)
	}
	return ids
}

func defaultID(en unsafe.Pointer, flow, role int) string {
	var dev unsafe.Pointer
	if int32(comCall(en, slotGetDefaultAudioEndpoint, uintptr(flow), uintptr(role), uintptr(unsafe.Pointer(&dev)))) < 0 || dev == nil {
		return ""
	}
	defer release(dev)
	var p *uint16
	if int32(comCall(dev, slotDevGetID, uintptr(unsafe.Pointer(&p)))) < 0 {
		return ""
	}
	return coTaskString(p)
}

func getDevice(en unsafe.Pointer, id string) (unsafe.Pointer, error) {
	w, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return nil, err
	}
	var dev unsafe.Pointer
	if err := hrErr("GetDevice "+id, comCall(en, slotGetDevice, uintptr(unsafe.Pointer(w)), uintptr(unsafe.Pointer(&dev)))); err != nil {
		return nil, err
	}
	if dev == nil {
		return nil, errors.New("GetDevice " + id + ": nil device")
	}
	return dev, nil
}

// classify marks a phone's Hands-Free endpoint. Windows' HFP driver (microsoft_bluetooth_hfp.inf) creates one
// BTHHFENUM\BthHFPAudio device per Bluetooth device with a Hands-Free link, for headsets (PC = audio gateway,
// named "<name> Hands-Free" on Windows 11, "<name> Hands-Free AG Audio" on Windows 10) and for phones
// (PC = hands-free unit, named "<name> Hands-Free HF Audio"). Its PnP parent is the BTHENUM node of the
// remote service it serves: {0000111E-…} (Handsfree, a headset) or {0000111F-…} (HandsfreeAudioGateway,
// a phone). The parent is authoritative and language independent; the name is only a fallback.
func classify(e *endpoint) {
	if !strings.HasPrefix(strings.ToUpper(e.devnode), `BTHHFENUM\`) {
		return
	}
	parent := strings.ToLower(parentInstance(e.devnode))
	switch {
	case strings.Contains(parent, "{0000111f-"):
		e.phone = true
	case strings.Contains(parent, "{0000111e-"):
		e.phone = false
	default:
		e.phone = strings.Contains(strings.ToLower(e.iface+" "+e.name), "hands-free hf audio")
	}
}

var (
	cfgmgr32             = windows.NewLazySystemDLL("cfgmgr32.dll")
	procCMLocateDevNodeW = cfgmgr32.NewProc("CM_Locate_DevNodeW")
	procCMGetParent      = cfgmgr32.NewProc("CM_Get_Parent")
	procCMGetDeviceIDW   = cfgmgr32.NewProc("CM_Get_Device_IDW")
	pkeyEndpointDevnode  = propKey{mustGUID("{B3F8FA53-0004-438E-9003-51A46E139BFC}"), 2} // "{1}.<PnP instance id>" (undocumented, stable since Vista)
)

// parentInstance returns the PnP instance id of the parent of the device instance id ("" on failure).
// Read-only CfgMgr32 calls; CM_LOCATE_DEVNODE_PHANTOM so it also works while the device is disconnected.
func parentInstance(id string) string {
	w, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return ""
	}
	const crSuccess, locatePhantom = 0, 1
	var inst, parent uint32
	if r, _, _ := procCMLocateDevNodeW.Call(uintptr(unsafe.Pointer(&inst)), uintptr(unsafe.Pointer(w)), locatePhantom); r != crSuccess {
		return ""
	}
	if r, _, _ := procCMGetParent.Call(uintptr(unsafe.Pointer(&parent)), uintptr(inst), 0); r != crSuccess {
		return ""
	}
	buf := make([]uint16, 512)
	if r, _, _ := procCMGetDeviceIDW.Call(uintptr(parent), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)-1), 0); r != crSuccess {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// btName strips Windows' Hands-Free suffixes from an endpoint's interface name: "Pixel 7 Hands-Free HF Audio"
// → "Pixel 7". Falls back to the text in parentheses of the endpoint name.
func btName(e endpoint) string {
	n := e.iface
	if n == "" {
		if i, j := strings.Index(e.name, "("), strings.LastIndex(e.name, ")"); i >= 0 && j > i {
			n = e.name[i+1 : j]
		}
	}
	for _, suffix := range []string{" Hands-Free HF Audio", " Hands-Free AG Audio", " Hands-Free Audio", " Hands-Free"} {
		if len(n) > len(suffix) && strings.EqualFold(n[len(n)-len(suffix):], suffix) {
			n = n[:len(n)-len(suffix)]
			break
		}
	}
	return strings.TrimSpace(n)
}
