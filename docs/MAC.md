# Orbit on macOS

The Mac app is the same Go agent as `Orbit.exe`: the same API, dashboard, pairing and protocol. It is
cross-built on Linux/WSL with `CGO_ENABLED=0`; the native parts call AppKit, WebKit and the other system frameworks
through `agent/internal/cocoa`, a small pure-Go Objective-C bridge built on purego. macOS 14 Sonoma or newer,
Apple silicon and Intel (one universal binary).

## Build

```sh
VERSION=3.2.0 ./build.sh          # everything, or only the Mac part:
VERSION=3.2.0 agent/mac/build.sh /tmp/out   # → Orbit-mac.zip (Orbit.app) and Orbit.dmg
```

These are **unsigned** (Go's ad-hoc signature only). On your Mac, sign and notarize them with your Developer ID:

```sh
xcrun notarytool store-credentials orbit-notary   # once: Apple ID + app-specific password + team
ORBIT_NOTARY_PROFILE=orbit-notary agent/mac/sign.sh dist/Orbit-mac.zip
```

`sign.sh` signs Orbit.app with the hardened runtime (`agent/mac/Orbit.entitlements`: Apple Events only), notarizes
and staples it, then builds, signs, notarizes and staples a compressed `Orbit.dmg`. Ship those two files.
To try an unsigned build anyway, right-click Orbit.app → Open (macOS 15: *System Settings → Privacy & Security →
Open Anyway*).

## First run

Opening Orbit from the DMG or Downloads asks once: **Move to Applications** copies it to `/Applications` (or
`~/Applications`) and turns on *Open at Login*. Orbit then lives in the menu bar:

- click the menu bar icon: the dashboard as a popover; right-click or Control-click: the menu;
- *Open Orbit* (or opening the app again from Finder/Spotlight): the window. While the window is open Orbit has a
  Dock icon (right-click it for devices and tasks) and the normal app menus (⌘C/⌘V, ⌘W, ⌘Q);
- ⌃⌥O toggles the popover from anywhere.

Orbit doesn't update itself. To update, open the new DMG the same way: Orbit offers to replace the installed app
in one click.

macOS asks for each permission the first time a feature needs it — never up front:

| Prompt | When | What breaks without it |
|---|---|---|
| Notifications | first start | No notifications (phone notifications, rings, calls) |
| Bluetooth | listing accessories | Accessories don't show |
| Automation → System Events | first shutdown / restart / log out from another device | Those three actions |
| Automation → Music, Spotify | first media read or control while that app runs | Media info and controls for it |
| Accessibility | first Lock (and Labs screen control) | Lock falls back to display sleep; remote control |
| Screen Recording | first Labs screen view | Screen view |
| Location | first location request (laptops, config `location`) | Location in Find |
| Keychain | first pairing secret | (asks only for ad-hoc builds after an update) |
| Touch ID | app lock set to "Touch ID" | PIN is used instead |

Permissions granted to an ad-hoc signed build are tied to that exact binary: after an update macOS may ask again.
A Developer ID signed build keeps them.

## What the Mac can't do (and why)

- **Reading or switching Focus / Do Not Disturb.** No public API. When your other devices go quiet, Orbit only
  silences its own notifications here (like Windows, which can read but not switch it).
- **Bluetooth accessory battery and ringing a headset.** No public API for battery levels of other accessories.
- **The Bluetooth fallback link** (RFCOMM) between the Mac and a phone: not yet; Tailscale and the home network work.
- **Hibernate, power saver.** Not macOS concepts an app can switch without admin rights.

## Testing checklist (nobody has run it on a real Mac yet)

1. Open the DMG, drag or *Move to Applications*, launch: menu bar icon appears, window opens, title bar matches
   the dashboard in light and dark mode, window size/position survive a restart.
2. Popover: click the icon (opens), click again or press Escape (closes), click outside (closes), ⌃⌥O.
3. Menu: every item; *Open at Login* tick follows System Settings → Login Items.
4. Pair a phone; from the phone: lock (Accessibility prompt), sleep, volume, mute, media with Music/Spotify open,
   ring (notification with Stop), shutdown with a delay then Cancel.
5. Notifications: a phone notification, a ringing call (Answer on phone / Decline buttons), click → opens Orbit.
6. Send a file from the phone (lands in ~/Downloads/Orbit, quarantined); send files from the dashboard (file picker).
7. Clipboard sync both ways; app lock with Touch ID; a tel: link in Safari (asks before dialling).
8. Media island and calls: the notch and the invisible pill on each display, opening, controls, a ringing call on
   every display; Labs screen view/control from a phone.
9. Log out of macOS while Orbit runs: logout must not be blocked.

Logs: `~/Library/Application Support/Orbit/data/` (`orbit.log`, and `crash.log` if the Go runtime crashed).
Run from Terminal for live output: `/Applications/Orbit.app/Contents/MacOS/Orbit --portable` (logs go to the file;
`--headless` runs the server only, logging to the terminal).
