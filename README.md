# Orbit

**Your agents know where you are.**

When an AI agent needs you, Orbit decides how to reach you. At your desk, the question shows as a small card on
the island at the top of your screen. Walked away, your Android phone rings with the question. You answer from the
phone or from any of your PCs, and the agent carries on. It works with any MCP agent (Claude Code, Codex, Cursor and
others) on every PC that runs Orbit. The same app puts all your devices on one screen: batteries (earbuds
included), power, wake, files, clipboard and notifications. Your devices talk to each other directly over your own
Tailscale network. There is no Orbit server, no account and no telemetry.

## Why

A coding agent can run for an hour and then stop on one question. A desktop island only helps while you're looking
at the screen. A push service buzzes your phone whether you're at the desk or not, and screen lock or idle time are
poor guesses (you read, you think, you leave the screen unlocked). Orbit measures where you are: keyboard and mouse
input on the PC, plus your phone's Wi-Fi signal, access point and Bluetooth reach compared with a one-time reading
of the phone next to the PC ([docs/PRESENCE.md](docs/PRESENCE.md)). Then it picks the island or the phone call.

## What you get

- **One tool that finds you.** The MCP tool `reach_me` asks on the island and as a notification while you're at
  the PC, and rings your phone with the question when you're away. `ask`, `call_me`, `alert`, `report` and
  `notify` are there when the agent wants to choose itself. (With Forge installed on the same PC, questions go
  through Forge's `ask` instead; see [below](#ai-agents-mcp).)
- **Approve Claude Code from anywhere.** With `orbit hook install claude`, a command or file edit Claude wants
  to make shows Allow / Deny on the island at your PC and on your phone when you're away; long or multi-line input
  opens in full before you can allow it. "Claude finished" and "needs you" follow you the same way, and the Agent
  inbox lists every running session. Agents on your other machines (a server, a VM, a Pi) reach you through your PC.
- **Calls that get through, within limits.** An agent's call rings through Silent and Do Not Disturb, once per
  question and at most 2 in 10 minutes and 4 an hour. Quiet hours, a pause, gaming mode and muting one agent keep
  everything in the Agent inbox; you decide whether a call may ring through them, and *Calls break through* off
  makes calls respect Silent and DND ([docs/NOTES.md](docs/NOTES.md#6-agent-messages-alerts-questions-reports-call-me)).
- **Orbit Notes for agents.** A Markdown vault (Obsidian compatible) synced between your PCs, with an offline copy
  on the phone. Agents search, read and write notes, keep small databases, share files and file their reports
  there.
- **Every device on one screen.** PCs, phones and the Bluetooth accessories paired with them (earbuds, headphones,
  mice, controllers, watches) with battery, network and last seen. Lock, sleep, shut down and Wake-on-LAN your
  PCs, control media, ring a lost phone.
- **Left-behind alerts.** Walk off without your earbuds and every device tells you, with where they were last
  connected.
- **Phone and PC together.** Phone notifications, texts and calls on the PC; reply to a notification and press
  its buttons from the PC. Clipboard text and images, links, files and folders both ways (transfers resume, up to
  8 GB, and wait for a device that's offline). Your phone's photos on the PC, once you allow it.
- **Many PCs and phones at once.** Pair each phone with each PC; PCs pair with each other. Every device gets its
  own token and its own Allow / Ask / Deny switches.

Everything Orbit does: [docs/FEATURES.md](docs/FEATURES.md). How it compares with NectarLink, TwinDesk, KDE
Connect, Phone Link, Coucou, CodeIsland and Claude Code Remote Control, including where Orbit is behind:
[docs/COMPARISON.md](docs/COMPARISON.md).

### Limits, up front

- **Tailscale is required** between PCs. Phones can also use the home network (below).
- **Agent calls ring Android phones.** The iPhone app is experimental, sideloaded, and has no agent questions or
  calls.
- **The island** is on Windows and macOS. On Linux, agent questions show as desktop notifications.
- **Desktop downloads aren't code-signed.** Windows shows SmartScreen and macOS asks once before opening (the
  Microsoft Store build is signed by the Store). Check every download against `SHA256SUMS`, or build it yourself.
- **The Mac app** is untested on a real Mac and has fewer features ([below](#macos-limitations)).
- **Phone calls stay on the phone.** The PC shows the call and can answer, decline or hang up, but you talk on the
  phone (PC call audio was removed in 4.7.2).
- **Agents on other machines need the `orbit` program there.** A server or VM reaches you through a PC that runs
  Orbit, over the same Tailscale account ([below](#agents-on-another-machine)); there is no relay outside your tailnet.

| Part | What it is |
|---|---|
| Desktop agent | Windows 10/11, Ubuntu 22.04/24.04 and macOS 14+. A tray or menu bar app with a dashboard window. It serves its API on TCP port 17800, only to your own devices |
| Android app | Android 8+. The app, home-screen widgets, Quick Settings tiles and a share target |
| iPhone app | Experimental. Device list and basic controls while the app is open |

## What you need

- **[Tailscale](https://tailscale.com/download)** on every device, signed in to the same account. Orbit accepts only
  devices owned by your own Tailscale account; shared-in and tagged devices are refused.
- No Tailscale? Phones can also reach a PC over your **home network** (Wi-Fi/LAN, TLS 1.3, the PC's key pinned at
  pairing). Turn it on in Orbit under *Settings → Connections*. PCs talk to each other over Tailscale only.

## Install

Downloads are on the GitHub **Releases** page. Each release has a `SHA256SUMS` file (`SHA256SUMS-linux` for the
Linux packages).

### Windows

**Microsoft Store**: install *Orbit* from the Store. The Store updates it. A Store package can't limit its firewall
rule to Tailscale addresses, so it opens port 17800 on private networks instead. Orbit itself still listens only on
loopback and your Tailscale addresses ([docs/WINDOWS-STORE.md](docs/WINDOWS-STORE.md#firewall)).

**GitHub download** (`Orbit.exe`, or `Orbit-arm64.exe` for ARM PCs):

1. Check the download against `SHA256SUMS`:
   `Get-FileHash .\Orbit.exe -Algorithm SHA256` (PowerShell) or `certutil -hashfile Orbit.exe SHA256`.
2. Run `Orbit.exe`. The exe isn't code-signed, so SmartScreen may show *"Windows protected your PC"*. Click
   **More info → Run anyway**. The warning appears because the file is new and unsigned: SmartScreen has no
   download history ("reputation") for it yet. It is not a malware finding. If you'd rather not trust the download,
   compare the hash in step 1, or build it yourself ([docs/BUILDING.md](docs/BUILDING.md)).
   [docs/TRANSPARENCY.md](docs/TRANSPARENCY.md#why-antivirus-might-still-warn) explains antivirus warnings and how
   to check the file.
3. The first-run dialog lists exactly what installing does. It copies Orbit to `%LOCALAPPDATA%\Programs\Orbit`,
   starts it with Windows, and adds a Start menu entry and a *Settings → Apps* entry. One UAC prompt adds a
   firewall rule that lets only your Tailscale devices reach port 17800. **Yes** installs Orbit for your user only;
   **No** runs it once from where it is. Every change is listed in [docs/TRANSPARENCY.md](docs/TRANSPARENCY.md).

### Android

- **GitHub**: install `Orbit-phone.apk` (allow "Install unknown apps" for your browser). To update, install the new
  APK over the app; Android only accepts it when it is signed with the same key.
- **Google Play**: install *Orbit* from Play. Play updates it.

Both builds share one app id (`dev.orbit`), so a phone has one or the other. To switch, uninstall first.

### Ubuntu

```sh
sudo apt install ./orbit_<version>_amd64.deb     # or _arm64.deb
systemctl --user enable --now orbit              # start it now and at every login
```

An AppImage is available for other distributions. Firewall (ufw), screen-sharing permission prompts, the optional
uinput rule and uninstalling: [docs/LINUX.md](docs/LINUX.md).

### Updating

Orbit doesn't update itself. Install each new version yourself, on each device, the way you installed it: download
it from the Releases page and check it against `SHA256SUMS`, then run the new `Orbit.exe` and answer **Yes**, install
the new APK over the app, `sudo apt install` the new `.deb`, or open the new DMG (Orbit offers to update the app in
one click). Settings and pairings stay. The Microsoft Store and Google Play update their builds themselves.

### Pairing

On a PC, open **Pair a device** to see a one-time code and a QR code (valid for 5 minutes).

- **Phone**: tap **Scan QR** in the app (or enter the PC's address and the code), then confirm the PC's name. Pair
  each PC separately.
- **Another PC**: pick the first PC under *Other PCs on your tailnet* → **Pair**, then type the code. One pairing
  works both ways.

### Phone setup

To get notifications, rings and files in the background:

1. Allow **Notifications**.
2. Set *App info → Battery* to **Unrestricted**.
3. Turn on the features you want in Orbit's Settings: notification access, *Calls & SMS*, location for left-behind
   alerts. Each one shows a short explanation first ("Before you allow"), then Android's own prompt.

On Android 13+, *Allow restricted settings* (*App info → ⋮*) may be needed before notification access or SMS can be
granted to an app that isn't from Play.

## macOS limitations

The Mac app is the same agent as on Windows, but it is limited, and nobody has tested it on a real Mac yet
([docs/MAC.md](docs/MAC.md), [docs/MAC-FEATURES.md](docs/MAC-FEATURES.md)):

- **No reliable walk-away lock.** Phones rarely stay connected to a Mac over Bluetooth, so leave it off.
- **No Bluetooth link** to the phone.
- The release build isn't notarized. The first time, right-click Orbit → **Open** (or *System Settings → Privacy &
  Security → Open Anyway*).
- No hibernate and no power saver. Orbit can't read or switch Focus / Do Not Disturb, and it shows no battery for
  Bluetooth accessories.
- Media control works with Music and Spotify only. The Wi-Fi name is blank on macOS 14.4+.
- No phone-as-microphone, remote mic, or audio links between the phone and the Mac.
- Screen view and control of the Mac use an API Apple has retired, so a future macOS may break them.

## iPhone (Experimental)

The iPhone app (iOS 17+) shows your devices with battery and online state, and runs lock, sleep, media, power,
wake and ring **while it is open**. It can't do the following:

- run in the background, or offer widgets;
- sync notifications, clipboard, links or files;
- make calls or send SMS from your PCs;
- view or control a screen;
- send left-behind alerts or share location;
- use Orbit Notes, agent questions or agent calls.

It isn't in the App Store. `Orbit-iOS.ipa` on the release is unsigned. Install it with a sideloading tool that signs
it with your Apple ID (AltStore, Sideloadly), or build and run it from Xcode ([docs/BUILDING.md](docs/BUILDING.md)).
To pair, scan the PC's QR code with the iPhone **Camera** app, then tap **Open in Orbit** → **Pair**.

## Using your phone as a PC microphone

*Use as PC microphone* sends the phone's microphone to a Windows PC, where it plays into a virtual audio cable that
PC apps can pick as a microphone ("CABLE Output"). The remote mic works the same way when you control another PC.
Both need **VB-CABLE**, a separate driver from VB-Audio that you download and install yourself:
<https://vb-audio.com/Cable/>. Orbit never bundles or installs it. Without it, these features are unavailable.

## Clipboard on Android

Android 10 and later don't let background apps read the clipboard. Orbit therefore sends what you copy while Orbit
is open, or when you tap the **Send clipboard** Quick Settings tile, notification button or app shortcut. With
clipboard sync on, what you copy on a PC reaches the phone automatically.

Older Orbit versions (before 3.0) had an optional "automatic in background" mode. You turned it on by granting
`READ_LOGS` over adb, and it used an overlay window to read the clipboard. That mode and both permissions were
removed. If you granted it back then, you can take the grant back:

```sh
adb shell pm revoke dev.orbit android.permission.READ_LOGS
```

## AI agents (MCP)

`orbit mcp` is a small MCP server on stdin/stdout. Any agent that runs local MCP servers (Claude Code, Codex,
Cursor…) can use it to notify your devices, ask you a question that you answer from your phone or any PC, file a
report, ring your phone when something is urgent, and read and write Orbit Notes. The first time an agent connects,
Orbit asks you to allow *Orbit MCP* once (*Settings → Notes → For AI agents* shows it, with Revoke). Add it like
this:

```sh
claude mcp add --scope user orbit -- "C:\Users\<you>\AppData\Local\Programs\Orbit\Orbit.exe" mcp   # Windows
claude mcp add --scope user orbit -- /usr/bin/orbit mcp                                            # Ubuntu
claude mcp add --scope user orbit -- /Applications/Orbit.app/Contents/MacOS/Orbit mcp              # macOS
```

For `reach_me` to tell desk from away, record the benchmark once: put your phone next to the PC and click
*Settings → Notes → At my PC or away → Put phone next to PC* (or let an agent call `calibrate_presence`). Without
it, Orbit goes by keyboard and mouse input alone.

### Agents on another machine

Claude Code on a server, a cloud VM, a second laptop or a Raspberry Pi can reach you through the Orbit on your PC, as
long as both are on your Tailscale account. That machine needs only the `orbit` program (the Linux build runs `mcp`
and `hook` headless), not the Orbit app. On the PC: *Settings → Notes → For AI agents → Agents on other machines →
Add*, pick whether it may ring your phone and use Orbit Notes, and run the command it shows on the other machine:

```sh
orbit agent-pair desk.tail1234.ts.net K7QW-2M9X           # once: stores an agent-only token
claude mcp add orbit -- orbit mcp --remote desk.tail1234.ts.net
orbit hook install claude --remote desk.tail1234.ts.net --write   # optional: hooks too
```

The token only sends messages, questions, reports, alerts and hook approvals (plus calls and notes if you allowed
them); it never controls the PC, its files, screen or clipboard, or your phone. It works only from that machine.
Remove the machine in the same list and its token stops working at once.

### Approve Claude Code from the island or your phone (hooks)

`orbit hook` works with Claude Code's own hooks, no MCP needed. When Claude finishes or needs you, a short status shows
on the island when you're at the PC, or on your phone when you're away. When Claude asks to run a command or edit a
file, you get **Allow / Deny / Terminal** on the island (at the PC) or the question on your phone (away). When the
island can't show all of it (several lines, a long command, a file edit), it says **Review** instead of Allow: you
allow from the page that shows everything. If nobody
answers in time (90 s at the PC, 10 min away), Claude asks in its terminal as usual: Orbit never allows anything by
itself. The Agent inbox lists the sessions running now, with each one's last steps (your prompts, the tools that ran).

Other agents work through their own hooks too. Codex's permission prompts get the same Allow / Deny; Gemini CLI,
Cursor, GitHub Copilot CLI and opencode (1.x) get status and steps only, and you approve in the agent.

```sh
orbit hook install claude            # print the hooks to add to ~/.claude/settings.json
orbit hook install claude --write    # or add them for you (backs up the file first; other hooks stay)
orbit hook uninstall claude --write  # take them out again
orbit hook install codex --write     # Codex: ~/.codex/hooks.json (then trust them once in Codex's /hooks)
orbit hook install gemini --write    # also: cursor, copilot, opencode
```

Claude Code in WSL with Orbit on Windows: run the Windows program and tell it where things are:

```sh
/mnt/c/Users/<you>/AppData/Local/Programs/Orbit/Orbit.exe hook install claude --write \
  --exe /mnt/c/Users/<you>/AppData/Local/Programs/Orbit/Orbit.exe \
  --settings "$(wslpath -w ~/.claude/settings.json)"
```

The hooks use the same approval as `orbit mcp` (*Orbit MCP*, Settings → Notes → For AI agents): the first "finished" status asks for it.

You stay in charge of when they may reach you (*Settings → Notes → For AI agents*): questions show on the island
and as a notification, never as a window over your work; quiet hours (set them to your sleep), a pause, muting single
agents, and gaming mode (by hand or during full-screen games) keep everything in the Agent inbox, and only an agent's
call rings through, if you allow it. Calls are priority calls: they ring through Silent and Do Not Disturb, a few an
hour at most.

Orbit and Forge are separate apps. When Forge is installed on the same computer, agents ask you their questions
through Forge's own `ask` tool, and Orbit keeps the notifications, reports, notes and calls. *Questions from AI
agents: Always Orbit* keeps the questions in Orbit.

Details: [docs/NOTES.md](docs/NOTES.md), [docs/PRESENCE.md](docs/PRESENCE.md). What changed in each release:
[CHANGELOG.md](CHANGELOG.md).

## Security and transparency

- Orbit listens only on loopback and the PC's Tailscale addresses (plus the home network, if you turn that on). Each
  device is paired separately and gets its own token. Each device also has its own Allow / Ask / Deny switches for
  power, screen, clipboard, files, calls and more.
- Screen view and control are off until you turn them on (*Settings → Labs*). Every session is confirmed on the PC,
  and a banner shows while the screen is shared.
- Orbit never updates itself. You install each new version yourself from the Releases page (check it against
  `SHA256SUMS`), the Microsoft Store or Google Play.
- [docs/TRANSPARENCY.md](docs/TRANSPARENCY.md) lists everything Orbit changes on your PC, why, and how to undo it.
  <!-- TODO(maintainer): link the published security audit here once it is in the repository. -->
- Found a vulnerability? Report it privately as described in [SECURITY.md](SECURITY.md). Don't open a public issue.

## Build from source and contribute

```sh
./build.sh windows    # Orbit.exe + Orbit-arm64.exe   (Linux, WSL or macOS; needs Go)
./build.sh linux      # .deb packages (+ AppImage)
./build.sh android    # Orbit-phone.apk               (JDK 17 + Android SDK)
./build.sh mac        # Orbit.dmg
./build.sh help       # every target
```

Prerequisites, signing and releases: [docs/BUILDING.md](docs/BUILDING.md). How to run the tests, send changes and
build a fork with your own signing key: [CONTRIBUTING.md](CONTRIBUTING.md). The wire protocol:
[docs/PROTOCOL.md](docs/PROTOCOL.md).

## License

Orbit is free software under the **GNU General Public License v3.0 or later** ([LICENSE](LICENSE)). Third-party
components and their licenses: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md),
[docs/DEPENDENCY_LICENSES.md](docs/DEPENDENCY_LICENSES.md).

## Trademark

The license covers the code. The name **"Orbit"**, its logo, and the official signed releases belong to the
maintainer. Official releases are the builds on this repository's Releases page and in the official store
listings, signed with the maintainer's keys.

You're welcome to fork Orbit. If you distribute a modified version, use a different name and logo, and sign it with
your own keys. Android won't install an APK signed with another key over the app, so a fork can't replace the
official Android app, and the official app can't replace a fork. Details: [TRADEMARK.md](TRADEMARK.md).
