# What Orbit does (version 4.7)

Orbit is a remote for your own devices. A desktop agent runs on each PC (Windows, macOS, Linux) and serves a
dashboard and an HTTP API on TCP port 17800; the Android app (and the experimental iPhone app) pairs with each PC.
Devices talk directly over Tailscale or, optionally, the home network. There is no Orbit server.

Tags: **PC** = desktop agent and dashboard · **Phone** = Android app · **All** = every client. Platform limits are
listed per platform below; the details for macOS are in [MAC-FEATURES.md](MAC-FEATURES.md).

## Platforms

| Platform | Status | Notes |
|---|---|---|
| Windows 10/11 (x64, ARM64) | Supported | `Orbit.exe` from GitHub (updated by hand) or the Microsoft Store package ([WINDOWS-STORE.md](WINDOWS-STORE.md)) |
| Android 8+ | Supported | GitHub APK (updated by hand) or Google Play build (Play updates it) |
| Ubuntu 22.04 / 24.04 (amd64, arm64) | Supported | `.deb` or AppImage; see [LINUX.md](LINUX.md) and the [Linux feature matrix](#linux-feature-matrix) |
| macOS 14+ | Limited | Untested on real hardware; no walk-away lock, no Bluetooth link, several features missing ([MAC.md](MAC.md), [MAC-FEATURES.md](MAC-FEATURES.md)) |
| iPhone (iOS 17+) | Experimental | Works only while open: device list, battery, lock / sleep / media / power / wake / ring. Not in the App Store |

Wear OS was dropped; a watch paired over Bluetooth is listed like any other accessory.

## Devices and status

- One list of every device: PCs, laptops, phones, tablets, servers, and every Bluetooth accessory paired with a
  phone or a PC (earbuds, headphones, speakers, mice, keyboards, controllers, watches, tags), each under its host,
  with kind, battery and "last connected" time [All]
- Online / offline, last seen, "4 of 6 online · 2 charging"; Home groups Charging, Online, Offline [All]
- Battery with level colours, "Charging · 64 %", "Full", charge-limit hint "Unplug — 80 %" on laptops, last known
  level while offline [All]
- Network line: Wi-Fi name and signal, Ethernet, Cellular, Tailscale or home network, latency from the viewer [All]
- PCs find each other with `tailscale status`; Tailscale devices without Orbit show in "Other on tailnet" [PC]
- Add any machine by address (online if it answers on 17800/445/3389/22/80), rename, hide, set a wake MAC [PC/Phone]
- Each card shows its most-used actions (learned) and lets you pin your own; pending timers on the card [PC/Phone]

## Power and machine control

- Shut down, restart, sign out (optional 0–3600 s delay, Cancel), sleep, hibernate (where available), lock,
  screen off [All]
- Undo instead of "Are you sure?": shutdown and restart wait with Undo; sign out and hibernate need press-and-hold [All]
- Keep awake on / off [All]
- Power saver on / off: switches the power plan and restores your exact previous settings [PC]
- Custom commands, defined only in the PC's local `config.json`, never sent over the network; they run visibly [PC]
- Wake-on-LAN: sent by a device on the same LAN (your phone on home Wi-Fi, or any other PC running Orbit); PC MACs
  are learned automatically [All]
- "Lock all PCs"; tray Lock and Sleep [PC/Phone]
- Walk-away lock: locks the PC when your phone (or another Bluetooth device you pick) has been gone for a set time [PC]
- Scenes: named lists of actions with per-step delays ("Goodnight"), synced across PCs, run from anywhere [All]
- Smart triggers: a phone leaving or arriving home, sitting down at the PC, a battery level, an accessory
  connecting or a time of day runs actions [PC]

## Media, volume and audio

- Play / pause, next, previous, volume, mute on any PC; now playing with art, progress and seek [All]
- A PC's media is read from the system (Windows media controls; MPRIS on Linux; Music and Spotify on macOS) [PC]
- The phone's own media (with notification access) shown and controllable from your PCs [Phone]
- Pick a PC's playback device; on Windows the audio devices sheet also sets the default microphone [PC]
- Pause media on every PC during a call (optional) [Phone]
- Ring headphones or speakers connected to a PC (a find tone on that device only) [PC, Windows]

### Phone ↔ PC media links (Windows PCs)

Each link runs only while you use it, with a notification and Stop on the phone.

- **Use as PC microphone**: the phone's microphone plays into a virtual audio cable on the PC, so PC apps can use it
  as a mic. Needs [VB-CABLE](https://vb-audio.com/Cable/), a separate driver you install yourself; Orbit never
  bundles it [Phone → PC]
- **Play on this phone**: the PC's sound plays on the phone and its earphones [PC → Phone]
- **Play on <PC> speakers**: what the phone plays comes out of the PC (Android's screen-capture consent, audio only)
  [Phone → PC]
- **Camera**: the phone's camera in the PC dashboard, after you allow it on the phone [Phone → PC]
- **Remote mic** while controlling another PC: this PC's microphone plays into VB-CABLE on the controlled PC [PC]

## Find, ring, location and left-behind

- Ring any PC (looping alarm, Stop) or phone (full volume and vibration; Stop) [All]
- "Find my phone" from the tray, the Quick row, search or the phone widget [PC]
- Ring Bluetooth earbuds while they are the phone's audio output [Phone]
- Bluetooth tags picked in Android's companion-device dialog: ring, battery, last seen [Phone]
- Last-seen place of an accessory when it disconnected; phones share their last position with your PCs [Phone/PC]
- Left-behind alerts: you moved away within a short time of an accessory disconnecting; shown on every device, and
  "It's with me" on one clears them everywhere [All]
- Leaving: "I'm leaving in 30" (or a calendar event) shows what is still to do, such as devices that need charging [PC]

## Notifications

- Phone notifications on your PCs: a notification centre (grouped by app and device, unread, filters) and toasts
  for important ones (calls, messages, alarms, codes, apps you pick) [PC]
- Quiet hours and Pause for those toasts: nothing pops up, codes and calls still do, everything stays in the
  notification centre [PC]
- Notifications from other devices: Pop up or In Orbit only. In Orbit only, another device's notifications (a
  phone's apps, AI agents' notifications and PC jobs) stay in Orbit's list (the PC's notification centre, the phone's Settings →
  Modules → Notifications in Orbit) and off the island; texts, calls, one-time codes, Orbit's own alerts (agents,
  leave prep, left-behind, Find) and the apps you allow still pop up. Allow an app from the list or Settings [PC/Phone]
- Copy text or a one-time code; dismiss on the PC dismisses it on the phone [PC]
- Reply to a message notification (WhatsApp, Telegram, Signal, Messages…) and press its buttons (Mark as read,
  Archive…) from the notification centre, or reply right in the Windows toast; the phone does it. Never for banking
  or security apps or a notification with a hidden code; the phone's *Replies from PCs* switches it off [PC/Phone]
- Excluded apps, ongoing and system notifications are never sent; one-time codes are hidden unless you allow them
  [Phone]
- Do Not Disturb sync between your devices (where the OS allows it) and a shared Focus switch that pauses media and
  lets only allowed apps and calls through [All]
- Timers and Pomodoro shared across your devices [All]

## Clipboard, links, files and screenshots

- Clipboard sync both ways (text); clips an app marks sensitive (password managers) are flagged and kept out of
  history and previews [PC/Phone]
- Images in clipboard sync: a copied image (no text) goes to your PCs and phones as PNG (≤ 8 MB, bigger ones scaled
  down); phones take automatic images only off metered networks; Settings → Clipboard → *Images* [PC/Phone]
- Send a copied image from the phone with the Send clipboard tile or button; the share sheet's *Copy to clipboards*
  puts a shared picture on every device's clipboard [Phone]
- On Android 10+, background apps can't read the clipboard: Orbit sends automatically while it is open, or with the
  Send clipboard tile, notification button, app shortcut or Quick button [Phone]
- Clipboard history on the PC, images included (thumbnails; the last 10) [PC]
- Share sheet → Orbit: text, links and files to one device or all [Phone]
- Drag files or folders onto a device card, pick them with File / Folder, or "Send to" in Explorer (Windows) [PC]
- Files up to 8 GB; a dropped connection, a switch between Tailscale and the home network or a restart of Orbit
  goes on from where it stopped (within 24 h), and each file is checked with its SHA-256 [PC/Phone]
- Folders arrive as the same folder tree in `Downloads/Orbit/<folder>` [PC/Phone receives, PC sends]
- Sending to a device that is offline waits ("Waiting for <device>", Cancel) and goes when it is back while this PC
  runs, also after a restart; files are sent from where they are, not copied [PC]
- Transfers card on Home: what is being sent, received, waiting or fetched, with progress and Cancel; the phone shows
  progress with Cancel, and Retry when a transfer gave up [PC/Phone]
- Received files go to `Downloads/Orbit`; files over 25 MB wait for Save on the phone; received files are marked as
  downloaded from the internet (Windows, macOS) [PC/Phone]
- Links never open by themselves: the notification offers Open [PC/Phone]
- While viewing another Windows PC, files and images copied on one paste on the other [PC, Windows]
- Screenshots: a phone's new screenshots go to a PC (opt-in); a PC's screenshots reach the phone [PC/Phone]
- **Your phone's photos on the PC**: a Photos view per paired Android phone in the dashboard — photos and videos by
  day (All / Camera / Screenshots / Videos), full size, save the original to `Downloads/Orbit`, drag one out, delete
  (Android asks on the phone; it goes to the phone's trash). Off until the phone's *Share photos with* lists the PC;
  only someone at that PC can browse [PC ← Phone] (PROTOCOL 45)

## SMS and calls

The call itself always stays on the phone. Answering on the PC answers on the phone.

- Read SMS threads, reply and start new ones from the PC dashboard; incoming SMS toast [PC]
- Incoming call popup or island card with the caller's name: Answer (on the phone), Decline, Hang up [PC]
- Contacts and recents on the PC; dial from search ("call mom") or a `tel:` link [PC]
- Remote dial or SMS asks on the phone unless you started it at the PC itself [Phone]
- Off by default: Settings → Calls & SMS on the phone, after a disclosure screen [Phone]

## Screen view and control (Labs)

Turned on in Settings → Labs. Each session asks on the viewed PC (Allow / Deny, optional "Always allow") and a
banner shows while shared. Never over Bluetooth.

- View and control another PC from a PC: window, full screen, monitor picker, quality, view only, keyboard
  pass-through, paste this PC's clipboard there [PC]
- Control a PC from the phone over Tailscale or the home network: trackpad and touch modes, keyboard with sticky
  modifiers, paste, video off (touchpad only). Home or "Open Orbit" keeps it in a small window with an End button;
  out of sight (another app, phone locked) it ends by itself after 20 seconds [Phone → PC]
- A phone's screen on a PC over your own adb (Wireless debugging), from the local dashboard only [PC]
- There is no phone-to-phone control, and the phone's own screen is never shared with another phone.

## Island (Windows and macOS)

A small always-on-top strip (Windows) or the notch area (macOS) that opens for:

- now playing on any device, with controls and "Play on …" hand-off;
- calls: ringing, on the phone, ended (Answer on phone, Decline, Hang up);
- timers and Pomodoro, one-time codes, meetings ("wake me before meetings"), leaving, agent questions and cards.

Cards never get stuck: sticky ones tuck away after 20 seconds, and cards that came during a full-screen app wait for
it to close. While a timer, Pomodoro or focus runs, a small timer pill shows the time left (Settings → Island).

The battery ring has an arc per device (phones, this PC, earbuds; amber when low, red when very low, green while
charging). On Windows it lives in the taskbar by default: Orbit's tray icon (and the dashboard's taskbar button while
it is open) is the ring, and the tooltip names the levels. By default the Windows island keeps nothing on screen —
no tucked-away bar, no pop-up on new songs — and comes out for agents' questions, calls, timers, meetings and
deliveries. Settings → Island: Battery ring (In the taskbar / On the island / Off), *Show the bar while tucked away*,
*Pop up on new songs*; the island has three looks (Minimal, Compact, Classic).

## Orbit Notes

A Markdown vault in a plain folder (`Documents/Orbit Vault`, Obsidian-compatible) synced between your paired PCs,
with search, tags, `[[links]]` and backlinks, an editor, shared files, and Notion-style databases. Import a folder
or a Notion / Obsidian export. Optional: keep the vault in Google Drive for desktop. Phones keep an offline copy.
Details: [NOTES.md](NOTES.md).

## AI agents

- `orbit mcp`: an MCP server for Claude Code, Codex and other local agents. Tools: `notify`, `island`, `alert`,
  `ask`, `get_answer`, `report`, `call_me`, `presence`, `calibrate_presence`, `reach_me`, and the Notes tools
  (`notes_*`, `db_*`, `files_put`, `files_get`). The first use asks you to Allow "Orbit MCP" once; Settings → Notes →
  For AI agents shows it connected, with Revoke ([PROTOCOL.md](PROTOCOL.md) 40) [PC]
- Orbit and Forge are separate apps. With Forge installed, agents ask their questions through Forge's `ask` and
  Orbit's `ask` is not offered; "Questions from AI agents: Always Orbit" keeps them in Orbit [PC]
- Agent calls (`call_me`) are priority calls: they ring through Silent and Do Not Disturb, at most a few an hour;
  "Calls break through" off makes them normal calls [All]
- `orbit hook`: Claude Code hooks without MCP. A short status when Claude finishes or needs you (island at the PC,
  phone when away), and tool permission prompts as Allow / Deny / Terminal on the island or a question on your phone;
  no answer in time = Claude asks in its terminal (Orbit never allows by itself). `orbit hook install claude
  [--write]` adds the hooks to `~/.claude/settings.json` (backup first, other hooks kept); `orbit hook install codex
  --notify` prints Codex's older `notify` line [PC]
- More agents through their own hooks: `orbit hook install codex|gemini|cursor|copilot|opencode [--write]` (and
  `uninstall`). Codex: permission prompts answered from the island or phone like Claude Code's (its
  `PermissionRequest` hook). Gemini CLI, Cursor, GitHub Copilot CLI, opencode 1.x (a small plugin): status only
  (started, needs you, finished, steps); you approve in the agent ([PROTOCOL 42.5](PROTOCOL.md)) [PC]
- Agents on other machines: `orbit agent-pair <pc> <code>` on a server, VM, laptop or Raspberry Pi of your tailnet
  (no Orbit app there), then `orbit mcp --remote <pc>` / `orbit hook --remote <pc>`. Agent-only token, pinned to that
  machine; per machine: may ring my phone, Orbit Notes; last used, remove (Settings → Notes → For AI agents)
  ([PROTOCOL 46](PROTOCOL.md)) [PC]
- Running now: the agent sessions Orbit hears from (hooks and MCP), with working / needs you / done, at the top of
  the Agent inbox; each hook session's last 20 steps (your prompts, the tools that ran: one line each, never file
  contents or output) as a timeline, in memory only, also on `GET /api/agent/sessions` [PC]
- Agent inbox: questions you answer from any device, reports, alerts, and "call me" (phones ring) [All]
- Questions, alerts and calls show on the island and as a notification, never as a window over your work (unless
  you turn on "Open alerts and calls over everything"); Open brings up the page [PC]
- Short, readable titles: a long question is cut to its first sentence and the rest goes into the details, so the
  island card and the phone's call screen never overflow [All]
- Quiet hours (set them to your sleep schedule), Pause and muted agents: agents' messages wait in the inbox and
  nothing shows or rings, on any device; one card tells you how many came in when the quiet time ends [PC]
- Gaming mode: by hand for a few hours, or by itself during full-screen games (Windows). Agents stay quiet and only
  a call rings your phone; "Priority calls get through quiet time" off = nothing rings [PC]
- Presence: whether you are at the PC, from input and your phone's Wi-Fi and Bluetooth reach [PC]
- iPhone push (Labs, preview, off by default): questions while you're away and calls go to a paired iPhone through
  a push relay, end-to-end encrypted ([PROTOCOL 44](PROTOCOL.md), [spikes/IOS-PUSH.md](spikes/IOS-PUSH.md)). The
  iPhone side isn't built yet [PC]
- Home Assistant over MQTT: devices, battery and now playing; lock, sleep, media and ring (shutdown only if allowed)
  [PC]
- Share local ports: open another PC's `localhost` web app here; run and watch saved commands [PC]

## Dashboard and everyday use

- Quick row of pinned big buttons (keys 1–9); command palette (Ctrl+K or just type) that understands synonyms,
  typos and delays ("shutdown pc in 30") [PC/Phone]
- Quick search from anywhere: Alt+Space (Windows) or ⌥Space (macOS) [PC]
- Onboarding and setup checks (Tailscale, firewall, permissions); What's new; keyboard shortcuts [PC/Phone]
- Theme System / Dark / Light and an accent colour; reduced motion [All]
- App lock: PIN, Windows Hello or Touch ID on PCs; fingerprint / face / PIN on the phone [PC/Phone]

## Android app

- Home, Messages, Calls, Settings; swipe a card left to lock or sleep, right to ring
- Glance home: greeting and one status line, what needs you, the main PC with big Lock / Sleep / Screen /
  Clipboard buttons, the player, Shortcuts and a one-line row per device; swipe right for the classic grid
- Home styles (Settings → Appearance): Minimal (device count and one chip per device), Ring (devices around Orbit
  with attention badges) or Detailed; the first two keep the full page one scroll down and a slim player at the bottom
- Widgets: Status, Battery orbit, Battery bars, Now playing, Ticker, Clock & devices, Power pad, Quick pins,
  Accessories, Find, PC volume
- Quick Settings tiles: Send clipboard, Screenshot PC; app shortcuts: Lock PC, Goodnight, Send clipboard, Ring PC
- Background connection ("Run in background", a foreground service) so rings, files and messages arrive while closed
- Calendar on your PCs (opt-in): the next 24 h of events
- A prominent disclosure before location, notification access, SMS and calls
- GitHub build: install a new version's APK from the release page over the app (Android checks it is signed with the
  same key). Google Play build: Play updates it. Neither updates itself

## Desktop app

- **Windows**: one `Orbit.exe` installs per user (no admin except one firewall rule, one UAC prompt); tray icon and
  flyout, Start menu, Jump List, taskbar badge and media buttons, "Send to", `tel:` links, global hotkey
  Win+Alt+O. Doesn't update itself: run the new `Orbit.exe` from the release page. Everything it changes:
  [TRANSPARENCY.md](TRANSPARENCY.md)
- **Microsoft Store**: the same agent as an MSIX; the Store updates it; no self-installer ([WINDOWS-STORE.md](WINDOWS-STORE.md))
- **macOS**: menu bar app with a popover and window ([MAC.md](MAC.md))
- **Linux**: systemd user service, tray icon, dashboard in a browser app window ([LINUX.md](LINUX.md))
- CLI: `install`, `uninstall [--purge]`, `status`, `devices`, `version`, `send`, `notify`, `done -- <cmd>`, `dial`,
  `mcp`, `hook`; flags `--background --headless --dry-run --demo --port --config --portable --task`

## Connections and security

- **Tailscale** (recommended): Orbit listens only on loopback and the PC's Tailscale addresses and accepts only
  devices on your own Tailscale account (`tailscale whois`; shared-in and tagged devices are refused)
- **Home network** (off by default): phones reach the PC over the LAN with TLS 1.3 and a key pinned at pairing,
  only on networks you trust (Windows: the Wi-Fi name or network profile; macOS / Linux: the router's MAC and address
  range, so a café Wi-Fi never counts). Unpaired devices on the network only learn that Orbit runs there
- **Bluetooth**: the Android app doesn't use a Bluetooth data link (parked). Bluetooth is used only for accessory
  battery, tags, left-behind and a "within range" check. Screen view and control are refused over Bluetooth
- Pairing per device with a one-time code or QR (5 min, single use); each device has its own token; unpair one
  without touching the others
- Per-device Allow / Ask / Deny for power, media, ring, wake, notifications, clipboard, files, calls & SMS,
  location, scenes, relay, screen view and screen control; Ask shows a consent dialog (default Deny)
- Secrets encrypted with DPAPI (Windows), the Keychain (macOS) or the Secret Service keyring (Linux); no message
  text, numbers or tokens in logs
- No telemetry, no packer or obfuscation, no hidden processes ([TRANSPARENCY.md](TRANSPARENCY.md))

## Linux feature matrix

What the Ubuntu agent does, from `agent/internal/platform/*_linux.go`, `agent/internal/audio/audio_linux.go` and
`linuxSkip` in `agent/internal/server/actions.go`. **Works** · **Partial** (works with a limit) · **No** (not
supported on Linux). Features that live in the dashboard or on the phone (pairing, scenes, Notes, MCP,
SMS and calls through the dashboard, smart triggers, timers) work the same on every PC and aren't repeated here.

| Feature | Linux | How / why |
|---|---|---|
| Shut down, restart, sleep, sign out, cancel timer | Works | systemd-logind (systemctl as fallback); no root, polkit allows the active session |
| Hibernate | Partial | Shown only when logind reports the PC can hibernate (Ubuntu disables it by default) |
| Lock, screen off | Works | logind session lock, the desktop's ScreenSaver as fallback |
| Keep awake | Works | logind inhibitor |
| Power saver | Partial | Needs power-profiles-daemon ("power-saver" profile); hidden without it |
| Battery, network, Wake-on-LAN info | Works | UPower and NetworkManager, else `/sys` and `/proc` |
| Volume, mute, playback device switching | Works | `wpctl` (PipeWire) or `pactl` (PulseAudio) |
| Audio devices sheet (default microphone) | No | Not implemented on Linux |
| Media control and now playing | Works | MPRIS (Spotify, browsers, VLC, Rhythmbox…) |
| Ring this PC | Works | Alert sound through `pw-play` / `paplay` plus a notification |
| Ring headphones / speakers on this PC | No | Windows-only audio routing |
| Bluetooth accessories with battery | Works | BlueZ (battery where BlueZ reports it) |
| Walk-away lock | Works | BlueZ connection state |
| Bluetooth link (RFCOMM) | No | Windows only (and parked on Android) |
| Notifications from the phone | Works | org.freedesktop.Notifications, with action buttons where the desktop supports them |
| Reply to phone notifications | Partial | In the dashboard's notification centre; the desktop notification has no reply box |
| Do Not Disturb sync | No | Orbit can't read or set the desktop's Do Not Disturb on Linux |
| Incoming call popup / island | Partial | A critical notification with buttons; no call popup or island |
| Clipboard sync | Partial | Text and PNG images both ways (wl-clipboard on Wayland, xclip/xsel on X11; on GNOME Wayland through XWayland; images need xclip or wl-clipboard, not xsel); no copying files between PCs during a screen session |
| Received files | Works | `~/Downloads/Orbit`, saved without the executable bit, origin in an xattr (no Mark of the Web on Linux) |
| PC screenshots to the phone | Partial | GNOME and KDE Spectacle screenshots in `~/Pictures/Screenshots`; no clipboard screenshots |
| Screen view and control of this PC | Partial | Wayland: xdg-desktop-portal ScreenCast + RemoteDesktop (desktop's consent dialog; on 22.04 every session unless the uinput rule is on), frames via GStreamer/PipeWire. X11: ffmpeg x11grab + xdotool. uinput fallback types US layout only. No H.264 stream or single-window sharing |
| Viewing another PC from Linux | Works | The dashboard's viewer, in the browser app window |
| Remote mic, phone as microphone, Play on this phone, Play on PC speakers | No | Windows only (VB-CABLE, WASAPI) |
| Laptop location | No | Not implemented on Linux |
| Consent dialogs | Works | zenity or kdialog; else a notification with Allow / Deny; else denied |
| Screen-shared banner | Partial | A persistent notification with Stop |
| Tray icon | Partial | StatusNotifierItem (KDE, Ubuntu GNOME with the AppIndicator extension); plain GNOME has none |
| Dashboard window | Partial | A Chromium-family browser's app window, else the default browser; no compact flyout |
| Island, timer and media island | No | Windows and macOS only |
| Quick search hotkey, global hotkey | No | Windows and macOS only |
| System accent colour | No | Not read on Linux |
| App lock | Partial | PIN only (no biometric unlock) |
| Secrets | Works | Secret Service keyring (GNOME Keyring, KWallet); a 0600 file without one |
| Start at login | Works | systemd user service |
| Firewall | Partial | Setup reads whether ufw is on and can add the tailscale0 rule (pkexec); nothing for the home-network port |
| Home network connection | Partial | Trusted networks are matched by interface, not Wi-Fi name |
| `tel:` links | Works | `orbit-dial.desktop` (`.deb` only) |
| Jump List, taskbar badge, "Send to" | No | Windows only |
