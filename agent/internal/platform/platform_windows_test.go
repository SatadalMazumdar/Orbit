// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"context"
	"net"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	"orbit/internal/model"
)

// The contract in platform.go, checked at compile time.
var (
	_ func() string                                  = Hostname
	_ func() string                                  = ConfigDir
	_ func() string                                  = DataDir
	_ func() string                                  = InstallDir
	_ func() string                                  = InstalledExe
	_ func() bool                                    = IsInstalled
	_ func(string) string                            = TailscaleCLI
	_ func() *model.Battery                          = Battery
	_ func() model.Network                           = Network
	_ func() []model.WakeInfo                        = WakeInfos
	_ func(context.Context) []model.Accessory        = Accessories
	_ func() time.Duration                           = Uptime
	_ func() bool                                    = HibernateAvailable
	_ func(string, int) error                        = Do
	_ func(string, []string) error                   = RunDetached
	_ func(string, ...string) *exec.Cmd              = HiddenCommand
	_ func() bool                                    = Autostart
	_ func(bool) error                               = SetAutostart
	_ func(InstallOptions) error                     = Install
	_ func(bool) error                               = Uninstall
	_ func() (release func(), alreadyRunning bool)   = SingleInstance
	_ func()                                         = AttachConsole
	_ func(string, string) bool                      = Confirm
	_ func(string, string)                           = Alert
	_ func(string)                                   = OpenWindow
	_ func()                                         = CloseWindow
	_ func(string) error                             = OpenBrowser
	_ func(string) error                             = OpenPath
	_ func(context.Context) (*model.Location, error) = Location
	_ func([]byte)                                   = SetupNotifications
	_ func(Note)                                     = Notify
	_ func() (string, error)                         = ClipboardText
	_ func(string) error                             = SetClipboardText
	_ func() string                                  = DownloadsDir
	_ func(bool) error                               = SetKeepAwake
	_ func(context.Context) ([]BTDevice, error)      = PairedBluetooth
)

func TestToastXML(t *testing.T) {
	x := toastXML(Note{Title: `Tom & "Jerry" <3`, Text: "line1\nline2\x01", URL: "https://a.b/?x=1&y=2"})
	for _, want := range []string{`activationType="protocol" launch="https://a.b/?x=1&amp;y=2"`,
		`<text hint-maxLines="1">Tom &amp; &#34;Jerry&#34; &lt;3</text>`, `<text>line1&#xA;line2</text>`} {
		if !strings.Contains(x, want) {
			t.Errorf("toast XML %s\nmissing %s", x, want)
		}
	}
	x = toastXML(Note{Title: "Ring", Ring: true, Path: `C:\Users\a\Downloads\Orbit`})
	for _, want := range []string{`activationType="foreground" launch="open:C:\Users\a\Downloads\Orbit" duration="long"`,
		`<audio silent="true"/>`, `arguments="ring_stop"`} {
		if !strings.Contains(x, want) {
			t.Errorf("ring toast XML %s\nmissing %s", x, want)
		}
	}
	x = toastXML(Note{Title: "Ann", Long: true, Args: "orbit:show", Buttons: []NoteButton{{"Answer on phone", "orbit:call:answer_phone:p1"},
		{"Bad", "ring_stop"}, {"Decline", "orbit:call:decline:p1"}}})
	for _, want := range []string{`launch="orbit:show" duration="long"`, `<action content="Answer on phone" arguments="orbit:call:answer_phone:p1"`,
		`<action content="Decline" arguments="orbit:call:decline:p1"`} {
		if !strings.Contains(x, want) {
			t.Errorf("call toast XML %s\nmissing %s", x, want)
		}
	}
	if strings.Contains(x, "Bad") {
		t.Errorf("call toast XML %s has a non-orbit button", x)
	}
	// PROTOCOL 47: a reply box with its Send button first, then the other buttons; a reply without "orbit:" args is dropped
	x = toastXML(Note{Title: "Ann", Args: "orbit:notifs", Reply: &NoteReply{Placeholder: "Reply", Label: "Send", Args: "orbit:notif:reply:f1:0"},
		Buttons: []NoteButton{{"Dismiss", "orbit:notif:dismiss:f1"}}})
	for _, want := range []string{`<actions><input id="reply" type="text" placeHolderContent="Reply"/>` +
		`<action content="Send" arguments="orbit:notif:reply:f1:0" activationType="foreground" hint-inputId="reply"/>` +
		`<action content="Dismiss" arguments="orbit:notif:dismiss:f1" activationType="foreground"/></actions>`} {
		if !strings.Contains(x, want) {
			t.Errorf("reply toast XML %s\nmissing %s", x, want)
		}
	}
	if x = toastXML(Note{Title: "Ann", Reply: &NoteReply{Args: "open:x"}}); strings.Contains(x, "<input") {
		t.Errorf("reply toast with foreign args %s", x)
	}
	if x = toastXML(Note{Title: "Ann", Reply: &NoteReply{Args: "orbit:notifs"}}); strings.Contains(x, "<input") {
		t.Errorf("reply box whose Send isn't a reply %s", x)
	}
	x = toastXML(Note{Device: "Pixel\u202e 8", Title: "\u202eFile from Desk", Text: "a\u200bb"})
	if !strings.Contains(x, `<text hint-maxLines="1">Pixel 8: File from Desk</text>`) || !strings.Contains(x, `<text>ab</text>`) {
		t.Errorf("device toast XML %s", x)
	}
}

func TestWithinAndVerbatim(t *testing.T) {
	if !within(`C:\Users\A\Downloads\Orbit\x.txt`, `c:\users\a\downloads\orbit`) || within(`C:\Users\A\Downloads\Orbit2`, `C:\Users\A\Downloads\Orbit`) ||
		!within(`C:\Users\A\Downloads\Orbit`, `C:\Users\A\Downloads\Orbit\`) {
		t.Error("within")
	}
	if stripVerbatim(`\\?\C:\x`) != `C:\x` || stripVerbatim(`\\?\UNC\srv\s`) != `\\srv\s` {
		t.Error("stripVerbatim")
	}
	if !cloudTag(0x9000001A) || !cloudTag(0x9000701A) || cloudTag(0xA000000C) || cloudTag(0xA0000003) {
		t.Error("cloudTag")
	}
	if quotablePath(`C:\a"b\Orbit.exe`) == nil || quotablePath(`C:\%TEMP%\Orbit.exe`) == nil || quotablePath(`Orbit.exe`) == nil ||
		quotablePath(`C:\Users\A\AppData\Local\Programs\Orbit\Orbit.exe`) != nil {
		t.Error("quotablePath")
	}
}

const ptr64 = unsafe.Sizeof(uintptr(0)) == 8

func TestWin32StructSizes(t *testing.T) {
	pick := func(a64, a32 uintptr) uintptr {
		if ptr64 {
			return a64
		}
		return a32
	}
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"INPUT", unsafe.Sizeof(input{}), pick(40, 28)},
		{"SHELLEXECUTEINFOW", unsafe.Sizeof(shellExecuteInfo{}), pick(112, 60)},
		{"WNDCLASSEXW", unsafe.Sizeof(wndClassEx{}), pick(80, 48)},
		{"MSG", unsafe.Sizeof(winMsg{}), pick(48, 32)},
		{"WLAN_INTERFACE_INFO", unsafe.Sizeof(wlanInterfaceInfo{}), 532},
		{"WLAN_CONNECTION_ATTRIBUTES", unsafe.Sizeof(wlanConnectionAttributes{}), 604},
		{"MONITORINFO", unsafe.Sizeof(monitorInfo{}), 40},
		{"MINMAXINFO", unsafe.Sizeof(minMaxInfo{}), 40},
		{"SYSTEM_POWER_STATUS", unsafe.Sizeof(systemPowerStatus{}), 12},
	} {
		if c.got != c.want {
			t.Errorf("sizeof(%s) = %d, want %d", c.name, c.got, c.want)
		}
	}
	if off := unsafe.Offsetof(input{}.Ki); off != pick(8, 4) {
		t.Errorf("INPUT.ki offset = %d", off)
	}
	if off := unsafe.Offsetof(wlanConnectionAttributes{}.SignalQuality); off != 576 {
		t.Errorf("wlanSignalQuality offset = %d, want 576", off)
	}
}

func TestBatteryFrom(t *testing.T) {
	for _, c := range []struct {
		s    systemPowerStatus
		want *model.Battery
	}{
		{systemPowerStatus{ACLineStatus: 1, BatteryFlag: 128, BatteryLifePercent: 255}, nil}, // desktop
		{systemPowerStatus{ACLineStatus: 1, BatteryFlag: 255, BatteryLifePercent: 255}, nil}, // unknown
		{systemPowerStatus{ACLineStatus: 1, BatteryFlag: 8 | 1, BatteryLifePercent: 83}, &model.Battery{Level: 83, Charging: true, Plugged: true}},
		{systemPowerStatus{ACLineStatus: 0, BatteryFlag: 2, BatteryLifePercent: 20}, &model.Battery{Level: 20}},
		{systemPowerStatus{ACLineStatus: 1, BatteryFlag: 1, BatteryLifePercent: 100}, &model.Battery{Level: 100, Plugged: true}},
		{systemPowerStatus{ACLineStatus: 255, BatteryFlag: 255, BatteryLifePercent: 50}, &model.Battery{Level: 50}},
	} {
		if got := batteryFrom(c.s); !reflect.DeepEqual(got, c.want) {
			t.Errorf("batteryFrom(%+v) = %+v, want %+v", c.s, got, c.want)
		}
	}
}

func ipnet(s string) net.IPNet {
	ip, n, _ := net.ParseCIDR(s)
	return net.IPNet{IP: ip.To4(), Mask: n.Mask}
}

func TestBroadcast(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.45/24": "192.168.1.255",
		"10.1.2.3/16":     "10.1.255.255",
		"172.16.5.4/20":   "172.16.15.255",
		"100.64.100.16/32": "",
		"10.0.0.1/31":     "",
	} {
		if got := broadcast(ipnet(in)); got != want {
			t.Errorf("broadcast(%s) = %q, want %q", in, got, want)
		}
	}
}

// hostNICs mirrors the adapters of the development PC (see probe output).
func hostNICs() []nic {
	mac := func(s string) net.HardwareAddr { m, _ := net.ParseMAC(s); return m }
	return []nic{
		{index: 20, name: "Wi-Fi", desc: "Intel(R) Wi-Fi 6 AX201 160MHz", ifType: 71, mac: mac("0C:00:00:00:CB:87"),
			ipv4: []net.IPNet{ipnet("169.254.49.239/16")}, hwKnown: true, hardware: true},
		{index: 19, name: "Local Area Connection* 10", desc: "Microsoft Wi-Fi Direct Virtual Adapter #2", ifType: 71,
			mac: mac("0E:00:00:00:CB:87"), hwKnown: true},
		{index: 41, name: "vEthernet (FSE HostVnic)", desc: "Hyper-V Virtual Ethernet Container Adapter", ifType: 6, up: true,
			mac: mac("00:15:5D:00:00:AB"), hwKnown: true},
		{index: 31, name: "Tailscale", desc: "Tailscale Tunnel", ifType: 53, up: true, ipv4: []net.IPNet{ipnet("100.64.100.16/32")}},
		{index: 11, name: "Ethernet", desc: "Realtek Gaming 2.5GbE Family Controller", ifType: 6, up: true, gateway: true, metric: 25,
			mac: mac("2C:00:00:00:73:38"), ipv4: []net.IPNet{ipnet("192.168.1.45/24")}, hwKnown: true, hardware: true},
		{index: 1, name: "Loopback Pseudo-Interface 1", desc: "Software Loopback Interface 1", ifType: 24, up: true,
			ipv4: []net.IPNet{ipnet("127.0.0.1/8")}},
	}
}

func TestPickNetwork(t *testing.T) {
	n, via := pickNetwork(hostNICs())
	want := model.Network{Type: "ethernet", LanIP: "192.168.1.45", TailscaleIP: "100.64.100.16"}
	if n != want || via == nil || via.name != "Ethernet" {
		t.Errorf("pickNetwork = %+v via %v, want %+v", n, via, want)
	}

	// Ethernet unplugged, Wi-Fi up: lower metric wins among real NICs; virtual ones never beat them.
	nics := hostNICs()
	nics[4].up = false
	nics[0].up, nics[0].gateway, nics[0].metric = true, true, 35
	nics[0].ipv4 = []net.IPNet{ipnet("192.168.1.60/24")}
	nics[2].gateway, nics[2].metric = true, 5
	if n, _ := pickNetwork(nics); n.Type != "wifi" || n.LanIP != "192.168.1.60" {
		t.Errorf("wifi case = %+v", n)
	}

	// Hyper-V external switch took over the NIC: the vEthernet is the only way out.
	nics = hostNICs()
	nics[4].up = false
	nics[2].gateway = true
	nics[2].ipv4 = []net.IPNet{ipnet("192.168.1.70/24")}
	if n, _ := pickNetwork(nics); n.Type != "ethernet" || n.LanIP != "192.168.1.70" {
		t.Errorf("vEthernet fallback = %+v", n)
	}

	if n, via := pickNetwork(nil); n.Type != "none" || via != nil {
		t.Errorf("offline = %+v", n)
	}
}

func TestWakeInfos(t *testing.T) {
	got := wakeInfos(hostNICs())
	want := []model.WakeInfo{
		{MAC: "2C:00:00:00:73:38", Broadcast: "192.168.1.255", Iface: "Ethernet"},
		{MAC: "0C:00:00:00:CB:87", Iface: "Wi-Fi"}, // APIPA only → no broadcast
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("wakeInfos =\n%+v\nwant\n%+v", got, want)
	}
	// A disconnected ethernet port is still listed, ahead of Wi-Fi.
	nics := hostNICs()
	nics[4].up, nics[4].ipv4 = false, nil
	if got := wakeInfos(nics); len(got) != 2 || got[0].Iface != "Ethernet" || got[0].Broadcast != "" {
		t.Errorf("unplugged ethernet = %+v", got)
	}
}

func TestRuleMatches(t *testing.T) {
	exe := `C:\Users\you\AppData\Local\Programs\Orbit\Orbit.exe`
	rule := `v2.33|Action=Allow|Active=TRUE|Dir=In|Protocol=6|LPort=47800|RA4=100.64.0.0/255.192.0.0|RA6=fd7a:115c:a1e0::/48|LA4=100.64.0.0/255.192.0.0|LA6=fd7a:115c:a1e0::/48|App=` +
		strings.ToLower(exe) + `|Name=Orbit|`
	if !ruleMatches(rule, exe, 47800) {
		t.Error("identical rule must match")
	}
	for _, bad := range []string{
		strings.Replace(rule, "LPort=47800", "LPort=47801", 1),
		strings.Replace(rule, "Active=TRUE", "Active=FALSE", 1),
		strings.Replace(rule, "|Dir=In|", "|Dir=In|Profile=Private|", 1),
		strings.Replace(rule, "RA4=100.64.0.0/255.192.0.0|", "", 1),
		strings.Replace(rule, "LA4=100.64.0.0/255.192.0.0|", "", 1),
	} {
		if ruleMatches(bad, exe, 47800) {
			t.Errorf("must not match: %s", bad)
		}
	}
	if ruleMatches(rule, "", 0) {
		t.Error("empty exe must not match")
	}
}


func TestRSSIQuality(t *testing.T) {
	for dbm, want := range map[int32]int{-50: 100, -40: 100, -75: 50, -100: 0, -110: 0, 0: 0} {
		if got := rssiQuality(dbm); got != want {
			t.Errorf("rssiQuality(%d) = %d, want %d", dbm, got, want)
		}
	}
}

func TestDoUnsupported(t *testing.T) {
	for _, a := range []string{"wake", "custom:steam", "", "format_c"} {
		if err := Do(a, 0); err != ErrUnsupported {
			t.Errorf("Do(%q) = %v, want ErrUnsupported", a, err)
		}
	}
}

func TestOuterSize(t *testing.T) { // read-only Win32 metrics
	w, h := outerSize(winW, winH, 96)
	if w <= winW || h <= winH || w > winW+60 || h > winH+80 {
		t.Errorf("outerSize(420x720 @96) = %dx%d", w, h)
	}
	w2, h2 := outerSize(winW, winH, 144)
	if w2 < w*14/10 || h2 < h*14/10 {
		t.Errorf("outerSize @144 = %dx%d (96: %dx%d)", w2, h2, w, h)
	}
}

// TestLANRulesState: the home network rules must be private + domain only; an older version's profile=any rules
// (no Profile field) are narrowed, rules for another exe, port or remote address than the local subnet are recreated.
func TestLANRulesState(t *testing.T) {
	exe := `C:\Users\you\AppData\Local\Programs\Orbit\Orbit.exe`
	rule := func(proto, profiles string) string {
		return `v2.33|Action=Allow|Active=TRUE|Dir=In|Protocol=` + proto + profiles +
			`|LPort=17801|RA4=LocalSubnet|RA6=LocalSubnet|App=` + exe + `|Name=Orbit LAN|`
	}
	const pd = "|Profile=Domain|Profile=Private"
	for name, c := range map[string]struct {
		rules []string
		want  lanRulesStatus
	}{
		"none":         {nil, lanRulesRecreate},
		"current":      {[]string{rule("6", pd), rule("17", pd)}, lanRulesOK},
		"old any":      {[]string{rule("6", ""), rule("17", "")}, lanRulesProfile},
		"one any":      {[]string{rule("6", pd), rule("17", "")}, lanRulesProfile},
		"public too":   {[]string{rule("6", pd+"|Profile=Public"), rule("17", pd)}, lanRulesProfile},
		"public only":  {[]string{rule("6", "|Profile=Public"), rule("17", "|Profile=Public")}, lanRulesProfile},
		"tcp only":     {[]string{rule("6", pd)}, lanRulesRecreate},
		"other port":   {[]string{rule("6", pd), strings.Replace(rule("17", pd), "LPort=17801", "LPort=17802", 1)}, lanRulesRecreate},
		"other exe":    {[]string{rule("6", pd), strings.Replace(rule("17", pd), exe, `C:\Temp\Orbit.exe`, 1)}, lanRulesRecreate},
		"another rule": {[]string{rule("6", pd), rule("17", pd), strings.Replace(rule("6", ""), "Name=Orbit LAN", "Name=Other", 1)}, lanRulesOK},
		"disabled any": {[]string{rule("6", pd), strings.Replace(rule("17", ""), "Active=TRUE", "Active=FALSE", 1)}, lanRulesRecreate},
		// remoteip must stay localsubnet (both families), whatever else was edited
		"any remote":    {[]string{rule("6", pd), strings.Replace(rule("17", pd), "|RA4=LocalSubnet|RA6=LocalSubnet", "", 1)}, lanRulesRecreate},
		"ipv4 only":     {[]string{rule("6", pd), strings.Replace(rule("17", pd), "|RA6=LocalSubnet", "", 1)}, lanRulesRecreate},
		"other remote":  {[]string{strings.Replace(rule("6", pd), "RA4=LocalSubnet", "RA4=0.0.0.0-255.255.255.255", 1), rule("17", pd)}, lanRulesRecreate},
		"extra remote":  {[]string{strings.Replace(rule("6", pd), "RA4=LocalSubnet", "RA4=LocalSubnet|RA4=8.8.8.8", 1), rule("17", pd)}, lanRulesRecreate},
		"old any wide":  {[]string{strings.Replace(rule("6", ""), "|RA6=LocalSubnet", "", 1), rule("17", "")}, lanRulesRecreate},
		"case of local": {[]string{strings.Replace(rule("6", pd), "LocalSubnet", "localsubnet", 2), rule("17", pd)}, lanRulesOK},
	} {
		if got := lanRulesState(c.rules, exe, 17801); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// PROTOCOL 47: Windows passes a toast's reply box with every activation of that toast, so only Send goes to
// OnToastReply; Dismiss and a body click stay plain clicks.
func TestToastClickedReplyRouting(t *testing.T) {
	var clicks, replies []string
	oldT, oldR := OnToast, OnToastReply
	t.Cleanup(func() { OnToast, OnToastReply = oldT, oldR })
	OnToast = func(a string) { clicks = append(clicks, a) }
	OnToastReply = func(a, text string) { replies = append(replies, a+"="+text) }
	box := map[string]string{toastReplyInput: "on my way"}
	toastClicked("orbit:notif:dismiss:f1", box)
	toastClicked("orbit:notifs", box)
	toastClicked("orbit:notif:reply:f1:0", box)
	toastClicked("orbit:notif:reply:f1:0", nil) // Send without a box: nothing
	toastClicked("orbit:notifs", nil)
	if strings.Join(clicks, ",") != "orbit:notif:dismiss:f1,orbit:notifs,orbit:notifs" ||
		strings.Join(replies, ",") != "orbit:notif:reply:f1:0=on my way" {
		t.Fatalf("clicks %v, replies %v", clicks, replies)
	}
}
