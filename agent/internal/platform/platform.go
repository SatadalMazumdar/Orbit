// SPDX-License-Identifier: GPL-3.0-or-later

// Package platform is everything OS specific. Windows is the product (platform_windows*.go).
// platform_stub.go (!windows) only exists so the core can be built, unit-tested and demoed in WSL/Linux.
//
// Every function below is implemented in BOTH files with exactly these signatures:
//
//	Hostname() string
//	ConfigDir() string                 // %APPDATA%\Orbit           (created if missing)
//	DataDir() string                   // %LOCALAPPDATA%\Orbit      (logs, WebView2 user data; created if missing)
//	InstallDir() string                // %LOCALAPPDATA%\Programs\Orbit
//	InstalledExe() string              // InstallDir()\Orbit.exe
//	IsInstalled() bool                 // InstalledExe() exists
//	TailscaleCLI(override string) string // override if it exists, else <Program Files known folder>\Tailscale\tailscale.exe, else ""
//
//	Battery() *model.Battery           // nil when there is no battery
//	Network() model.Network            // Type/SSID/Signal/LanIP/TailscaleIP, best effort; must be cheap (cache inside)
//	WakeInfos() []model.WakeInfo       // physical NICs (ethernet first) with MAC + directed broadcast
//	Accessories(ctx context.Context) []model.Accessory // Bluetooth devices with battery; caller caches
//	Uptime() time.Duration
//	HibernateAvailable() bool
//
//	Location(ctx context.Context) (*model.Location, error) // one Windows location fix; nil, nil when off/denied
//
//	Do(action string, delaySec int) error        // built-in actions (model.Act*), not wake/custom; ErrUnsupported if n/a
//	                                             // (ring loops a sound for 30 s with a toast, ring_stop ends it)
//	RunDetached(path string, args []string) error // start a program in its own process group; console programs
//	                                             // get a visible console, scripts/documents/URIs go to the shell
//	HiddenCommand(name string, args ...string) *exec.Cmd // captured-output helper for system tools (shutdown.exe,
//	                                             // tailscale.exe) that never flashes a console; refuses script
//	                                             // interpreters (cmd, PowerShell, wscript, mshta, …)
//
//	Autostart() bool
//	SetAutostart(enabled bool) error   // HKCU\...\Run "Orbit" = "\"<InstalledExe>\" --background"
//	Install(opt InstallOptions) error  // see InstallOptions
//	Uninstall(purge bool) error        // undo Install; purge also deletes ConfigDir and DataDir
//	SingleInstance() (release func(), alreadyRunning bool) // named mutex "Local\OrbitAgent"
//	AttachConsole()                    // attach to the parent console so CLI subcommands can print (GUI-subsystem exe)
//	Confirm(title, text string) bool   // native Yes/No message box
//	Alert(title, text string)          // native OK message box
//	OpenWindow(url string)             // show the dashboard window (WebView2); focuses it if already open;
//	                                   // non-blocking; falls back to Edge --app, then the default browser
//	CloseWindow()                      // close the window if open (app keeps running in the tray)
//	OpenBrowser(url string) error
//	OpenPath(path string) error        // open a file or folder with the shell
//
//	SetupNotifications(iconPNG []byte) // register the toast AppUserModelID "Orbit" (HKCU) with this icon
//	Notify(n Note)                     // show a toast; never blocks, never fails loudly (logged)
//	NotifyAndWait(n Note, max time.Duration) // Notify, then wait (up to max) until Windows has it: short-lived
//	                                   // processes such as the update installer
//	ClipboardText() (string, error)    // CF_UNICODETEXT
//	SetClipboardText(text string) error
//	DownloadsDir() string              // %USERPROFILE%\Downloads\Orbit (created if missing)
//
//	SetKeepAwake(on bool) error        // SetThreadExecutionState on a dedicated thread (PROTOCOL 16)
//	PairedBluetooth(ctx context.Context) ([]BTDevice, error) // paired BT devices + connected
//
// Security v2 (PROTOCOL 19):
//
//	HardenDLLSearch()                  // SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32); call first thing in main
//	Consent(peerName, perm, detail string) (allow, always bool) // topmost Allow/Deny dialog, 30 s → Deny;
//	                                   // installed as auth.Consent by this package's init on Windows
//	MarkDownloaded(path string) error  // Zone.Identifier ADS with ZoneId=3 (Mark of the Web)
//	FreeSpace(dir string) (uint64, error) // bytes available to this user on dir's volume
//	ShowShareBanner(text string, onStop func()) // topmost "Screen shared with …  Stop" banner (replaces text)
//	HideShareBanner()
//
// Quick access (Windows app):
//
//	ShowCalls(calls []PopupCall, act func(phoneID, action string) error) bool // native call popup; true = it shows them
//	OpenFlyout(launch func() string)   // the dashboard as a tray flyout (hides when it loses the focus)
package platform

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Note is a desktop notification (a Windows toast).
type Note struct {
	// Device is the authenticated name of the device the note is about (PROTOCOL 19.6); when set, the toast
	// title is always "<Device>: <Title>", so a remote device can't make a toast look like a local one.
	Device string
	Title  string
	Text   string
	URL    string // clicking opens this http(s) URL in the browser
	Path   string // clicking opens this file or folder (best effort)
	Silent bool   // no sound
	Ring   bool   // ring toast: stays longer and has a "Stop" button that ends the ringing
	Long   bool   // stays ~25 s (incoming call)
	// Security: a security warning (blocked attempts, a new pairing, screen sharing) — shown even while Orbit keeps
	// its toasts quiet for another device's Do Not Disturb or a focus session.
	Security bool
	// Args: clicking the toast body calls OnToast(Args) ("orbit:…" only). Buttons call OnToast with theirs.
	Args    string
	Buttons []NoteButton
	// Reply: a text box with a Send button (Windows toasts; other systems leave it out and a click opens the
	// dashboard). Send calls OnToastReply(Reply.Args, the typed text).
	Reply *NoteReply
}

// NoteReply is a toast's text box and its Send button; Args must start with ToastReplyPrefix.
type NoteReply struct {
	Placeholder string
	Label       string
	Args        string
}

// NoteButton is a toast button; Args must start with "orbit:".
type NoteButton struct {
	Label string
	Args  string
}

// ToastPrefix marks activation arguments that are routed to OnToast.
const ToastPrefix = "orbit:"

// ToastReplyPrefix marks a reply box's Send (NoteReply.Args): only those activations go to OnToastReply.
const ToastReplyPrefix = ToastPrefix + "notif:reply:"

// OnToast receives "orbit:…" toast activations (set once at start-up, before any toast is shown).
var OnToast func(args string)

// OnToastReply receives a toast's Send with the text typed into its reply box (NoteReply; set once at start-up).
var OnToastReply func(args, text string)

// PopupCall is one call in the native call popup (ShowCalls). Only ringing incoming calls show: Answer on phone,
// Decline, or hide it (calls always keep their audio on the phone).
type PopupCall struct {
	PhoneID string
	Phone   string // the phone's name
	Caller  string // contact name, else the number
	Ringing bool   // incoming and ringing
}

// Call popup actions (ShowCalls' act).
const (
	CallAnswerPhone = "answer_phone"
	CallDecline     = "decline"
	CallHangup      = "hangup"
)

// BTDevice is a Bluetooth device paired with this PC (walk-away lock, PROTOCOL 16).
type BTDevice struct {
	ID        string `json:"id"` // bt:<12 hex>
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

// BTRadio is this PC's Bluetooth radio: Present (an adapter exists), On (switched on in Windows), Addr
// ("AA:BB:CC:DD:EE:FF", "" when unknown) and Err (why the on/off state couldn't be read; then Present and On
// are Addr != "", a guess the server replaces with its last answer).
type BTRadio struct {
	Present bool   `json:"present"`
	On      bool   `json:"on"`
	Addr    string `json:"addr,omitempty"`
	Err     string `json:"error,omitempty"`
}

// ErrUnsupported is returned by Do for actions this machine cannot perform.
var ErrUnsupported = errors.New("not supported on this machine")

// InstallOptions controls Install. Install must:
//  1. copy the running executable to InstalledExe() (overwrite; if the old one is running, ask it to quit first
//     via QuitRunning and retry for 5 s),
//  2. create a Start Menu shortcut "Orbit" (%APPDATA%\Microsoft\Windows\Start Menu\Programs\Orbit.lnk) with the
//     AppUserModelID AppID and ShortcutDescription (shell.go),
//  3. register a per-user uninstall entry HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\Orbit
//     (DisplayName "Orbit", DisplayVersion, Publisher "Orbit", DisplayIcon, InstallLocation, EstimatedSize,
//     NoModify=1, NoRepair=1, UninstallString "\"<exe>\" uninstall", QuietUninstallString "\"<exe>\" uninstall --quiet"),
//  4. write the HKCU Run value "Orbit" when opt.Autostart (else remove it) — unless opt.KeepAutostart; Task
//     Manager's "Startup apps" switch (StartupApproved) is never touched, so a user who disabled Orbit there
//     keeps it disabled across reinstalls and updates,
//  5. if opt.Firewall: add inbound allow rule "Orbit" for program=<exe>, TCP localport=opt.Port,
//     remoteip=100.64.0.0/10,fd7a:115c:a1e0::/48, profile=any — via ONE elevated (UAC "runas") netsh call;
//     a declined UAC prompt is not an error (log it),
//  6. if opt.TelHandler: offer Orbit for tel: links in Settings → Default apps (registration only; Windows asks
//     the user before it becomes the default).
//
// The previous installed exe is kept as InstallDir()\Orbit.previous.exe (rollback: run it and accept "Update").
// Everything Install writes is listed in docs/TRANSPARENCY.md and removed again by Uninstall.
type InstallOptions struct {
	Version   string
	Port      int
	Autostart bool
	// KeepAutostart leaves the Run value as it is (self-update: the user's choice stays exactly as it was).
	KeepAutostart bool
	Firewall      bool
	TelHandler    bool
	// QuitRunning asks an already running installed instance to exit (core sets this; may be nil).
	QuitRunning func()
}

// CleanDisplay makes remote-supplied text safe to show in native UI: control and Unicode format characters
// (bidi overrides, zero-width joiners, …) are dropped, whitespace runs collapse, and the result is cut to max runes.
func CleanDisplay(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Bidi_Control, r),
			r == '\u2028', r == '\u2029', r == utf8.RuneError:
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if max > 0 && utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max-1]) + "…"
	}
	return s
}
