# Orbit features on macOS

✅ works on Mac · ⚠️ works with a limit · ❌ won't work on Mac (reason). Everything is untested on a real Mac until
the docs/MAC.md checklist has been run. Phone-only features (Android app, widgets, tiles, phone ↔ phone link, tags)
don't depend on the computer and work the same with a Mac.

## Devices & status
- ✅ One list of all devices (computers, phones, tablets, Bluetooth devices), online/offline, last seen, "4 of 6 online"
- ✅ Home groups Charging / Online / Offline, skeletons, empty state, compact popover layout, keyboard ↑/↓
- ✅ Mac battery ("Charging · 64%", "Full", charge-limit "Unplug — 80%"); "AC" on desktops
- ⚠️ Network line: Wi-Fi name is blank on macOS 14.4+ (Apple hides it); type, IP, latency work
- ⚠️ Bluetooth devices paired to the Mac: name, kind, connected, last used — no battery (no public API)
- ✅ Computers find each other over Tailscale, "Other on tailnet", add by address, rename/hide, edit this Mac's name/type
- ✅ Pending timers on cards, learned/pinned actions, key-mismatch notes

## Power & machine control
- ⚠️ Shut down / Restart: macOS asks apps to quit (not forced: an app with unsaved work can stop it); asks once for Automation → System Events
- ✅ Sleep, Screen off, Keep awake, Cancel timer, sleep/shutdown timers
- ⚠️ Lock: exact after you allow Accessibility once; until then it turns the display off (locks only if your Mac asks for the password immediately)
- ⚠️ Sign out: macOS shows its own "quit apps" flow
- ❌ Hibernate (no app-level hibernate on macOS)
- ❌ Power saver (Low Power Mode needs admin rights)
- ✅ Custom commands, Wake-on-LAN sending, wake routing, learned MACs
- ⚠️ Waking a Mac by Wake-on-LAN: only with "Wake for network access" on, reliable mainly on Ethernet/desktops
- ✅ Menu bar Lock / Sleep, "Lock all PCs"
- ⚠️ Walk-away lock: phones rarely stay Bluetooth-connected to a Mac (no Orbit Bluetooth link on Mac), so it can misfire — leave off until tested
- ✅ Charge-limit reminder

## Media, volume & audio
- ✅ Volume up/down/set, mute, "Mute this PC" toggle
- ⚠️ Play/pause/next/previous/seek and Now playing of the Mac: Music and Spotify only (no public API for browsers, YouTube, other apps); album art for Music only; asks once per app
- ⚠️ Pause media on an incoming call / media sync: Music and Spotify only
- ⚠️ Audio devices: choose the Mac's output device ✅; microphones ❌
- ✅ Island: lives in the notch (an invisible pill at the top centre on a display without one) on every display, opens when the pointer rests there or on a new song, auto-hide, swipe up to tuck away, settings inside it, opening style, snooze; play/pause flips on the click; Music and Spotify changes show at once; calls show in the card and fold beside the notch. No bar and no dragging on the Mac
- ✅ Controlling other devices' media from the Mac

## Find, ring & location
- ✅ Ring the Mac (looping sound + notification with Stop)
- ✅ Find my phone from the menu bar, ⌃⌥O, palette
- ❌ Ring headphones/speakers connected to the Mac (not built; Windows-only audio routing)
- ✅ Laptop location (asks once for Location)
- ⚠️ "Last seen" location of an accessory that disconnected from the Mac: works only if location is on

## Notifications
- ✅ Phone notifications as Mac notifications + dashboard notification centre (groups, unread, copy code, dismiss → dismissed on phone)
- ⚠️ Reply to phone notifications and press their buttons: in the dashboard's notification centre only; the Mac notification has no reply box (a click opens the notification centre)
- ⚠️ Do Not Disturb sync: the Mac can't read or switch Focus (no public API) — it only silences Orbit's own notifications when your other devices go quiet, and never reports its own Focus

## Clipboard, links & files
- ✅ Two-way clipboard sync (skips password-manager clips), "Send clipboard to phones"
- ✅ Images in clipboard sync (PROTOCOL 41): `public.png`, or `public.tiff` converted to PNG; received images go on
  the pasteboard as `public.png` and into the clipboard history with a thumbnail (unverified on a Mac: built from the
  same pasteboard calls as the screenshot Copy)
- ✅ Send files (drag onto a card, file picker), received files in ~/Downloads/Orbit with quarantine, links never auto-open

## SMS & calls
- ✅ Read and reply to SMS, contacts, dial from the palette, tel: links (the island asks before dialling)
- ✅ Incoming calls: in the island's card, on every display while ringing, with Answer on phone / Decline / Hang up (the call stays on the phone, as on Windows)

## Screen view & control (Labs)
- ⚠️ See / control the Mac from a phone or PC: asks for Screen Recording and Accessibility; uses an API Apple retired in the macOS 15 SDK (may show a recurring macOS alert; future macOS may break it)
- ✅ Use the Mac to view/control another computer (window grows to ~85 %), consent dialog, "Screen shared · Stop" banner, control switch
- ⚠️ Remote (phone as trackpad/keyboard for the Mac): needs Accessibility
- ❌ Remote mic (virtual cable) in either direction

## Day-to-day UX
- ✅ Quick row, scenes (incl. Goodnight), command palette (⌘K), Undo, hold-to-confirm, inline feedback, shortcuts, onboarding, light/dark, reduced motion

## The app itself
- ✅ "Move to Applications" install, Open at Login, single instance, reopening shows the window
- ✅ Menu bar item (click = popover, right-click = menu), dashboard window, ⌘C/⌘V/⌘W/⌘Q, ⌃⌥O global shortcut
- ⚠️ Dock menu (Jump List) and unread badge: only while the window is open (Orbit is menu-bar-only otherwise)
- ❌ Taskbar media buttons (no Mac equivalent)
- ✅ App lock: PIN or Touch ID / password
- ✅ Actionable notifications, consent prompts, settings, CLI (`Orbit.app/Contents/MacOS/Orbit status|devices|uninstall …`)
- ✅ One universal app (Apple silicon + Intel), macOS 14+
- ⚠️ Uninstall: `Orbit uninstall` is clean; dragging to the Trash leaves the Login Item entry (harmless)
- ✅ Updating: open the new DMG; Orbit offers Update in one click (no platform updates itself since 4.7)

## Connections & security
- ✅ Tailscale (use the standalone Tailscale app; the App Store version's CLI is untested)
- ✅ Home network (macOS may ask to allow incoming connections). A trusted network is recognised by its router's MAC and address range (`netstat -rn`, `arp -an`), not by `en0`; trusted before 4.9 → trust it once more in Settings → Connections. ⚠️ Not yet run on a real Mac (parsers tested with recorded output)
- ❌ Bluetooth link to the phone (RFCOMM fallback) — not built for Mac yet
- ✅ Tailscale-only access + whois, per-device pairing/codes/QR, Allow/Ask/Deny, consent dialog, rate limits
- ✅ Secrets encrypted with a Keychain key, same-user check for the dashboard, per-user control socket, locked-down web view, quarantine on received files
