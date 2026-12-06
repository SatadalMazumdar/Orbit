# Orbit protocol v1

Single source of truth for every Orbit component: the Windows app (`agent/`), its dashboard (`agent/web/`),
and the Android phone app (`android/app`). (The Wear OS app was dropped on 2026-11-04; its sections are marked
removed.) If code disagrees with this file,
the code is wrong.

## 1. Topology

```
 Android phone ──HTTP over Tailscale──▶ Orbit.exe (PC)      ◀──HTTP──▶ Orbit.exe (laptop)
   │  ▲  widgets, app                    tray + window, autorun, power actions, WoL relay
   └── UDP magic packet on the LAN (Wake) when the phone is at home
```

- Every Windows machine runs `Orbit.exe` (the "agent"). Agents serve the HTTP API below.
- Phones never serve anything. They **pull** from agents and **push** their own status (`POST /api/report`).
- Agents find each other and the phones through `tailscale status --json` (section 6).

## 2. Transport and security

- HTTP/1.1, JSON UTF-8, TCP port **17800** (config `port`). Agent binds `0.0.0.0` and `[::]`.
- Tailscale's WireGuard tunnel encrypts traffic, so plain HTTP is used inside the tailnet.
- **Source filter** (before anything else): allowed remote IPs are loopback, Tailscale `100.64.0.0/10`, Tailscale
  `fd7a:115c:a1e0::/48`; plus RFC1918 / link-local / `fc00::/7` only when config `allowLan` is true.
  Anything else: close with `403 {"error":"forbidden"}`.
- **Auth**: every `/api/*` route except `GET /api/ping` requires `Authorization: Bearer <networkKey>`.
  Missing/wrong: `401 {"error":"unauthorized"}` after a 250 ms delay. Compare with constant-time compare after
  normalising both sides (strip `-` and spaces, uppercase).
- **Network key**: 20 random chars from `ABCDEFGHJKLMNPQRSTUVWXYZ23456789`, displayed as `XXXXX-XXXXX-XXXXX-XXXXX`.
  Generated on first run. All agents of one user should share the same key (dashboard → Settings → Network key → paste).
- **No CORS** headers are ever sent. Browsers can therefore only reach the API from the dashboard's own origin.
- **Local-only routes** (marked 🔒): additionally require the remote IP to be loopback. They change config.
- **Dashboard HTML** (`GET /`): if remote IP is loopback **and** `Host` is `127.0.0.1:<port>` or `localhost:<port>`
  (anti DNS-rebinding), the server replaces the literal `__ORBIT_BOOT__` in `index.html` with
  base64(JSON `{"key":"…","id":"…","port":17800,"version":"…"}`). Otherwise it is replaced with an empty string
  and the dashboard shows a "Enter network key" screen (key kept in `localStorage`).
- Errors: any non-2xx carries `{"error":"human readable message"}`.
- Times: RFC3339 UTC strings. Missing/unknown values are omitted (`omitempty`), never `""` or `-1`.

## 3. Models

```jsonc
// Battery — omitted entirely for devices without a battery (desktop PC) or when unknown
{ "level": 83,            // 0..100
  "charging": true,       // actively charging
  "plugged": true }       // on external power (true + level 100 + !charging = full on AC)

// Network
{ "type": "wifi",         // wifi | ethernet | cellular | vpn | none | unknown
  "ssid": "Home",         // optional
  "signal": 78,           // optional, 0..100
  "lanIp": "192.168.1.20",// optional
  "tailscaleIp": "100.64.100.16", // optional
  "latencyMs": 34 }       // optional; set by the OBSERVER (agent/phone that measured it), never self-reported

// WakeInfo — what is needed to Wake-on-LAN a machine
{ "mac": "AA:BB:CC:DD:EE:FF",     // uppercase, colon separated
  "broadcast": "192.168.1.255",   // optional directed broadcast of that NIC's LAN
  "iface": "Ethernet" }           // optional NIC name (ethernet NICs listed first)

// Accessory — a Bluetooth device paired with a host (phone or PC), connected or not
{ "id": "bt:AABBCCDDEEFF",        // bt:<12 hex, uppercase, no colons>  (wear:<nodeId> ids came from the removed watch app)
  "name": "Galaxy Buds2 Pro",
  "kind": "earbuds",              // earbuds | headphones | speaker | mouse | keyboard | controller | phone | watch | tag | other
  "battery": { "level": 70, "charging": false, "plugged": false },   // optional, only while connected
  "connected": true,
  "ring": true,                   // optional (v3): the host can ring it now (agents: connected + an active audio output there;
                                  //   phones: also a plain Bluetooth tag in range, PHONE-LINK 5)
  "source": "findhub" }           // optional (v3.1): a Find Hub tag the phone only lists (id "fh:<8 hex>", kind tag, never
                                  //   connected) → Device caps ["findhub"], primary "find" (UIs open Find Hub), no ring

// Status — GET /api/status, an agent describing itself
{ "id": "a1b2c3d4e5f60718",       // agent id: 16 hex chars, generated once, stored in config
  "name": "Desk PC",              // user-editable display name (defaults to hostname)
  "hostname": "DESK-PC",
  "kind": "pc",                   // pc | laptop   (default: laptop if a battery is present, else pc)
  "os": "windows",
  "version": "1.0.0",
  "battery": { … },               // optional
  "network": { … },
  "wake": [ { "mac": "…", "broadcast": "…", "iface": "Ethernet" } ],
  "accessories": [ … ],           // every Bluetooth device paired with this PC, connected or not (section 12, "PC accessories")
  "uptimeSec": 5231,
  "actions": ["shutdown","restart","sleep","hibernate","lock","logoff","screen_off","cancel",
              "mute","volume_down","volume_up","play_pause","next","previous","custom:steam"],
  "customActions": [ { "id": "steam", "label": "Open Steam" } ],
  "dryRun": false,
  "time": "2026-11-01T10:00:00Z" }

// Report — POST /api/report, a phone (or tablet) describing itself
{ "id": "android-3f2a9c…",        // "android-" + random hex, generated once on the phone
  "name": "Pixel 8",
  "kind": "phone",                // phone | tablet
  "os": "android",
  "version": "1.0.0",
  "battery": { … },
  "network": { … },               // includes tailscaleIp when the phone has one
  "accessories": [ … ],           // the phone's bonded Bluetooth devices: earbuds, a watch, …
  "time": "2026-11-01T10:00:00Z" }

// Device — one row of GET /api/devices
{ "id": "a1b2c3d4e5f60718",
  "name": "Desk PC",
  "kind": "pc",                   // pc | laptop | server | phone | tablet | watch | earbuds | headphones |
                                  // mouse | keyboard | controller | speaker | tag | other
  "os": "windows",                // optional
  "source": "agent",              // self | agent | report | tailscale | manual | accessory
  "agent": true,                  // runs Orbit.exe → can receive actions
  "online": true,
  "lastSeen": "2026-11-01T09:59:40Z",   // optional
  "host": "100.64.100.16",         // optional, address to reach it (tailscale IP for agents/peers)
  "dns": "desk-pc.tail0000aa.ts.net", // optional, MagicDNS name without trailing dot
  "port": 17800,                  // agents only
  "battery": { … },               // optional
  "network": { … },               // optional
  "parentId": "android-3f2a9c…",  // accessories only: the host device id
  "connected": true,              // accessories only
  "wake": { "mac": "…", "broadcast": "…" },   // optional; primary WakeInfo (first ethernet NIC)
  "actions": ["shutdown", "…", "wake"],       // what a client may request for this device (see 4.1)
  "customActions": [ { "id": "steam", "label": "Open Steam" } ],
  "via": "bt",                    // phones only, optional: transport of their last report, "lan" | "bt" (omitted = Tailscale; set by the agent, 20.3)
  "note": "key mismatch",         // optional short problem text shown under the name
  "hidden": false,
  "updatedAt": "2026-11-01T09:59:40Z" }
```

### Device ids and merging (agent side, `GET /api/devices`)

| source      | id                                  | where it comes from |
|-------------|-------------------------------------|---------------------|
| `self`      | own agent id                        | live `Status` |
| `agent`     | that agent's id                     | polling its `GET /api/status` every 20 s |
| `report`    | phone id (`android-…`)              | last `POST /api/report` (persisted to disk) |
| `tailscale` | `ts:<tailscale StableID or NodeID>` | `tailscale status --json` peers not matched to anything above |
| `manual`    | `m:<8 hex>`                         | user-added in dashboard (name, host, optional MAC) |
| `accessory` | `acc:<accessory.id>`                | flattened from Status/Report `accessories`, `parentId` = host id |

- A tailscale peer whose IP equals an agent's or a report's `tailscaleIp` is merged into that device (it then
  provides `online`, `host`, `dns`, `lastSeen`); it is not listed separately. The agent itself merges with Tailscale `Self`.
- The same accessory reported by several hosts (earbuds paired to phone and PC) appears once: prefer
  `connected:true` on an online host, then `connected:true`, then (connected nowhere) the copy with the newest
  `lastConnected`, then the most recent report. Its `parentId` is that host.
- Accessories that are the user's own Orbit phones (Bluetooth address learnt for a paired phone, or — kind `phone`/
  `other` — the Bluetooth name of a reporting phone or an agent's hostname) are left out: they are devices already.
- `online`: self → true. agent → last poll succeeded (and on 401: online true, `note:"key mismatch"`, no actions).
  report → matched tailscale peer `Online` if matched, else report younger than 20 min. tailscale → peer `Online`.
  manual → TCP probe of ports 17800, 445, 3389, 22, 80 with 1 s timeout; *connection refused counts as online*.
  accessory → parent online && connected.
- Kind guess for tailscale peers: `android`/`iOS` → phone, `windows` → pc, `macOS` → laptop, `linux` → server, else other.
- User overrides (dashboard 🔒 `PATCH`) for name, kind, hidden and wake are applied last.
- Sorted: self first, then agents, phones/tablets, watches, other accessories (each after its parent), servers, others;
  online before offline inside each group; then by name. (The dashboard regroups: charging → online → offline.)
- Hidden devices are omitted unless `?all=1` (then present with `"hidden": true`).

## 4. Endpoints

| Method & path | Auth | Purpose |
|---|---|---|
| `GET /health` | none | `200 ok` (plain text) |
| `GET /api/ping` | none | `{"app":"orbit","proto":1,"id","name","kind","os","version"}` — used for discovery; an optional device token authenticates a home network / Bluetooth link (20.2). Over the home network or Bluetooth **without** a token only `{"app","proto","id"}` (20.1) |
| `GET /api/status` | key | own `Status` |
| `GET /api/devices[?all=1][&refresh=1]` | key | `{"self":"<id>","devices":[Device…],"time":"…"}`; `refresh=1` re-polls peers first (max 3 s) |
| `POST /api/action` | key | run an action **on this machine**: `{"action":"shutdown","delaySec":0}` |
| `POST /api/devices/{id}/action` | key | run an action on any device through this agent (see 4.1) |
| `POST /api/wol` | key | `{"mac":"AA:BB:…","broadcast":"192.168.1.255"}` → send magic packets from this machine |
| `POST /api/report` | key | phone pushes its `Report` → `{"ok":true}` |
| `GET /api/config` | key 🔒 | full config (see 5) |
| `PUT /api/config` | key 🔒 | partial update `{name?, kind?, autostart?, allowLan?, key?}` → full config |
| `PATCH /api/devices/{id}` | key 🔒 | `{name?, kind?, hidden?, wake?:{mac,broadcast}}` (null field = clear override) |
| `POST /api/devices/manual` | key 🔒 | `{name, host, kind?, mac?, broadcast?}` → `Device` |
| `DELETE /api/devices/manual/{id}` | key 🔒 | remove a manual device |
| `GET /api/pair` | key 🔒 | `{"uri":"orbit://pair?…","qr":"data:image/png;base64,…"}` |
| `POST /api/app/show` | key 🔒 | open/focus the dashboard window (a second `Orbit.exe` launch calls this, reading the key from config) |
| `POST /api/app/quit` | key 🔒 | exit the app (used by the installer to replace a running copy) |
| `GET /` and static files | none | dashboard (see section 2 for key injection) |

### 4.1 Actions

Action result body (both action endpoints): `200 {"ok":true,"action":"sleep","message":"Going to sleep"}`.
Unknown action `400`; action not supported here `501`; execution failed `500 {"error":"…"}`.
`delaySec` (0..3600, default 0) applies to shutdown/restart/logoff/hibernate only.
**Respond first, act after**: the agent writes the HTTP response, then runs power actions ~300 ms later.

| id | meaning (Windows) | destructive |
|---|---|---|
| `shutdown` | `shutdown.exe /s /f /t <delay>` | yes |
| `restart` | `shutdown.exe /r /f /t <delay>` | yes |
| `sleep` | `SetSuspendState(FALSE, FALSE, FALSE)` (powrprof) | no |
| `hibernate` | `SetSuspendState(TRUE, FALSE, FALSE)`; only listed when hibernation is available | yes |
| `lock` | `LockWorkStation()` | no |
| `logoff` | `ExitWindowsEx(EWX_LOGOFF)` | yes |
| `screen_off` | `SendMessage(HWND_BROADCAST, WM_SYSCOMMAND, SC_MONITORPOWER, 2)` | no |
| `cancel` | `shutdown.exe /a` (abort a delayed shutdown/restart) | no |
| `mute` `volume_down` `volume_up` `play_pause` `next` `previous` | media virtual keys via `SendInput` | no |
| `custom:<id>` | user-defined command from config `commands` (never from the network) | no |
| `wake` | **client-side**: Wake-on-LAN magic packet (see 4.2) | no |

Clients MUST confirm destructive actions (dialog, "tap again", or hold) before sending.

`POST /api/devices/{id}/action` routing on the agent:
- id = self → same as `POST /api/action`.
- device with `agent:true` → forward `POST http://<host>:<port>/api/action` with the same key (timeout 5 s); relay status and body.
- action `wake` for any device with `wake` info → send magic packets locally (4.2), `200 {"ok":true,"action":"wake","message":"Magic packet sent"}`.
- otherwise `400 {"error":"device cannot run this action"}`.

### 4.2 Wake-on-LAN

Magic packet = 6×`0xFF` + 16× MAC (102 bytes), UDP. A sender transmits it to ports 9 **and** 7 of: the device's
`broadcast` (if any), `255.255.255.255`, and the directed broadcast of every up, non-loopback IPv4 interface
of the sender. (Tailscale cannot carry broadcasts, so a machine on the target's LAN must send it.)

Client wake strategy (phone, dashboard):
1. Phone: send the packets itself (works when it is on the home Wi-Fi).
2. Ask **every online agent** in parallel: `POST /api/wol {mac, broadcast}`.
3. Report success if at least one path sent. Message e.g. "Wake sent via Wi-Fi + Laptop".

### 4.3 Pairing URI (QR)

`orbit://pair?v=1&id=<agentId>&name=<urlenc name>&host=<tailscale IPv4>&dns=<magicdns>&port=17800&key=<key without dashes>`

The phone app scans it (Google code scanner), stores the agent + key, then calls `GET /api/devices` on it and
automatically adds every other device with `agent:true` (same key).

## 5. Agent config (`%APPDATA%\Orbit\config.json`)

```jsonc
{ "id": "a1b2c3d4e5f60718", "name": "Desk PC", "kind": "pc", "port": 17800,
  "key": "ABCDE-FGHJK-LMNPQ-RSTUV", "autostart": true, "allowLan": false,
  "overrides": { "<deviceId>": { "name": "…", "kind": "…", "hidden": true, "wake": { "mac": "…", "broadcast": "…" } } },
  "manual": [ { "id": "m:1a2b3c4d", "name": "NAS", "host": "192.168.1.50", "kind": "server", "mac": "…", "broadcast": "…" } ],
  "commands": [ { "id": "steam", "label": "Open Steam", "run": "C:\\Program Files (x86)\\Steam\\steam.exe", "args": [] } ],
  "tailscale": "" }   // optional path to tailscale.exe
```
`GET /api/config` returns this object (including `key`). Reports from phones are stored separately in
`%APPDATA%\Orbit\reports.json`, this PC's accessory memory in `%APPDATA%\Orbit\accessories.json` (12, "PC accessories"). Log: `%LOCALAPPDATA%\Orbit\orbit.log` (rotated at 1 MB).

## 6. Discovery (agent)

Every 30 s: run `tailscale status --json` (`C:\Program Files\Tailscale\tailscale.exe`, else `tailscale` on PATH,
else config `tailscale`), hidden window, 5 s timeout. Use `Self` and `Peer` entries: `ID`/`NodeID`, `HostName`,
`DNSName` (strip trailing dot), `OS`, `TailscaleIPs` (first IPv4 = host), `Online`, `LastSeen`.
For each **online** peer not yet known as an agent: `GET http://<ip>:17800/api/ping` (1.5 s timeout); if it answers
`app:"orbit"` it becomes an agent and is polled with `GET /api/status` every 20 s (latency = round-trip ms of that poll).

## 7. Phone ↔ watch — removed

The Wear OS app and its Wearable Data Layer protocol were dropped on 2026-11-04 (docs/REDESIGN.md 9.6).

## 8. Phone sync cadence

- App in foreground: refresh every 10 s. Widgets: refresh button + WorkManager every 15 min (network constraint).
- Each refresh: collect own status → `POST /api/report` to every known agent (parallel, 3 s timeout) →
  `GET /api/devices` from every reachable agent → merge by id (newest `updatedAt` wins; own phone + its
  accessories always from live local data) → cache JSON → update widgets.
- Known agents = paired agents + any `agent:true` device seen in a `/api/devices` reply.

---

# v1.1 additions: find, left-behind, messaging, notifications, background

Everything above still holds. `proto` stays 1; new fields are optional, so old clients keep working.

## 9. New model fields

```jsonc
// Location
{ "lat": 12.9716, "lon": 77.5946, "accuracyM": 25,
  "time": "2026-11-01T10:00:00Z",
  "source": "gps" }            // gps | network | windows | disconnect (= the phone's position when an accessory dropped)
                               // | nearby (= a laptop borrowing a paired phone's fix, see below)

Status.location       // optional; laptops only, when Windows location is on and config "location" is true. A laptop
                      // with a paired phone next to it (phone connected to it over Bluetooth, or same Wi-Fi SSID and
                      // /24) and a phone fix ≤ 15 min old uses that fix (source "nearby") and skips its own Windows fix
Report.location       // optional; phone's last known location (only if permission granted)
Accessory.location    // optional; where the host was when this accessory last disconnected (phone: its fix; a laptop
                      // with location on: its Windows fix or a nearby phone's, ≤ 10 min old, else a fresh one)
Accessory.lastConnected  // optional RFC3339; last time it was seen connected
Device.location, Device.lastConnected   // copied from the above when merging
```

`Device.actions` gains:
- `ring` / `ring_stop` for: every agent, every `report` device (phones), every accessory of a phone that is earbuds
  or headphones (by kind) or says `ring:true`, and every accessory of an agent that says `ring:true` and is
  connected (v3; older agents' accessories get no ring). Agents also list `pause_media`.

## 10. Messages

Envelope `Msg`:
```jsonc
{ "id": "1a2b3c4d5e6f7081",       // 16 hex, random, set by the sender; used for dedupe everywhere
  "type": "notification",          // see table
  "from": "android-3f2a…",         // sender device id
  "fromName": "Pixel 8",
  "to": "*",                       // a device id, or "*" = every phone and agent except the sender
  "time": "2026-11-01T10:00:00Z",
  "body": { … } }
```

| type | body | sent by | receiver does |
|---|---|---|---|
| `notification` | `{key, pkg, app, title, text, category?}` | phone (listener) | agent: Windows toast "app · fromName" + feed (`key` > 256 bytes: ignored; `pkg` and `app` capped at 256 bytes, `title` and `text` at 4 KiB each); phone: post mirrored notification (channel "Other devices") |
| `notification_removed` | `{key}` | phone | agent: drop from feed; phone: cancel mirrored one |
| `notification_dismiss` | `{key}` | agent/dashboard → the phone that owns `key` | phone: `cancelNotification(key)` (dismiss on the real phone) |
| `notification_action` / `notification_action_result` | see 41 | PC ↔ the phone that owns `key` | reply to it or press one of its buttons (`notification` then carries `actions`, 41.1) |
| `ring` | `{target?}` (`target` = accessory device id, e.g. `acc:bt:AABB…`) | anyone | ring this device (or that accessory: a phone plays on its A2DP output, an agent on the accessory's own render endpoint — section 12), 30 s max, until `ring_stop` |
| `ring_stop` | `{target?}` | anyone | stop ringing |
| `clipboard` | `{text, sensitive?}` (≤ 1 MB) | anyone | set the system clipboard; quiet toast/notification "Clipboard from fromName". `sensitive: true` = a one-time code or other secret (agents set it for a lone 4–8 digit code or a code from the notification feed): the receiver marks the clip private, keeps it out of clipboard history and sync, shows no preview (agents also clear it after 60 s) |
| `share` | `{kind:"url"\|"text"\|"file", url?, text?, name?, size?, fileId?, via?}` | anyone | url: agent opens default browser + toast; phone: notification, tap opens. text: like clipboard. file: download `GET /api/files/{fileId}` from agent `via` (agent id; look its host up in the device list), save to `Downloads\Orbit\` (Windows: `%USERPROFILE%\Downloads\Orbit`; Android: MediaStore Downloads/Orbit), toast/notification that opens it |
| `alert` | `{title, text, deviceId?, kind?, app?}` (`kind` "app": In Orbit only applies, 33) | phone/agent | toast / notification (used for left-behind, low battery, AI agents' notifications sent to all devices — 40) |
| `sync_settings` | `{media, dnd, at}` | any device whose user changed a sync switch (`to:"*"`) | store the switches if `at` is newer (docs/SYNC.md 3) |
| `media_sync` | `{device, app?, title?, at}` | a device where the user started playing, `sync.media` on (`to:"*"`) | pause own media if playing and started before `at` |
| `dnd_sync` | `{on, device, at}` | a device where the user switched DND, `sync.dnd` on (`to:"*"`) | follow (switch DND, or — Windows — keep Orbit's toasts quiet) |
| `dnd_set` | `{on}` | a PC's dashboard → one device with `dndSettable` | switch own DND |

### Delivery (agent side)

`POST /api/msg` (key) with a `Msg`:
1. Drop if `id` was seen in the last 10 min (LRU 1024). Reply `{"ok":true}` either way.
2. If `to` is this agent's id or `*` and `from` ≠ self → handle locally (table above).
3. If `to` is a phone (`report` device) or `*` → enqueue in that phone's inbox (for `*`: every known phone except `from`).
   If `to` is an accessory id → re-target to its parent (`to` = parentId, `body.target` = accessory id) and continue.
4. Unless the request carries `X-Orbit-Hop: 1`: forward to every other **online** agent (`POST /api/msg`, same body,
   `X-Orbit-Hop: 1`, 3 s timeout, in parallel, errors ignored). If `to` is one specific agent, forward only to it.
   A message that waits less than its type's time in this agent's inboxes (22.2: the Mac media island's presses)
   is forwarded with `X-Orbit-TTL: <seconds>`, and waits that long in the next agent's inboxes. An agent honours
   `X-Orbit-TTL` only with `X-Orbit-Hop: 1`, only to shorten the time, and an older agent ignores it.

`POST /api/devices/{id}/action` with `ring` / `ring_stop`: agent target → forward as today (agents implement
`ring`/`ring_stop` in `POST /api/action`); phone or accessory target → build a `Msg` (`from` = this agent) and deliver
as above. `pause_media` = media Stop key (`VK_MEDIA_STOP`) on agents.

`GET /api/inbox?device=<phoneId>&wait=25` (key) — long poll. Returns at once if the inbox has messages, else
waits up to `wait` s (max 25): `{"msgs":[Msg…]}` (possibly empty). Returned messages are removed. Inbox: max 200
per phone, TTL 10 min (`ring`: 2 min). Phones dedupe by `id` (they may see a message twice after switching agent).

`POST /api/files` (key), raw request body, header `X-Orbit-Name: <url-encoded file name>` →
`{"fileId":"<16 hex>","name":"…","size":123,"sha256":"…"}`. Max 8 GB (512 MB before 4.9). Stored in
`%LOCALAPPDATA%\Orbit\files\`, deleted after 24 h (2 h before 4.9). Resumable uploads, folders, the offline queue: 43.
`GET /api/files/{fileId}` (key) → the bytes, `Content-Disposition: attachment; filename*=UTF-8''…`; answers `Range`
(206) and names the file's SHA-256 in `X-Orbit-SHA256` when known (43.2).
Sending a file = upload to one agent (yours, or the phone's home agent), then `share` Msg with `fileId` and `via`.
If the receiver is that agent itself it moves the local file instead of downloading.

`GET /api/notifications` (key) → `{"items":[{"id","from","fromName","time","key","pkg","app","title","text"}…]}`
(newest first, last 100, in memory). `DELETE /api/notifications` (key 🔒) clears; `DELETE /api/notifications/{id}`
(key 🔒) removes one and sends `notification_dismiss` to its phone.
`POST /api/notifications/seen` (local) `{"time":"<RFC 3339>"}` → the dashboard has shown everything up to `time` (never
moves back); items newer than that are the tray's unread count, "Notifications (3)".
`POST /api/notifications/{id}/action` (local) `{"index","text"?}` → reply or press a button on the phone (41.4).
`POST /api/notifications/{id}/copy-code` (local) → `{"ok":true}`: the agent copies that item's one-time code itself, as
the toast's "Copy code" does — private (Windows clipboard history and cloud sync excluded, no clip sync to phones) and
cleared after 60 s if still there; 404 when the item is gone or carries no code. The dashboard uses it instead of the
browser's clipboard API, which can't mark a copy private.

Toasts for mirrored notifications (title "<device>: <app>", 19.6): clicking opens the dashboard's notification centre
(`orbit:notifs`); buttons "Copy code" (only when title/text carry a one-time code: an Otp keyword plus a 4–8 digit code,
not an amount or part of a longer number) → `orbit:notif:code:<feed id>`, and "Dismiss" → `orbit:notif:dismiss:<feed id>`
(same as `DELETE /api/notifications/{id}`, origin local). The arguments carry only the feed id: the agent copies the code
from its own feed, so another local process activating the toast COM server can't put text on the clipboard; unknown ids
are ignored.

`POST /api/app/open` (key 🔒) `{"url":"https://…"}` → opens an http(s) URL in the default browser (dashboard map links);
`{"intent":"…"}` instead shows the Orbit window with that window intent (the quick launcher's hand-offs, 23.4).

`POST /api/clipboard` (key 🔒) `{"to":"*"|"<id>"}` → reads this PC's clipboard text and sends it as a `clipboard` Msg.

Agent config additions: `"notify": true` (toast phone notifications), `"location": true` (laptops: report location).
`PUT /api/config` accepts both.

## 11. Phone background

- Foreground service `OrbitService` (type `specialUse`, plus `connectedDevice` for the warm Bluetooth links of 20.4 on
  Android 14+ only while `BLUETOOTH_CONNECT` — that type's prerequisite — is granted; if refused, `specialUse` alone), started on app launch, `BOOT_COMPLETED`, `MY_PACKAGE_REPLACED`.
  Low-importance ongoing notification "Orbit · 3 of 6 online". Setting "Run in background" (default on).
- **Home agent**: first reachable known agent (sticky; on error try the next). The service long-polls its inbox
  (`wait=25`; backoff 5 s → 60 s on errors; paused while there is no network) and posts a `Report` to all agents every
  5 min. WorkManager 15-min sync stays as a fallback.
- Settings show: battery optimisation (request "unrestricted"), notification access, location, and a hint for
  sideloaded apps: *App info → ⋮ → Allow restricted settings* (Android 13+) before notification access can be granted.

## 12. Find, left-behind, alerts (phone)

- **Ring this phone**: `USAGE_ALARM` sound at max alarm volume (restore afterwards), vibration, high-priority
  notification with *Stop*, 30 s max. **Ring an earbud/headphone accessory**: play a loud tone on `STREAM_MUSIC`
  while it is the connected A2DP output.
- **Last seen**: on Bluetooth `ACL_DISCONNECTED` of a bonded accessory, store
  `location` (source `disconnect`, current fused location if permission) + `lastConnected`. Shown as
  "Last seen 10:42 · map" (opens `geo:` / `https://maps.google.com/?q=lat,lon`).
- **Left-behind alert** (per accessory toggle, default on for earbuds/headphones): on a watched accessory's
  disconnect the phone stores the spot and its Wi-Fi BSSID and registers an exit geofence (200 m + fix accuracy capped
  at 100 m, 2 h, responsiveness 2 min). On exit it decides with free signals first, then the trigger's own fix:
  reconnected / muted / older than 2 h → done; phone still on the same BSSID → not left (drift); accessory now
  connected to another Orbit device (merged list: a laptop, the other phone) → done; phone > 200 m (+ accuracy) from
  the spot → notification "Realme Buds left behind?" with *Map* and *They're with me* (mute until next connect).
  An undecided exit, and phones without fine + background location (no geofence), fall back to a check every 5 min
  for 30 min that skips the fix while on the same BSSID.
- One fresh fix is shared by everything asking within 60 s (two accessories dropping together cost one fix).
- **Low battery**: when any device in the list crosses ≤ 15 % (not charging) → notification once per crossing;
  optional "Fully charged" at 100 % while plugged. Setting toggles.
- **Calls**: optional (default off) "Pause PC media on incoming call" → on a `CATEGORY_CALL` notification send
  `pause_media` to every online agent.
- **Notification sync** (listener): skip own package, ongoing, group summaries, `com.android.systemui`,
  `com.tailscale.ipn`, user-excluded apps, and unchanged repeats (same key + title + text). Toggles: "Send my
  notifications", "Show other devices' notifications".
- **Companion app** (earbuds/headphones): button "Open companion app" launching the first installed of
  `com.realme.link`, `com.heytap.headset`, `com.oplus.melody`, else the Play Store search. (Noise-cancelling modes
  use realme's closed protocol, so Orbit does not switch them.)
- **Share target**: Android share sheet → "Orbit" (text, links, files) → pick a device or "All" → `share` Msg.
  Quick Settings tile "Send clipboard" (opens a transparent activity to read the clipboard, then finishes).

### PC accessories (v3, 2026-11-04)

- **What a PC lists** (`Status.accessories`, refreshed every 90 s, never on a request path): every Bluetooth device
  paired with it, connected or not — one read-only SetupAPI pass over the Bluetooth device class (`BTHENUM\`,
  `BTHLE\`, `BTHLEDEVICE\` nodes; paired devices keep their nodes present). Nodes are joined by the MAC in their
  instance id; a device needs its `…\DEV_` node (lone service nodes are noise). The BLE half of a dual-mode device that
  pairs under its own address with the same name ("Buds" / "LE-Buds") folds into the classic one. Names lose Windows'
  service suffixes (" Hands-Free AG", " Stereo", " Avrcp Transport", " LE", "LE-").
- **Kind**: name words first (buds → earbuds, WH-/headset → headphones, keys → keyboard, MX/mouse, controller/xbox/
  dualsense, speaker/JBL, tile/airtag/smarttag → tag, watch), else the classic Class of Device (`DEVPKEY` {2BD67D8B…},10:
  phone, headset/headphones, loudspeaker, keyboard/mouse/gamepad, wristwatch), else the BLE appearance
  (PKEY_Devices_Aep_Bluetooth_Le_Appearance {995EF0B0…},1: phone, watch, tag/keyring, HID keyboard/mouse/gamepad, audio
  sink → speaker, wearable audio → earbuds/headphones), else its services (HFP AG / PBAP / MAP → phone, A2DP sink /
  Hands-Free → headphones), else `other`.
- **battery** only while connected; **lastConnected** = the last 90 s scan that saw it connected, or Windows'
  last connected time (PKEY_DeviceInterface_Bluetooth_LastConnectedTime {2BD67D8B…},11) when newer; **location** (laptops
  with config `location` on): where the laptop was when it dropped (its fix or a nearby phone's, ≤ 10 min old; else
  one fresh Windows fix), source `disconnect`, only while disconnected. Both are kept in `%APPDATA%\Orbit\accessories.json`
  (written on a disconnect, entries of devices unpaired for 180 days dropped).
- **ring:true** when connected and one of this PC's active, pickable render endpoints (no Hands-Free, no virtual cable)
  belongs to it: the endpoint's PnP devnode carries the device's address, or its `PKEY_Device_ContainerId` equals the
  device's `DEVPKEY_Device_ContainerId` (never the built-in-device container `{00000000-0000-0000-FFFF-FFFFFFFFFFFF}`).
- **Ring**: `ring` with `target` = one of this PC's accessories plays a find tone on that endpoint only (WASAPI shared
  mode, 16 kHz mono PCM with AUTOCONVERTPCM): three rising beeps (2.0 / 2.5 / 3.15 kHz, 150 ms, 60 ms apart, 6 ms
  raised-cosine edges) then 650 ms quiet, looped; level ramps from ≈ -24 dBFS to ≈ -8 dBFS over 12 s; at most 30 s,
  `ring_stop` with the same target ends it. The default output, endpoint volume and mute are never touched. Without a
  target the PC rings itself as before.
- **Routing**: `POST /api/devices/acc:bt:…/action {"action":"ring"}` on the accessory's own PC rings at once and answers
  `200`, or `409 {"error":"WH-1000XM5 isn't connected to this PC as a speaker"}`; any other agent or phone sends the
  `ring` Msg to the accessory id and delivery re-targets it to the parent agent (section 10) — the same path as a
  phone's accessories. `ring_stop` is accepted for this PC's accessories even after they lost `ring`.
- **No left-behind** for PC accessories (the phone keeps its own alerts); UIs show "Last connected 10:42 · this PC"
  and, when known, a map link.
- **Not listed**: the user's own Orbit phones (section 3), wired USB devices.

## 13. Wear additions — removed

The watch app's messages (`/orbit/ring`, `/orbit/find-phone`, `/orbit/quick`, watch left-behind) were dropped with
the Wear OS app on 2026-11-04.

## 14. SMS, calls, audio (v1.2)

Control travels as `Msg`s over Tailscale (section 10). **Calls always stay on the phone**: a PC (or a second
phone) shows the call and can answer, decline, hang up or dial, but the call is always carried by the calling phone.

### Messages

| type | body | direction | receiver does |
|---|---|---|---|
| `sms` | `{threadId, address, name?, body, time, inbound}` | phone → `*` on every received/sent SMS | agent: store in that phone's cache, toast for inbound; phones: nothing (notification sync covers it) |
| `sms_sync` | `{threads:[{threadId, address, name?, messages:[{body,time,inbound}]}]}` (≤ 40 threads × last 30 msgs, newest first) | phone → agent that asked | agent: replace that phone's cache |
| `sms_request` | `{}` | agent → phone | phone: reply `sms_sync` to `from` |
| `sms_send` | `{requestId, address, body}` | anyone → phone | phone: SmsManager (multipart), then `sms` (outbound) or `alert` on failure |
| `call` | `{callId, state:"ringing"\|"offhook"\|"idle", number?, name?, incoming, time}` | phone → `*` on every state change | agent: toast with Answer on phone/Decline while ringing, call bar in dashboard; phone: notification with Answer/Decline |
| `call_action` | `{callId?, action:"answer"\|"decline"\|"hangup"\|"dial", number?}` | anyone → phone | phone: `TelecomManager.acceptRingingCall` / `endCall` / `placeCall(tel:)` |

Phone `Report` adds `"btName"` (its Bluetooth name, used to tell whether the phone is connected to a PC over
Bluetooth) and `"telephony": true` when it can do SMS/calls. Its Device then
lists actions `call` and `sms` (client-side meaning: open dialer / messages UI).

### Agent endpoints

| Method & path | Auth | Purpose |
|---|---|---|
| `GET /api/sms/{phoneId}` | key | `{"threads":[…], "syncedAt"}` from the in-memory cache; if empty or older than 10 min, also sends `sms_request` (client polls again) |
| `POST /api/sms/{phoneId}` | key | `{address, body}` → sends `sms_send` to that phone |
| `GET /api/calls` | key | `{"calls":[{phoneId, phoneName, callId, state, number, name, incoming, since}]}` active/ringing calls |
| `POST /api/calls/{phoneId}/answer` | key | no body; sends `call_action answer`: the call is answered on the phone and its audio stays there. `409` when the phone has no call (any more): a late toast / popup click opens nothing |
| `POST /api/calls/{phoneId}/{decline\|hangup}` | key | relays `call_action` |
| `POST /api/calls/{phoneId}/dial` | key | `{"number"}` → `call_action dial`; the call starts on the phone |
| `GET /api/audio` | key | `{"groups":[{"id","name","devices":[{"id","name","flow":"render"\|"capture","default","defaultComm"}]}]}` — endpoints grouped by physical device (container id) |
| `PUT /api/audio/default` | key | `{"id"}` → make it the Windows default (console + communications) |

**Call popup (Windows app).** Incoming ringing calls also show in a native topmost card at the bottom-right of the
primary work area, above the taskbar, that does not take the focus: caller (contact name, else number), "Incoming call
· <phone>", Answer on phone / Decline, and × to hide it for that call. Answered or ended, it closes. Several calls stack. Its buttons run the same flow as the endpoints above (origin `local`, paired
phones with the `call` action only). While the popup shows a call, that call gets no toast; the toast is the fallback
when the popup can't be created. The popup is hidden from screen capture, like the share banner (19.6).

## 15. Clipboard sync, screen control, app lock (v1.3)

### Automatic clipboard sync
- Reuses `clipboard` Msg; body adds `"auto": true` and `"hash"` (hex sha256 of the text). Text only, ≤ 1 MB, to `*`.
  Images: section 41 (v4.9, a reference to a staged PNG, `hash` = its pixel key).
- Sender: on local clipboard change (debounce 300 ms) send unless the text's hash equals the last hash this device
  *received* or *sent* (echo suppression). Skip sensitive clips: Windows formats `ExcludeClipboardContentFromMonitorProcessing`,
  `Clipboard Viewer Ignore`, or `CanIncludeInClipboardHistory` = 0; Android `ClipDescription.EXTRA_IS_SENSITIVE`.
- Receiver of an `auto` clip: set the clipboard silently (no toast), remember its hash.
- Toggles: agent config `"clipboardSync": true`; phone setting "Clipboard sync" (default on).
- Windows: `AddClipboardFormatListener` on a message-only window.
- Android: incoming always works. Outgoing: automatically while any Orbit UI is visible; in the background Android 10+
  blocks reading, so a "Send clipboard" button on the ongoing notification + the QS tile. (The old "Automatic in
  background (advanced)" mode, which needed `adb shell pm grant … READ_LOGS` and "Display over other apps", was
  removed in Orbit 3.)

### Screen control (control a PC from a phone or from another PC's dashboard)
- Agent config `"screen": true`; when on, agents list action `screen`.
- `GET /api/screen/info` (key) → `{"enabled":true,"monitors":[{"index":0,"width":2560,"height":1440,"primary":true}]}`
- `GET /api/screen/stream?monitor=0&fps=10&scale=0.5&q=60` (key) → `multipart/x-mixed-replace; boundary=frame`,
  each part `Content-Type: image/jpeg`. fps 1–20, scale 0.2–1, q 30–90. Header `X-Orbit-From: <name>` from the viewer;
  the agent toasts "<name> is viewing this screen" on session start and shows "Screen shared" in the tray tooltip
  while any stream is open. Max 2 concurrent streams. Frames skipped when unchanged.
- `POST /api/screen/input` (key) `{"monitor":0,"events":[…]}`; events:
  `{"t":"move","x":0.5,"y":0.5}` (0..1 of the monitor) · `{"t":"rel","dx":12,"dy":-4}` · `{"t":"down"|"up","b":"left"|"right"|"middle"}`
  · `{"t":"click","b":"left","n":1|2}` · `{"t":"scroll","dy":-3,"dx":0}` · `{"t":"text","s":"héllo"}` (unicode SendInput)
  · `{"t":"key","k":"enter"|"backspace"|"esc"|"tab"|"win"|"up"|"down"|"left"|"right"|"ctrl+c"|"alt+tab"|…}`.
- Dashboard proxy (to view another PC): `GET /api/devices/{id}/screen/stream`, `POST /api/devices/{id}/screen/input`,
  `GET /api/devices/{id}/screen/info` → forwarded to that agent with the same key.
- Phone UI: full-screen viewer (pinch zoom, tap = click, long-press = right click, two-finger drag = scroll,
  keyboard button for text/keys) and a "Touchpad" mode (relative moves, no video — cheap on battery/data).
- Controlling a phone from a PC: section 24 (over ADB, v3.7).
- More input events (v2.1): `{"t":"keydown"|"keyup","k":"ctrl"}` hold / release keys (combos allowed; keys still
  held when the session ends are released by the agent) · `{"t":"paste","s":"…"}` (≤ 1 MB): the agent puts the text on
  its clipboard (not synced back out) and presses Ctrl+V, so editors get it in one piece. `/screen/input` bodies may be
  2 MB. Key names add US-layout OEM keys: `backquote` `` ` ``, `slash` `/`, `backslash` `\`, `bracketleft` `[`,
  `bracketright` `]`, `semicolon` `;`, `quote` `'`.
- Remote mic (v2.1): `GET /api/screen/info` adds `"mic"`: the name of a virtual cable render endpoint
  (VB-CABLE "CABLE Input", VoiceMeeter, …) or `""`. `POST /api/screen/mic?session=…` (screen_control, a control
  session with an open stream), `Content-Type: audio/L16; rate=16000; channels=1`, body = 16 kHz mono PCM16LE,
  streamed (chunked). The agent answers `200 {"ok":true,"mic":"<cable>"}` at once (full duplex) and plays the audio
  into the cable until the body ends or the session ends; apps on that PC use the cable's capture side ("CABLE Output")
  as their microphone. `409` = no virtual cable. The banner adds "· their mic is on".
  Dashboard (local): `POST /api/devices/{id}/screen/mic?session=…` `{"mic"?: capture endpoint id}` captures this PC's
  default recording device and uploads it → `{"on":true,"mic":"<name>"}`; `GET` → `{"on","mic"?,"error"}`; `DELETE` stops.

### App lock (optional)
- Android: setting "Lock Orbit" (default off): `BiometricPrompt` with `BIOMETRIC_STRONG | DEVICE_CREDENTIAL`
  (fingerprint, face or phone PIN) when the app opens (re-lock after 1 min in background). Sub-option "Also for
  power actions & screen control": widget/notification-triggered destructive actions open a small auth activity first.
- Windows dashboard: config `"lock": {"mode":"off"|"hello"|"pin", "pinHash":"pbkdf2-sha256$iter$salt$hash"}`.
  When not `off`, `GET /` does **not** inject the key; the dashboard shows a lock screen and calls
  `POST /api/app/unlock` (loopback + Host check only, no key) `{"pin":"1234"}` or `{"hello":true}` (Windows Hello via
  `UserConsentVerifier`, falls back to PIN when unavailable) → `{"key":"…"}`. 5 failed PINs → 30 s lockout.
  Dashboard re-locks after 5 min hidden. `PUT /api/app/lock` (key 🔒) `{"mode","pin?"}` sets it (PIN 4–8 digits).

Notes (v1.3 as built): `X-Orbit-From` is percent-encoded UTF-8 (agent accepts plain too). Each MJPEG part carries
`Content-Length`; a repeat frame is sent at least every 3 s. Scroll `dy` > 0 = wheel up. Screen off → `403`, third
viewer → `429`, info `{"enabled":false,"monitors":[]}`. When the dashboard is locked the boot JSON carries
`"lock":"pin"|"hello"` instead of `key`; `/api/app/unlock` also requires `Content-Type: application/json` and a matching `Origin`.

## 16. Scenes, timers, keep-awake, volume, charge limit, walk-away lock (v1.4)

- **Scenes**: agent config `"scenes":[{"id":"s:1a2b","name":"Goodnight","icon":"moon","steps":[{"deviceId":"…","action":"shutdown","delaySec":60}]}]`.
  `GET /api/scenes` (key) → `{"scenes":[…]}` merged from every online agent (dedupe by id, newest wins; another
  agent's scene with a step whose action this agent doesn't know is left out);
  `PUT /api/scenes` (key 🔒) replaces this agent's list; `POST /api/scenes/{id}/run` (key) → runs steps in order
  through the existing device-action routing (wake included), result `{"ok":true,"results":[{"deviceId","ok","message"}]}`.
  Destructive steps need the client's usual confirm on the scene as a whole. Phone app and widget list scenes;
  tray "Scenes" submenu.
- **Sleep timer**: UI only — `shutdown`/`sleep`… with `delaySec` (existing). Sleep/hibernate with delay: agent schedules
  internally (cancellable by `cancel`). `Status.pending` = `{"action","at"}` when a delayed action is scheduled.
- **Keep awake**: actions `keep_awake_on` / `keep_awake_off` (SetThreadExecutionState ES_CONTINUOUS|ES_SYSTEM_REQUIRED|
  ES_DISPLAY_REQUIRED on a dedicated thread; not persisted across restarts). `Status.keepAwake` bool.
- **Volume**: `POST /api/action {"action":"volume_set","value":0..100}`, `mute_on`/`mute_off` (IAudioEndpointVolume on the
  default render endpoint). `Status.volume` = `{"level":40,"muted":false}`. Device actions list them.
- **Charge limit** (phone): per device (phones, laptops) optional limit 50–100 %; when a charging device reaches it →
  notification "Unplug Pixel 8 — 80 %" once per charge session. Laptops' own Orbit also toasts it.
- **Walk-away lock** (agent, opt-in): config `"walkAwayLock":{"enabled":false,"btName":"<phone BT name>","graceSec":60}`;
  when that Bluetooth device (paired to this PC) has been disconnected for `graceSec` after being connected, run `lock`.
  Settings picks the phone from paired BT devices.

## 17. Contacts & recent calls (v1.5)

| type | body | direction |
|---|---|---|
| `contacts_request` | `{}` | agent → phone |
| `contacts_sync` | `{contacts:[{id, name, starred, numbers:[{number, label}]}], recents:[{number, name?, type:"in"\|"out"\|"missed", time, durationSec}]}` (all contacts with a number, ≤ 3000; recents ≤ 50) | phone → agent that asked |

- Phone: needs READ_CONTACTS (+ READ_CALL_LOG for recents, already requested in "Calls & SMS"). Also pushes
  `contacts_sync` to `*` after a call ends (fresh recents) at most once a minute.
- Agent: memory-only cache per phone. `GET /api/contacts/{phoneId}?q=` (key) → `{"contacts":[…],"recents":[…],"syncedAt"}`;
  `q` filters by name/number (case/accents-insensitive, digits-only match for numbers). Empty or older than 30 min →
  also sends `contacts_request` (client polls again).
- Dashboard: in the phone panel and the call bar area a "Contacts" view: search box (type-to-filter), Favourites,
  Recents (missed in red), all contacts A–Z; each row → Call (PC/phone audio, as in section 14) and Message.
  SMS threads show contact names from this cache.

## 18. Power saver button (v1.5)

Actions `power_saver_on` / `power_saver_off` on agents; `Status.powerSaver` bool → Device `powerSaver`.
- On: remember current scheme GUID, overlay (power mode) and energy-saver values in `%APPDATA%\Orbit\powersave.json`;
  then `PowerSetActiveScheme(Power saver a1841308-3541-4fab-bc81-f71556f20b4a)` if that plan exists (else keep the
  current plan); `PowerSetActiveOverlayScheme(Best power efficiency 961cc777-2547-4f9d-8174-7d86181b8a7a)`;
  Energy saver always on: set the energy-saver battery threshold (subgroup `de830923-a562-41af-a086-e3a2c6bad2da`,
  setting `e69653ca-cf7f-4f05-aa73-cb833fa90ad4`) to 100 for DC, and the Windows 11 24H2 "energy saver on AC" policy
  if present, on the active scheme, then re-apply the scheme.
- Off: restore exactly the remembered values (delete the file). Survives restarts (state read from the file).
- No admin required (per-user power APIs); if a step fails, apply the rest and report which parts failed in `message`.
- Clients: toggle on PC panels (dashboard, phone device sheet), available as a scene step.

Notes (v1.4 as built): `GET /api/bluetooth` (key 🔒) lists this PC's paired BT devices (walk-away picker); agents fetch
each other's own scenes with `GET /api/scenes?local=1`. Scenes carry `updatedAt`; icons `moon sun power film gamepad
briefcase home coffee`; a step's `delaySec` is that action's own delay. Run results add `name`, `message`, per-step
`action`. Only one delayed action can be pending (a new one replaces it); `delaySec` also applies to sleep and lock.
`PUT /api/config` accepts `chargeLimit` and `walkAwayLock`.

## 19. Security v2 (supersedes sections 2, 4.3, 6, 10, 14, 15 wherever they conflict)

The shared network key is **removed**. Every device pairs with every PC it talks to and gets its own token.
Existing installs must re-pair once.

### 19.1 Identity
- **Tailscale WhoIs** on every non-loopback connection: `tailscale whois --json <ip>` (cache per IP 10 min, drop on
  error). Accept only nodes owned by the same login as this PC's Tailscale user, not tagged (unless config
  `trustTags:[…]`), not shared-in. Everything else: `403` before any other handling (including `/api/ping`, `/`).
- **Listen** only on 127.0.0.1 and this PC's Tailscale IPs (re-bind when they change: checked every 30 s, every 5 s
  until one is bound, and at once when the tailnet-range addresses on this PC's interfaces change, which asks
  Tailscale again; a listener whose `accept` failed, or that doesn't take a TCP connection from this PC itself on
  two tries, is closed and bound again) with
  `SO_EXCLUSIVEADDRUSE`; additionally require the connection's local address to be one of those. `allowLan` removed.
  Demo mode binds 127.0.0.1 only.

### 19.2 Pairing
- PC dashboard → "Pair a device" → one-time code (8 chars, Crockford base32, 5 min, single use; 5 wrong tries per source address lock that address
  out of the code, 20 wrong tries in total burn it — one device on the network can't burn the code the user is typing) shown
  as QR `orbit://pair?v=2&id=<agentId>&name=<n>&host=<tailscale IPv4>&port=<p>&code=<code>` + the code as text.
- Phone: scans → confirm dialog "Pair with Desk PC (100.x.y.z)?" → `POST /api/pair`
  `{"code","id","name","kind","os","token"?}` (no auth; WhoIs must pass; 5/min per IP).
  Agent stores a device record `{id, name, kind, nodeId (WhoIs StableID), tokenHash (sha256), perms, pairedAt}`
  and replies `{"token","agentId","agentName"}` (token = 32 random bytes, base64url). Toast "Pixel 8 paired".
- PC ↔ PC: PC B's dashboard lists Orbit agents found on the tailnet (WhoIs-verified) with "Pair"; the user types the code
  shown on PC A; B sends `POST A/api/pair` including `"token"` = a token B minted for A (B stores A's record), A
  replies with its token for B → mutual in one step.
- Deep links never pair silently; hosts outside the tailnet ranges are refused.
- Re-pairing (Android): a code for a PC id this phone is already paired with replaces its token and key only after
  an explicit "Replace pairing for <name>?" dialog that lists the old and new address and key fingerprint, and only
  from the in-app QR scanner or manual entry. An `orbit://pair` link from another app for an already-paired id is
  refused ("scan its code in Orbit"), and while any pairing dialog is open such a link is ignored (it never replaces
  the dialog). Manual entry takes the id from `/api/ping` and refuses a blank or > 64-character one; an answer to
  `POST /api/pair` naming an already-paired id is stored only when the user confirmed "Replace pairing" for that id.
  A code without a Tailscale host (home-network pairing) keeps the stored one.

### 19.3 Requests
- Clients (Android) send anything to a tailnet address — token requests, `/api/ping`, `/api/pair` — only bound to the
  phone's Tailscale network: a network with the VPN transport whose own addresses include 100.64.0.0/10 or
  fd7a:115c:a1e0::/48 (socket and MagicDNS lookup both on it). A 100.64/10 address on Wi-Fi or cellular (carrier
  CGNAT, a hostile hotspot) does not count. No such network → the Tailscale step fails as unreachable and the next
  transport is tried; the token never goes over a network that is neither that VPN nor the pinned home-network TLS
  channel (or bonded Bluetooth, 20.2).
- `Authorization: Bearer <device token>`; the agent looks up the record by token hash **and** requires the WhoIs StableID of
  the remote IP to equal the record's `nodeId`. Failure → 401 after 250 ms; per-IP limit 10 failures/min, toast after
  10 failures. The authenticated peer `{deviceId, name, kind, perms, local}` is attached to the request context.
- Outgoing tokens (this PC → other agents) are stored DPAPI-encrypted (user scope); incoming only as hashes. Config and
  data move to `%LOCALAPPDATA%\Orbit` (migrated once from `%APPDATA%`).
- `from` / `fromName` of every Msg posted directly are **set by the agent** from the peer. Msgs relayed by a paired
  agent (perm `relay`) keep their `from`, but the receiving agent sets `origin:"remote"` and `relayedBy` = the
  authenticated relaying PC (any client-sent `relayedBy` is dropped). A PC can't relay as a PC the agent knows
  (paired or on the tailnet) → 403. Phones never apply PC trust (telephony without asking, media control, clipboard
  sync …) to the `from` of a message with `relayedBy` ≠ `from`. `origin` = `"local"` only when created by the local
  dashboard session of a PC (the user is at that PC), else `"remote"`.
- `GET /api/inbox` takes no `device` parameter: it is the peer's own inbox. Only paired phones have inboxes.
- Client timestamps are clamped to receipt time ± 5 min. Scenes are accepted only from the agent that owns them,
  `updatedAt` clamped to now.

### 19.4 Local dashboard
- No key in the page. The agent opens the window at `http://127.0.0.1:<port>/#launch=<one-time token, 60 s>`;
  the page calls `POST /api/app/session {"launch"}` → `Set-Cookie: orbit_session=…; HttpOnly; SameSite=Strict; Path=/`
  (12 h, cleared on lock). Session creation also requires that the loopback peer process runs as the same Windows user
  (GetExtendedTcpTable → PID → token SID). Local session = all permissions, `origin:"local"`.
- "This PC" (local session, `local` routes, `/` and the dashboard files) means a loopback source on the plain
  listener only: requests over the home network or Bluetooth transports never count, whatever address they claim.
- Browser access from other devices is removed. Second-launch "show" and installer "quit" use a named pipe
  `\\.\pipe\orbit-<userSID>` with a current-user-only DACL instead of HTTP. The agent creates its first instance
  with `FILE_FLAG_FIRST_PIPE_INSTANCE` (a name someone else took first is logged, not shared), and a client sends
  nothing until `GetNamedPipeServerProcessId` → process token shows the server runs as the same user.
- App lock: PIN ≥ 6 digits; failed attempts back off exponentially (persisted); in Hello mode the PIN is accepted only
  when Hello is unavailable; relock after 5 min idle or hidden (input in any Orbit window counts: the windows share the
  last input time through localStorage, since a relock locks every session).
- WebView2: only navigations to the dashboard origin; new windows denied (external links go through `/api/app/open`);
  no context menu, autofill, host objects or devtools in release; ignore `WEBVIEW2_*` env overrides;
  `SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32)` at start.

### 19.5 Permissions (per paired device, editable in the dashboard; values allow | ask | deny)
`power, media, ring, wake, notify, clipboard, files, telephony, location, scenes, relay, screen_view, screen_control`.
Defaults: phones → allow, except `screen_view`/`screen_control` = ask, `relay` = deny. PCs → allow, except
`screen_*` = ask. `ask` = consent prompt on the PC (topmost dialog, 30 s, default Deny, "Always allow this device").
Every route checks its permission; local session bypasses.
- A consent prompt covers one request: a second request with a different detail (another action, command or port)
  gets its own prompt, also while the first is still open. A device has at most 3 prompts waiting (shown or queued);
  a request past that is refused at once.
- `location`: without it (allow; `ask` never prompts here) `GET /api/devices`, `GET /api/status`, the hello snapshot
  and the `devices` event carry no `location` at all (phones, this laptop, accessories' last-seen place). Clients
  must treat `location` as optional.
- `scenes` starts a scene; each step also needs the permission its action needs on `POST /api/action` (an `ask`
  prompt names the scene; each permission is asked once per run). Without it the whole scene is refused (403)
  before any step runs.
- A message one phone sends to `"*"` reaches another phone's inbox only if that phone holds the message's
  permission here (`telephony` for `sms`/`call`, `notify` for notifications and alerts…). A PC's own broadcasts
  (agent alerts, timers, focus, sync) and a message addressed to the phone are not filtered.

### 19.6 Feature hardening
- **Screen**: `POST /api/screen/session {"monitor","control"}` → consent per perm → `{"session"}`; stream and input
  require `?session=`; input without an active stream is rejected; session ends with the stream (60 s idle).
  Topmost banner "Screen shared with <device> · Open Orbit · Stop" while any session is active (Open Orbit shows the
  dashboard, Windows). Viewer name = paired device name.
- **Files**: write `Zone.Identifier` (ZoneId=3); strip Unicode Cf/bidi characters; reserved names checked on the first
  dot segment (+ `CONIN$`, `CONOUT$`); dangerous extensions (exe, msi, bat, cmd, ps1, vbs, js, jse, hta, scr, lnk, url,
  library-ms, searchConnector-ms, reg, dll, cpl, msc, jar, appx, msix; as built also theme, themepack, rdp, inf, xll,
  diagcab, jnlp and the like, macOS command/terminal/app/workflow/scpt, Linux desktop/sh/AppImage/deb/rpm: the
  list is `dangerousExt` in files.go) get `.download` appended; quotas: per device 16 GB
  per 2 h, total 32 GB (1 GB and 4 GB before 4.9, when files were ≤ 512 MB), keep ≥ 2 GB free. At most 4 uploads (`POST /api/files`) per device at once (→ 429; the local
  session has no cap); an upload must average ≥ 16 KB/s after its first 20 s and no read may stall > 20 s (→ 408),
  like phone screenshots — a stalled upload can't hold its slot for the 2 h transfer deadline.
- **Links**: never auto-open; toast/notification with an Open button; PC refuses loopback/private/link-local hosts;
  phone accepts only http(s), without URI grant flags.
- **Clipboard**: sync only between paired devices with `clipboard`; check privacy formats while the clipboard is open,
  honour `CanUploadToCloudClipboard`=0; remote clips have trailing newlines stripped.
- **Telephony** (phone side): `sms_send` and `call_action dial/answer` run without asking only if `origin` is `local`
  and the sender is a paired PC; otherwise the phone asks (full-screen confirm). Numbers: digits and leading `+`
  only (no `*`/`#`). `sms_request`/`contacts_request` answered only for paired PCs. SMS/notification bodies matching
  one-time-code patterns are redacted unless "Forward one-time codes" is on (default off). `notification_dismiss` only for
  keys this phone sent in the last 24 h, never for system/security/banking apps.
- **Audio routes** (`/api/audio/*` writes) local-only, IDs must be enumerated endpoints — except
  `PUT /api/audio/output` (22.3, perm media) so a phone can switch a PC's speakers.
- **Toasts / mirrored notifications**: title always prefixed with the authenticated device name.
- **Caps**: ≤ 32 paired devices; inbox 8 MB per phone, 64 MB total; SMS/contacts caches only for paired phones;
  a mirrored notification keeps ≤ 4 KB of title and ≤ 4 KB of text (UTF-8 safe; app name ≤ 256 B), and the
  one-time-code search runs on at most that (linear time);
  logs never contain tokens, numbers or message text.
- Transport: plain HTTP only ever travels inside WireGuard (tailnet IPs + loopback) or, when the user turns Bluetooth on,
  over encrypted RFCOMM links to bonded devices; the optional home network transport is TLS 1.3 with a pinned key (20).

### 19.7 Endpoints as built
Auth column: **open** = no token (WhoIs gate still applies off-loopback); **dev(perm)** = device token pinned to its
node, or the local session; **local** = dashboard session cookie on this PC only. Errors are `{"error"}`;
401 = bad/revoked token (after 250 ms), 403 = WhoIs refused / permission denied / not local, 429 = rate limited.

Pairing and devices (dashboard: local):
- `POST /api/pair/code` → `{"code","display":"ABCD-EFGH","uri","qr":"data:image/png;base64,…","expiresAt","host","dns","port"}`
  (replaces any previous code; 503 without Tailscale). `DELETE /api/pair/code` cancels it.
- `GET /api/paired` → `{"devices":[{"id","name","kind","os","nodeId","host","agent","mutual","perms":{perm:decision},
  "pairedAt","lastSeen"?}],"max":32,"perms":[…all perm names in order]}`. Never tokens or hashes.
- `PATCH /api/paired/{id}` `{"name"?, "perms"?: {perm: "allow"|"ask"|"deny"}}` → the device as above. `perms` may
  name one permission (Settings → Permissions); the others keep their values.
- `GET /api/os/perms` → `{"perms":[{"id":"accessibility"|"screen"|"mic"|"notifications","label","why","granted"}]}`:
  this computer's OS privacy permissions (macOS Accessibility, Screen Recording; Windows microphone access for desktop
  apps, notifications (4.1.7); `[]` elsewhere). Checking never prompts.
  `POST /api/os/perms/{id}/open` opens its System Settings / Settings page (404 for an unknown id or elsewhere).
- `DELETE /api/paired/{id}` → `{"ok":true}`; its token stops at once; a phone's report, inbox and caches are dropped.
- `GET /api/pair/agents` → `{"agents":[{"id","name","kind","os","version","host","port","online"}]}` (agents found
  on the tailnet that this PC holds no token for).
- `POST /api/pair/agent` `{"id","code"}` → mutual pairing with that agent (B → `POST A/api/pair` with its token) →
  the new device as above. 401 wrong/expired code, 409 full, 502 unreachable.

Pairing (the other device: open, WhoIs must pass, 5/min per IP, loopback refused):
- `POST /api/pair` `{"code","id","name","kind":"phone|tablet|watch|pc|laptop|server","os","token"?,"port"?}` →
  `{"token","agentId","agentName"}`. `token`/`port` only from PCs (the token this agent then uses towards them).
  Codes are case-insensitive, `-`/spaces ignored, O→0, I/L→1. 401 wrong/expired/used code (5 wrong tries lock the
  source address out of it, 20 in total burn it),
  409 = 32 devices already; re-pairing the same node replaces its old record. `id` is `[A-Za-z0-9_-]{1,64}`
  (not `__proto__`/`constructor`/`prototype`, not this agent's id; 400 otherwise); 409 when a paired device of the
  other kind (phone vs PC) already has it, when its record is pinned to another Tailscale node, or when a known
  agent of the other kind uses it.

Local session: `POST /api/app/session {"launch"}` (open, loopback + same Windows user) → cookie `orbit_session`,
`{"ok","locked","lock"}`. Boot JSON in `index.html`: `{"id","port","version","lock"?,"mustChangePin"?}`.
`POST /api/app/relock`, `POST /api/app/unlock`, `POST /api/app/hello` accept a locked session.

Permission per route (local session: everything):
- none (any paired device): `GET /api/status`, `GET /api/devices`. Open: `GET /api/ping`, `GET /health`.
- `POST /api/action`: power (shutdown…cancel, keep-awake, saver, `custom:*`), media (volume/mute/playback),
  ring (`ring`, `ring_stop`). `POST /api/devices/{id}/action`: same for this PC, wake (magic packet), ring
  (phones/accessories), relay (forwarded to another agent).
- wake: `POST /api/wol`. scenes: `GET /api/scenes`, `POST /api/scenes/{id}/run` (devices: this agent's own scenes only).
- notify: `GET /api/notifications`. files: `POST /api/files`, `GET /api/files/{id}`. media: `GET /api/audio`.
- telephony (paired PCs only, not phones or watches — 403): `GET|POST /api/sms/{phoneId}`, `GET /api/contacts/{phoneId}`,
  `GET /api/calls`, `POST /api/calls/{phoneId}/{action}`.
- screen_view / screen_control: `POST /api/screen/session`, `GET /api/screen/info|stream`, `POST /api/screen/input`.
- `POST /api/msg`: per type — ring/ring_stop → ring; clipboard → clipboard; share file → files, text → clipboard,
  url → notify; sms*/call*/contacts* → telephony; anything else → notify. A PC posting a `from` other than itself
  needs relay. `POST /api/report` and `GET /api/inbox[?wait=s]`: paired phones only, about/for themselves.
- local only: `GET|PUT /api/config` (`trustTags` editable; `key`/`allowLan` gone), `PATCH /api/devices/{id}`,
  `POST /api/devices/manual`, `DELETE /api/devices/manual/{id}`, `PUT /api/scenes`, `GET /api/bluetooth`,
  `DELETE /api/notifications[/{id}]`, `POST /api/notifications/{id}/action` (41), `POST /api/clipboard`, `POST /api/app/open`, `PUT /api/app/lock`,
  `PUT /api/audio/default` (enumerated endpoint ids only), `/api/devices/{id}/screen/*`, all pairing endpoints,
  `GET /api/connections` (transport state, 20), `GET /api/bluetooth/diag` (Bluetooth diagnostics, 20.2), `POST /api/app/window {"mode":"screen"|"normal"}` (viewer enlarges the window / restores it),
  `GET /api/screen/shares` → `{"shares":[{"device","name","control","streaming"}]}` (other devices holding a screen
  session here; dashboard banner) and `DELETE /api/screen/shares` (= the native banner's Stop),
  `POST /api/notifications/seen {"time"}` (10), `POST /api/app/intent` → `{"open":"notifs"|"screen"|"device:<id>"|""}` (what the
  window shows next, read once: the tray's "Notifications", a notification toast click and the Jump List (23) set it
  and show the window; it expires after 1 min; the page reads it when it starts and whenever it gets the focus).
- Removed: `GET /api/pair` (v1 QR with key), `POST /api/app/show`, `POST /api/app/quit` (named pipe
  `\\.\pipe\orbit-<SID>`: one line `show` / `quit` / `task <name>` (23) → `ok`).

## 20. Connections: Tailscale, home network, Bluetooth (v2.2)

A phone reaches a PC over one of three transports. Same HTTP API, same device tokens and permissions on all of them.
PC ↔ PC traffic (registry, relay, screen proxy) stays Tailscale-only.

| Transport | Default | Encryption | Who gets in |
|---|---|---|---|
| Tailscale | always on | WireGuard | token pinned to the WhoIs node (19.3) |
| Home network | off | TLS 1.3, server key pinned at pairing | paired token, private source IP, trusted network only |
| Bluetooth | on (v2.7; PC: when it has a radio, phone: with the Nearby devices permission) | Bluetooth link encryption (bonded devices only) | paired token over RFCOMM |

Tailscale stays the recommended path: the dashboard and the phone say so next to the other two switches.

### 20.1 Home network (LAN)
- Agent config `"lan": {"enabled": false, "port": 17801, "networks": ["Home-WiFi"], "anyNetwork": false}`.
  `networks` = trusted network names (Windows: Wi-Fi SSID, or the network profile name for Ethernet; macOS / Linux:
  the gateway identity below; at most 16, each at most 96 characters). The LAN listener
  runs only while `enabled` and (`anyNetwork` or the PC's active network is in `networks`); it is re-checked every
  10 s and closed as soon as the PC joins another network. `anyNetwork` is shown as "Any network (not recommended)".
- Trust is judged **per adapter**: each connected physical Ethernet / Wi-Fi adapter is named on its own — Wi-Fi by
  its SSID, Ethernet by the network profile Windows identified on it (`IP_ADAPTER_ADDRESSES.NetworkGuid` →
  `HKLM\…\NetworkList\Profiles\{guid}\ProfileName`, e.g. "Network 2"; `"Ethernet {<guid>}"` when the profile
  can't be read or is the generic "Unidentified network"; an adapter with no default gateway is never trusted, since
  every gateway-less network shares that generic profile; not yet identified = untrusted). "Unidentified network" is never trusted
  (`PUT /api/config` refuses it in `lan.networks`). A PC on a trusted Wi-Fi and an untrusted cable at once serves on
  the Wi-Fi's address only. `GET /api/connections` reports the preferred adapter's name as `network`.
- **macOS / Linux (4.9+)**: there is no network profile, and an interface name (`en0`, `wlan0`) is the same on every
  network the laptop joins. Each adapter's network is named after its **default gateway's MAC address and its
  subnet**: `"<SSID> · gw 3c:84:6a:12:34:56 · 192.168.1.0/24"`, or `"gw 3c:84:6a:12:34:56 · 192.168.1.0/24"` when
  the OS doesn't give the Wi-Fi name (macOS 14.4+ without location access). The SSID is a label only: an entry
  matches an adapter whose name ends with the same `gw <mac> · <subnet>` part (MAC lowercase, subnet masked), so
  the same SSID on another router (a café, an evil twin) is another network. Sources, no extra permission: Linux
  `/proc/net/route` (each interface's default route with a gateway, lowest metric) and the neighbour cache
  `/proc/net/arp` (complete entries only); macOS `netstat -rn -f inet` (scoped default routes included) and
  `arp -an`, cached 15 s. An adapter without a default gateway (Docker / VM bridges, point-to-point VPNs), or whose
  gateway's MAC isn't in the neighbour cache yet, is unnamed: never trusted. Spoofing the home router's MAC and
  subnet elsewhere gets an attacker only the pinned-TLS, token-protected endpoint, as on the home network itself.
- **Migration from interface names (macOS / Linux)**: versions before 4.9 stored the interface name. Such an entry
  (any entry without a `gw …` part) matches no network from 4.9 on, so the listener and discovery stay off until
  the user trusts the network again; it is never replaced silently, since `en0` never named a network.
  `GET /api/connections` lists them in `lan.legacy`; the dashboard's Settings → Connections then asks "Is this your
  home network?" for the current network (or, on no identified network, says to trust the home network again
  from there), and "Trust this network" sends `lan.networks` without the `legacy` entries plus the current name.
  The agent logs the old entries once per start.
- **Unauthenticated ping**: anyone on a trusted home network can reach the port. Over the home network and
  Bluetooth, `GET /api/ping` without a device token answers only `{"app":"orbit","proto":N,"id":"<agentId>"}`
  (the id is in the discovery answer already); the PC's name, kind, OS and version need a valid device token. Over
  Tailscale (WhoIs gate: the owner's own devices and trusted tags only) and on loopback the full answer is
  unchanged. Clients only test `app == "orbit"` there, and missing fields parse as empty.
- Older configs stored `"Ethernet"` for "any wired network". That entry is migrated the first time the LAN check
  runs while the PC is on a wired network with a real profile name: it is replaced by that name (the first wired
  network seen after the upgrade stays trusted, no other one does; a trust added meanwhile is kept). It is never
  migrated onto an `"Ethernet {<guid>}"` name, nor onto a macOS / Linux gateway name; until then it matches nothing
  (unless a profile really is named "Ethernet").
- Listener: HTTPS on `port` on each private address of the trusted adapters (RFC1918 IPv4, `fc00::/7`; never a
  wildcard, never Tailscale or loopback). TLS 1.3 only, no client certificates. Remote address must be private
  (RFC1918, `fc00::/7`, `fe80::/10`) or the connection is closed before the handshake. At most 64 connections at
  once, 6 per source address; a connection that has not carried a valid device token is closed 15 s after it
  opened (whatever it is doing) and as soon as it goes idle for 15 s (paired devices keep the 2 min keep-alive).
  Non-2xx answers on a home network or Bluetooth connection that never authenticated carry `Connection: close`.
- Server key: ECDSA P-256, self-signed, CN `Orbit <agentId>`, 20 years, created when LAN is first enabled; private key
  stored DPAPI-protected next to the config (`tls.key`, `tls.crt`). **Pin** = base64url without padding of
  SHA-256(certificate DER) (43 chars). Clients compare the pin, never the hostname or a CA.
- Requests: `Authorization: Bearer <device token>` exactly as 19.3 minus the WhoIs node check (there is no WhoIs off
  the tailnet). Failure limits per source IP as 19.3. Loopback-only (`local`) routes answer 403. A device paired over
  LAN has an empty `nodeId`; its first authenticated request over Tailscale pins the node (same-owner gate applies).
- Discovery: UDP port = `lan.port`, bound on each trusted adapter's address (Windows delivers an interface's
  broadcasts to a socket bound to its address; macOS / Linux bind the wildcard, and answer only sources inside a
trusted adapter's subnet). Client sends
  `{"orbit":"discover","v":1}` to `255.255.255.255` and its subnet broadcast; an agent with an active LAN listener
  answers a source inside a trusted adapter's subnet with
  `{"orbit":"here","v":1,"id":"<agentId>","port":17801,"pin":"<pin>"}` (unicast, ≤ 1 reply per source per second).
  Clients use answers only for agent ids they are paired with **and** whose pin equals the stored pin.

### 20.1a Everything on the home network (optional, `lan.full`)
- Config `"lan": {…, "full": true}` (PUT `/api/config` replaces `lan` whole; default off). Dashboard: Settings →
  Connections → "Everything on the home network", plus "Trust this network" for the current network when it isn't in
  `networks`.
- The home network listener then runs whenever the PC is on a **trusted** network (`networks`), also while it has
  Tailscale (without it, `lanAuto` starts the listener only on PCs without Tailscale). Switching it on counts as the
  user's OK for the firewall prompt, like `enabled`.
- A paired phone authenticated over the home network gets every permission its table has as `ask` as `allow` (no
  consent prompt: clipboard, power, files, screen, commands, bridge, mic, listen…). `deny` stays (relay stays denied
  for phones). Tailscale and Bluetooth requests keep the table as it is; PC tokens are still refused off Tailscale.
- `GET /api/connections` adds `lan.full`.
- The phone still needs its own "Home network" switch on (20.4) and the PC's pin, learnt over Tailscale or pairing.

### 20.2 Bluetooth (RFCOMM)
- Agent config `"bluetooth": {"enabled": true, "userSet": false}`. **On by default since v2.7.** Configs of older
  versions are migrated once at load: no `"bluetooth"` key, or one without `"userSet"` (versions 2.2–2.6 always
  wrote `{"enabled": false}` as their default, so that false can't be told from "never touched") → enabled, and the
  file is rewritten with `"userSet"`, so the migration never runs again. When it actually flipped an explicit
  `"enabled": false` to on it also stores `"notice": true`: the dashboard then shows a one-time pinned notice
  "Bluetooth connection is now on — phones can reach this PC over Bluetooth when Tailscale is off. Turn off in
  Settings → Connections." with Turn off / OK. `PUT /api/config {"bluetooth":{"enabled":b}}` (that notice, or
  dashboard Settings → Connections) stores the choice with `"userSet": true` and clears `notice`; a config that has
  `"userSet"` (either value) keeps its `enabled` as is.
- While on, the agent registers an RFCOMM service with UUID
  `4f726269-742d-4254-2d48-545450763031` ("Orbit-BT-HTTPv01") that requires an authenticated, encrypted link: only
  devices bonded with this PC in Windows Bluetooth settings can open it (the phone used for calls already is).
- Radio: every check (≤ 10 s, with the LAN check) reads the radio — present, switched on (Windows.Devices.Radios
  `Radio.GetRadiosAsync`, kind Bluetooth, state On) and its address (`BluetoothFindFirstRadio` /
  `BluetoothGetRadioInfo`). WinRT lists a switched-off radio too, so off is "radio_off", not "no_radio". When the
  WinRT query fails (it can time out), the previous answer is kept (no teardown of live links, no "no_radio" for a
  switched-off radio); before any answer a found radio counts as on, and none found is "error" (retried). No adapter
  → not listening ("no_radio"); radio switched off → the listener is closed ("radio_off", last known address kept) and opened again
  on the first check after the radio is back on; a changed radio address (another adapter) restarts the listener.
  Each state change is logged once: `bluetooth: serving RFCOMM (addr AA:BB:…)`, `bluetooth: not serving RFCOMM:
  <reason>`, `bluetooth: can't serve RFCOMM: <error> (retrying every 10s)`, `bluetooth: off (…)`, plus
  `bluetooth: link from <addr> opened / closed`.
- The agent remembers the Bluetooth address an authenticated RFCOMM request of a paired phone came from (config
  `devices[].btAddr`; the link is bonded and encrypted, so it is the phone's own address), so it knows which bonded
  Bluetooth device is that phone. Never learnt from unauthenticated requests or other transports.
- `GET /api/bluetooth/diag` (local only): `{enabled, radio:{present,on,addr,error}, state, listening, addr, error,
  links:{"<addr>":n}, bonded:[{name,addr,connected,orbit}], phones:[{name,btName,btAddr,lastBt}],
  recent:["<time> bluetooth: …"], text}` — `text` is the same as plain text for the
  dashboard's "Copy diagnostics"; it never contains tokens, keys, numbers or contacts. `bonded` = phones (major
  device class "phone") bonded with this PC in Windows; `recent` = the last 60 `bluetooth:` / `call:` / `audio:` log
  lines.
- Each RFCOMM connection carries plain HTTP/1.1 (keep-alive allowed), same API and tokens; token auth as 20.1 (no
  WhoIs). Failure limits per Bluetooth address. Loopback-only routes answer 403. At most 8 connections at once, 4
  per Bluetooth address; each request has 60 s to arrive and 90 s for its answer (file transfers,
  screen streams, the mic and long polls lift these like on the other listeners); idle links close after 2 min.
  Like the home network (20.1), a link that has not carried a valid device token is closed 15 s after it opened and
  after 15 s idle, and at most 3 such links are open at once (more are closed at once), so bonded but unpaired
  devices can't fill the 8 slots. `GET /api/ping` with `Authorization: Bearer <device token>` authenticates the link
  (a wrong token → 401); without a token it is answered but the link stays unauthenticated (older phones' warm
  links are then reopened as needed).
  When the HTTP side closes a connection, the RFCOMM socket is shut down at once (even if the peer stopped reading).
  On quit, home network and Bluetooth requests in flight are waited for like on the main listener (bounded).
- When the RFCOMM listener fails (any accept error ends it on Windows) the agent forgets it and listens again on
  its next check (≤ 10 s); until then `connect.bt` says `"state": "error"` and `/api/connections` shows the error.
- Phone side: only the bonded device at the agent's stored Bluetooth address (from the pairing QR's `bt`, or
  `connect.bt.addr` of a status answered over Tailscale or the pinned home-network channel) is ever sent a token;
  there is no search among bonded computers (an unauthenticated `/api/ping` id proves nothing). The app's loopback
  HTTP↔RFCOMM proxy bridges a local connection only when its first request carries the proxy's random 256-bit secret
  in `X-Orbit-Proxy` (removed before forwarding; later requests on the same kept-alive connection still carry it and
  agents ignore it), so other apps on the phone can't use the link. Once a proxy is closed (idle, failed warm-up,
  Bluetooth off) clients holding it send nothing more to its freed loopback port; long-lived users (the screen
  viewer) pick a transport again after a network error.
- A PC paired before its Bluetooth address was stored is not reachable over Bluetooth until the address is learnt:
  with Bluetooth the only fallback switched on, the phone's error says to re-scan the pairing code or connect once
  over Tailscale / the home network. Since v2.7 every status over Tailscale / the pinned home network carries the
  address (on by default), so existing pairings learn it on their next sync.
- Windows shows the phone as "Connected" only while a Bluetooth link (RFCOMM) is open.
- Throughput is ~100–200 kB/s: fine for calls, SMS, notifications, clipboard, power, media; clients default the screen
  viewer to Touchpad (video off) over Bluetooth and warn before sending files > 5 MB.

### 20.3 What clients learn
- `GET /api/status` (any paired device, any transport) adds
  `"connect": {"lan": {"on": true, "port": 17801, "ips": ["192.168.1.20"], "pin": "<pin>"},
  "bt": {"on": true, "addr": "AA:BB:CC:DD:EE:FF", "state": "on"}}` — `lan` omitted while it is off. `bt` (v2.7) is
  sent whenever the PC has a radio or Orbit's Bluetooth is on: `on` true only while the RFCOMM listener runs;
  otherwise `state` says why — `"off"` (Orbit's switch; no `addr`), `"radio_off"` (the PC's radio is switched off;
  last known `addr`), `"no_radio"`, `"error"` (listener failed, or the radio couldn't be read yet; retried every
  10 s). Omitted with no radio and the
  switch off. Older agents omit `bt` whenever it is off and send no `state`.
- `GET /api/devices` rows of phones carry `"via": "lan" | "bt"` when their last report came over the home network or
  Bluetooth (the agent sets it from the connection, never from the report body); omitted = Tailscale. Dashboards show
  it on the network line ("Cellular · via Bluetooth").
  Clients store `ips`, `port`, `pin`, `addr` per agent, only from a status that came over Tailscale (bound to the
  VPN network, 19.3) or the pinned home-network channel — never over Bluetooth. A changed pin is accepted only over
  Tailscale or from a QR.
- Pairing QR v3: `orbit://pair?v=3&id=…&name=…&host=<tailscale IPv4 or empty>&port=17800&code=…`
  `[&lan=<ip>[,<ip>]&lport=17801&pin=<pin>][&bt=<AA:BB:CC:DD:EE:FF>]` — `bt` whenever the PC has a radio and Orbit's
  Bluetooth is on (also while the radio is switched off: its last known address). With `host` empty the phone pairs over LAN
  (`POST https://<lan>:<lport>/api/pair`, pin checked) — `POST /api/pair/code` no longer needs Tailscale when LAN is on.
  v2 readers ignore unknown parameters.

### 20.4 Client order (phone)
- Per agent: Tailscale (tailnet address, request bound to the phone's Tailscale VPN network, 19.3) → home network (if the phone's "Home network" switch is on and
  the agent's LAN info is known; rediscover by UDP when the stored IP fails) → Bluetooth (if the phone's "Bluetooth"
  switch is on and the PC's Bluetooth address is known and bonded, 20.2). The working transport is remembered for 60 s; connect timeouts 1.5 s per step
  that has another step behind it. The Tailscale step gets the request's full timeout when no later step can answer
  right now (home network set up but the phone is not on Wi-Fi/Ethernet, Bluetooth off or not set up): on mobile data
  a tunnel that just woke up often needs longer than 1.5 s. When every step failed and Tailscale was cut short at
  1.5 s (timed out, not refused), it is tried once more with the full timeout, at most once per 60 s per PC (a PC that
  is off doesn't slow every refresh). The failure shown is Tailscale's when it was tried and is on ("No answer over
  Tailscale"), not the last fallback's. A manual refresh (Retry on Home) forgets the remembered transports and these
  limits, waits for a background refresh already running, and runs a new one.
  A remembered Bluetooth transport is not renewed by its own requests (Tailscale is retried after 60 s), and any
  network change (Tailscale VPN network or Wi-Fi gained / lost, ConnectivityManager callbacks incl. VPNs) drops
  the remembered transports at once and re-checks within ~1 s.
- Stored per agent (`PeerLinks`): `btAddr`, `btOff` (the PC said its listener isn't running) and `btState` (its
  `state`). `bt.on` → the address replaces the stored one (the PC's radio address can change); `bt` off → the
  stored address is kept (a valid `addr` given replaces it) and the state remembered; `bt` omitted → off, address
  kept. A status over Bluetooth never changes them. While `btOff`, the phone still tries RFCOMM to a known, bonded
  address, at most once per 60 s per PC (its radio may be back).
- Phone default (v2.7): the Bluetooth switch is on for new installs and for upgrades that never touched it — but
  only once `BLUETOOTH_CONNECT` ("Nearby devices", Android 12+) is granted; otherwise Home shows a one-time,
  dismissible card "Connect over Bluetooth when Tailscale is off" whose Turn on asks for the permission (dismissed
  = off). An explicit choice is kept.
- **Warm link**: inside the foreground service the phone keeps one RFCOMM connection open to a PC (at most the 2
  most recently used PCs, never phones) while the Bluetooth switch is on, the permission granted, the phone's
  adapter on, the PC's address known and bonded, and requests to the PC actually failed over Tailscale and the home
  network (all of those steps unreachable on the last try, none answered since; or the PC has neither) — a PC not
  tried yet (service start) gets no link;
  keep-alive `GET /api/ping` with the device token (authenticates the link, see above) every 75 s (under the PC's 2 min idle close; longer back-off after failures, up to
  5 min). The keep-alive never sets the remembered transport (requests still try Tailscale / home network first).
  It is torn down as soon as Tailscale / the home network works again or the switch / Bluetooth goes off.
  App requests reuse that link (at most 4 RFCOMM connections per PC, the agent's per-device cap).
- Per-PC state in Settings → Connections (pure `BtStatus.classify`): "Ready (bonded, AA:BB:…)" (+ "In use"),
  "Not bonded — pair this phone with <PC> in Bluetooth settings" (button: Android Bluetooth settings), "Waiting for
  <PC> to share its Bluetooth address — open Orbit on the PC once while on Tailscale", "Bluetooth is off on <PC>",
  "<PC> has no Bluetooth", and the phone-side states (switch off, permission missing, phone Bluetooth off).
- Phone settings "Connections": Tailscale (status line, "Recommended"), Home network switch, Bluetooth switch, each
  with the warning text below; the device card shows the transport in use ("Wi-Fi · Home network", "Bluetooth").
  "Tailscale on" = the Tailscale VPN network (19.3) is up, also on an IPv6-only tailnet (no IPv4 shown then).
- Warning text (both sides): *"Encrypted and paired-only, but your home network is shared with every device on it.
  Turn this on only on networks you trust, never forward the port on your router, and prefer Tailscale whenever you
  can."* Bluetooth: *"Works when the PC is in Bluetooth range, even with no internet. Slow — screen sharing is limited
  to Touchpad mode."*

### 20.5 Screen stream: changed tiles (v2.2)
- `GET /api/screen/stream?…&fmt=tiles` → `200`, `Content-Type: application/x-orbit-tiles`. Without `fmt` the
  MJPEG stream of section 15 is unchanged.
- Body = frames, all integers big-endian:
  `"OT"` · u8 version (1) · u8 flags (bit0 = full frame) · u16 width · u16 height (stream size) · u16 tileCount ·
  u32 captureMs (agent clock, ms, wraps) · then per tile u16 x · u16 y · u16 w · u16 h · u32 len · `len` bytes JPEG.
- The agent compares each 64 × 64 block with the previous frame, merges dirty blocks per block row into runs and
  sends only those; > 55 % dirty → one full frame. First frame and every frame after a resize is full. An empty frame
  (0 tiles) every 2 s keeps the stream alive. After 3 s without change the agent captures at 3 fps until something
  changes or input arrives (then full rate again) — idle screens cost almost nothing.
- `cursor=0` (v3.4, tiles and MJPEG) leaves the pointer out of the picture (a controlling viewer shows its own);
  default `1`.

### 20.6 Video stream, one window, input pipe (v3.4)
PC-to-PC control at up to 60 fps: H.264 from the GPU's encoder, one app window instead of the whole screen, and input
that never waits for a round trip. Windows agents only; phones and Macs keep using 20.5.

**Capabilities.** `GET /api/screen/info` adds `"video":["h264"]` (stream formats besides tiles; absent = none),
`"windows":true` (one window can be shared) and `"pipe":true` (input pipe below). A viewer uses each only when listed.

**Windows.** `GET /api/screen/windows?session=…` (any open session of the caller, view or control) →
`{"windows":[{"id":"1a2b3c","title":"orbit — T3 Code","app":"T3 Code","icon":"data:image/png;base64,…"|"",
"w":1600,"h":1000,"min":false}]}` — the windows Alt+Tab shows (visible, not cloaked, not tool windows, not
Orbit's own), front to back, ≤ 64. `id` = HWND in hex; `w`/`h` = visible frame in physical pixels; `app` = the
exe's product name, else its file name; `icon` = 32 × 32 PNG.

**Stream.** `GET /api/screen/stream?session=…&fmt=h264` with optional
`fps` (5–60, default 60) · `kbps` (300–50000, default 8000) · `auto` (`1` default: adapt the bitrate; `0` fixed) ·
`scale` (0.25–1, default 1) · `monitor` (else the session's) · `window=<id>` (share that window) · `area=work` (the
monitor without its taskbar) · `fitw`/`fith` (window only: resize the window's frame to that many physical pixels,
clamped to its monitor's work area; it is put back when the session ends).
`409 {"error"}` when no H.264 encoder works on that PC (the viewer falls back to 20.5); `404` for an unknown or closed
window. → `200`, `Content-Type: application/x-orbit-video`, body = records, integers big-endian:
`"OV"` · u8 type · u8 flags · u32 length · `length` bytes payload. A stream that can't start (404, 409) leaves the session open for another try.
A second stream on a session is refused (409) unless it asks `takeover=1` (4.1.7, any format): the running stream
then ends without ending the session and this one replaces it. `POST /api/screen/release?session=…` (screen_view;
proxied as `POST /api/devices/{id}/screen/release`) → `{"ok":true}` once the session's stream ended, the session kept
(60 s idle expiry): the viewer moving to another window (a pop-out) lets go of its stream and the new window streams
on the same session, so the other PC doesn't ask its user again. An older agent answers 404 (proxy: 501): the new
window asks for a session of its own.
- type 1 **config** (JSON), always first and again whenever the picture changes size or target, each followed by a
  key frame: `{"codec":"avc1.640028","w":1920,"h":1080,"fps":60,"kbps":8000,"encoder":"NVIDIA H.264 Encoder MFT",
  "hw":true,"target":{"monitor":0,"window":"1a2b3c"|"","title":"…","area":"full"|"work"},"color":"bt709"}`
  (`w`/`h` even; `codec` from the SPS, for WebCodecs; colour BT.709 limited range).
- type 2 **frame**: flags bit0 = key frame · payload = u32 captureMs (agent clock, wraps) · one H.264 access unit,
  Annex B, SPS + PPS in front of every key frame. Only changed screens are encoded (nothing is sent while the
  picture stands still, except up to 3 refinement frames 100 ms apart after a change, which sharpen text).
- type 3 **cursor** (JSON), on change, at most once per frame: `{"x":0.41,"y":0.2,"on":true,"shape":"text"}` —
  x/y = 0..1 of the picture, `on:false` = hidden or outside it; `shape` = a CSS cursor keyword (`default`,
  `text`, `pointer`, `wait`, `progress`, `crosshair`, `move`, `not-allowed`, `help`, `ns-resize`, `ew-resize`,
  `nwse-resize`, `nesw-resize`), or `"image"` with `"png":"data:image/png;base64,…","hx":4,"hy":4` for an app's own
  colour pointer (sent once per shape). The picture never contains the pointer: the viewer draws it.
- type 4 **info** (JSON), every second: `{"fps":58,"changes":70,"kbps":7400,"target":8000,"lat":38}` (`kbps` sent, `changes` = desktop updates seen per second, `target` = the
  encoder's bitrate now, `lat` = ms from capture to the viewer's ack of the latest acked frame); `{"title":"…"}` when
  the shared window's title changes; `{"closed":true}` when the shared window closed (the stream goes on with its
  monitor: a config follows). `"blocked":true` in the per-second info (4.1.7) while input was refused in the last 3 s
  (Windows: locked, or an admin window in front of a non-admin Orbit): the viewer tells the user why clicks do nothing.
  `{"locked":true}` (4.1.7) while the stream waits for the desktop (the PC is locked, or a UAC prompt / secure desktop
  is up; also a stream started then): once when the wait starts, then about every 2 s with the keep-alives. The viewer
  shows "<name> is locked or showing an admin prompt · waiting for it" until the next config or frame.
- type 0 keep-alive, empty, every 2 s without frames.

**Rate control.** Frames are never queued: the viewer acks each frame as it arrives, and the agent captures a new
frame only while what is out (sent, not acked) stays under one round trip plus 60 ms of what the path delivers
(bytes; ≥ 24 KB) and the oldest frame out is younger than max(120 ms, 2 × round trip + 50 ms) — otherwise the frame is
skipped, so the delay stays even and the frame rate gives instead. The round trip is the lowest of the last 5–10 s,
measured on frames with little ahead of them; every 10 s (and once early) the path is let run empty for one round
trip to re-measure it. With `auto` the bitrate starts at min(`kbps`, 3000) — a relayed tailnet path (DERP) carries a
few Mbit/s — drops to 85 % of what the path delivered (≥ 25 % down, at most every 500 ms) when a frame overstays,
and rises 20 % after 1.5 s without (no further than what the path delivered while it was full; ≤ `kbps` × 1.5).
A viewer that never acks within 3 s (an older one) isn't waited for; one that acked once always is. Hardware encoders
run CBR with a two-frame rate buffer, so a scroll or a key frame can't burst far beyond the bitrate.

**Input pipe.** `POST /api/screen/input?session=…&pipe=1`, `Content-Type: application/x-ndjson`, body = one
`{"events":[…]}` per line, streamed. The agent answers `200 {"ok":true}` at once (full duplex), applies each line as
it arrives and stops at EOF, a bad line or the session's end. View-only sessions may open it for the non-input
events. New events (pipe and plain `/screen/input`):
- `{"t":"ack","ms":captureMs}` — the viewer received that frame (rate control, `lat`); sent on arrival, before decoding.
- `{"t":"idr"}` — send a key frame (the viewer's decoder lost track).
- `{"t":"rate","fps":60,"kbps":8000,"auto":true,"scale":1}` — change quality without reconnecting.
- `{"t":"target","monitor":1,"window":"1a2b3c"|"","area":"full"|"work"}` — switch what is shared without
  reconnecting (a new config + key frame follows; input coordinates follow the target).
- `{"t":"fit","w":1600,"h":1000}` — resize the shared window (as `fitw`/`fith`).
- `{"t":"vk","vk":65,"sc":30,"ext":false,"up":false}` — a raw key by Windows virtual-key and scan code
  (control only; keyboard capture). Keys still down when the session ends are released.
- With a window shared, `move` x/y are 0..1 of the window, and the first input after another window took the front
  brings it back to the front (restored if minimised).
- Dashboard proxy: `POST /api/devices/{id}/screen/input?session=…` answers at once and forwards into one pipe per
  session (opened on first use; plain POSTs to an agent without `pipe`); a broken pipe makes the next POST fail with
  502. `GET /api/devices/{id}/screen/windows` is proxied like `info`.

**Viewer window (local dashboard, Windows).** `POST /api/app/window {"mode":"normal"|"screen"|"full"|"app",
"title"?,"w"?,"h"?}` → `{"ok":true,"native":bool}`: `full` = borderless over the whole monitor (taskbar hidden),
`app` = a normal window titled `title` whose page area is `w`×`h` CSS px (clamped to the work area), for one shared
window. `native:false` (other OSes) = the page uses the DOM Fullscreen API itself.
`POST /api/app/popout {"kind":"screen"|"mirror","device","session"?}` → `{"ok":true,"native":bool}` (4.1.7): the viewer
in a WebView2 window of its own ("Back to Orbit", Ctrl+Alt+O), opened at a fresh launch URL
`/#launch=…&pop=<kind>&dev=<id>[&ses=<session>]`. The token opens an unlocked session (the caller's is; the windows
share the cookie jar). `session` = the screen session the Orbit window released: the pop-out streams on it with
`takeover=1`. `{"close":true}` closes it, `{"show":"orbit"}` brings the Orbit window up. `native:false` (no WebView2,
other OSes): no pop-out; on a Mac "Back to Orbit" closes the viewer.
`POST /api/app/keys {"grab":true,"keys":"all"|"win","device":"<id>","session":"…"}` / `{"grab":false}`: while
grabbed and the Orbit window is in front, keys are sent to that session as `vk` events instead of acting here (a
low-level keyboard hook, installed only then). `all` (default): every key (Win, Alt+Tab, Ctrl+Esc, Alt+F4 … — not
Ctrl+Alt+Del); Ctrl+Alt plus one of `enter home end slash` / a letter / a digit stays here and reaches the page as
`window.orbitScreenKey("<key>")`. `win`: only the Windows keys and whatever is pressed while one is held (Win+E,
Win+D …); every other key reaches the page as usual. Viewer setting per mode (full screen: all keys by default; one
app window: off by default): Keys stay here / Windows key / All keys, Ctrl+Alt+K cycles.
Leaving the window releases every key it sent down.

### 20.7 Copy and paste files between the PCs during a screen session (v4.1.4)

Text already travels with the `paste` input event. Files, folders and images move like this (control sessions only;
a password manager's private clip is never read; Windows only for now — a Mac answers 501 and Ctrl+V falls back):

- Shared PC (`/api/screen/clip…`, the session's device, `screen_control`):
  - `GET /api/screen/clip?session=` → `{seq, kind: files|image|text|own|none, files:[{rel,size}], total, text}`.
    Folders are expanded (symlinks left out, ≤ 5000 files). `own` = what Orbit itself put there.
  - `GET /api/screen/clip/file?session=&seq=&i=` / `GET /api/screen/clip/image?session=&seq=` — the listed content.
  - `POST /api/screen/clip/file?session=&batch=&rel=` (≤ 512 MB) into `%TEMP%\Orbit-clip\<batch>\…`
    (names cleaned, Mark of the Web, folders older than 24 h pruned), then `POST /api/screen/clip/put?session=`
    `{"batch","roots","paste"}` puts the top-level items on the clipboard as an Explorer copy (CF_HDROP) and,
    unless `paste:false`, presses Ctrl+V. `POST /api/screen/clip/image?session=[&paste=0]` does the same for a PNG.
- Viewing PC (local): `POST /api/devices/{id}/screen/clip/push?session=[&paste=0][&auto=1]` and
  `…/clip/pull?session=[&auto=1][&mark=1]` → `{kind: files|image|text|none|own|same|big, n, names, total}`.
  `auto=1` moves at most 256 MB, else 2 GB. Pulled files land in the same staging folder and on this clipboard.
- The viewer pushes (stage only) when the session starts and whenever the viewer window gets focus, pastes on
  Ctrl+V / ⌘V (push + Ctrl+V there), pulls after Ctrl+C / Ctrl+X in the viewer and whenever the viewer loses focus.
  `mark=1` at session start records what the shared PC already had, so older clips aren't brought over.

## 21. Updates over your own devices (v2.4)

Removed in 4.7: Orbit doesn't update itself. Each device installs new versions by hand from the release page, the
Microsoft Store or Google Play. Agents no longer serve or fetch `/api/update`, and 4.7 deletes the old update store
(`%LOCALAPPDATA%\Orbit\updates`) on start.

## 22. Now playing, media controls, audio output (v2.5)

### 22.1 Model
```jsonc
// Media — what a device is playing (omitted when nothing has a media session)
{ "app": "Spotify",            // source app display name
  "title": "Song", "artist": "Artist", "album": "Album",   // each optional
  "state": "playing",          // playing | paused | stopped
  "positionMs": 61000, "durationMs": 215000,  // optional; position as of "at"
  "at": "2026-11-02T10:00:00Z",// when position was sampled (clients extrapolate while playing)
  "canPrev": true, "canNext": true, "canSeek": true,
  "art": "data:image/jpeg;base64,…",  // optional thumbnail ≤ 96×96, ≤ 24 KB
  "output": "Headphones (WH-1000XM4)" }  // current output device name, optional
```
- Agents: `GET /api/status` adds `"media"` (the current Windows media session, GlobalSystemMediaTransportControls).
  Art is read once per track; a track whose art is missing (or failed to read) is asked again up to 3 times,
  ≥ 4 s apart (apps often set the thumbnail late), then not again until the track changes.
  `GET /api/devices` rows of agents and phones carry `"media"` too (phones: from their report).
- Phones: `POST /api/report` adds `"media"` (active MediaSession via the notification listener). Reported again on
  change (state/track/output), at most every 2 s, without art when the art didn't change (`"art"` omitted = keep).
  The agent keeps the stored art only while app/title/artist/album stay the same; a new track without `"art"` has none.

### 22.2 Controls
- PC: `POST /api/media {"action":"play_pause|play|pause|next|previous|seek|stop","positionMs"?}` (perm media) → `{"ok"}`.
  Dashboard proxy for another agent: `POST /api/devices/{id}/media` (local; relays with the agent token, perm relay
  not needed — same as device actions).
- Phone: dashboard → `POST /api/devices/{phoneId}/media` (local) → agent queues Msg `media_control`
  `{"action":…,"positionMs"?}` to that phone's inbox; the phone applies it to its active MediaSession
  (TransportControls). Perm: the phone accepts it only from paired PCs (like `ring`).
  The same route also takes a **paired phone's** token (any transport, perm media): that is how the phone app controls
  the *other* phone through a PC. Callers: the local session or a paired phone (paired PCs get 403); the target must be a
  phone paired with this PC, with `media` in its report (409 otherwise; `volume` and `output_picker` work without).
  The agent-relay variant (target = this PC or another agent) stays local-only. `media_control` messages expire from an
  inbox after 2 min (like `ring`), except presses from the media island on a Mac: those expire from this PC's inbox
  for the phone after 10 s, so a press the island has already given up on can't fire later; a copy forwarded to
  another agent carries the 10 s with it (`X-Orbit-TTL`, 10). Presses from the dashboard and the Windows island keep
  2 min. The Mac island sends `play` or `pause` (what its button shows); the Windows island sends `play_pause`.
  `POST /api/msg` with `media_control` needs perm media.
- Volume: PC unchanged (`volume_up/down/set`). Phone: `media_control` `{"action":"volume","value":0..100}` sets
  STREAM_MUSIC.

### 22.3 Audio output
- PC: `GET /api/audio/outputs` (perm media) → `{"outputs":[{"id","name","default":true}]}` (active render
  endpoints, friendly names, no Hands-Free/virtual-cable endpoints); `PUT /api/audio/output {"id"}` (perm media; id must
  be enumerated) sets the default console + multimedia endpoint. Dashboard (local) uses the same routes for this PC
  and `/api/devices/{id}/audio/outputs|output` for other agents.
- Phone: Android has no public API to move another app's audio. The phone shows its current output name and an
  "Output" button opening the system media output switcher (`android.settings.panel.action.MEDIA_OUTPUT` with the
  playing package; fallback Bluetooth settings). From a PC, "Output" on a phone's player sends `media_control`
  `{"action":"output_picker"}`, which posts a notification on the phone opening that switcher (Android forbids
  starting activities from the background).

### 22.4 UI
- Dashboard home: a "Now playing" strip above Quick with one compact player per device that has `media` (art, title ·
  artist, app · device, prev / play-pause / next, progress bar with seek on click when `canSeek`, output chip →
  menu of outputs for PCs). Collapses to one line per device; hidden when nothing plays. Tray flyout shows it too.
  Keyboard: Space on a focused player = play/pause.
- Phone app home: same strip (PCs and the other phone), plus a player in each device sheet; Quick Settings tile
  "Media on PC" (play/pause the last PC that played).
- Polling: dashboard refreshes media with its normal device refresh; while a player is visible and playing, position
  is extrapolated locally (no extra requests).

## 23. Windows shell integration (v2.6)

- **AppUserModelID** `Orbit` everywhere: toasts (HKCU `Software\Classes\AppUserModelId\Orbit`), the process
  (`SetCurrentProcessExplicitAppUserModelID`, before the first window), the Start menu shortcut
  (`PKEY_AppUserModel_ID` on the IShellLink; description = the Start search subtitle) and the Jump List. On every start
  the installed copy gives the Start menu shortcut and the user's pinned links to `Orbit.exe` (`…\User Pinned\TaskBar`
  and `…\User Pinned\StartMenu`) the id if they lack it, so existing pins keep grouping with the window. Links to
  other programs are never touched. Windows allows no programmatic pinning; the dashboard shows a one-time tip instead.
- **Jump List** (`ICustomDestinationList`, rebuilt only when its content changes, checked every 30 s): Tasks are links
  to `Orbit.exe --task <name>`, Devices (custom category, at most 8 paired PCs and phones, online first, not this PC
  or accessories) are `--task device:<id>`. Entries the user removes from Devices are remembered in
  `%LOCALAPPDATA%\Orbit\shell.json` and not added again.
- **`--task` allowlist**: `open`, `find-phone` (ring every phone), `lock-all` (every online PC that can lock, this PC
  last), `send-clipboard` (clipboard text to every phone), `screen` (intent `screen`: the screen picker, like the S
  key), `notifications` (intent `notifs`), `device:<id>` (id `[A-Za-z0-9._:-]{1,64}`; intent `device:<id>` scrolls to
  and expands that card; unknown ids just show the window). Anything else is ignored. A second launch with `--task`
  sends `task <name>` over the named pipe (19.4); the running copy validates it again and answers `ok` / `unknown` /
  `headless`. Without a running copy Orbit starts and runs the task itself (actions after 4 s of discovery).
- **Taskbar button** (`ITaskbarList3`, window thread, applied on `TaskbarButtonCreated`): overlay icon with the unread
  notification count (`9+`), thumbnail toolbar previous / play-pause / next for this PC's media session (22, read at
  most every 2 s and only while the window has a taskbar button; hidden without a session).
- **Global hotkey** `Win+Alt+O` (`RegisterHotKey` on a dedicated thread, `MOD_NOREPEAT`): toggles the tray flyout.
  Taken by another app → reported, not retried with another combination. Local endpoints:
  `GET /api/app/shell` → `{"supported","hotkey":"Win+Alt+O","hotkeyOn","hotkeyError"?}`,
  `PUT /api/app/shell {"hotkeyOn":bool}` (stored in `shell.json`), `POST /api/app/shell/open {"page":"taskbar"|"start"}`
  (ShellExecute of `ms-settings:taskbar` / `ms-settings:personalization-start` only).
- Tray tooltip: `Orbit — 4 of 6 online · 2 charging` (accessories count for charging only; offline devices never).

### 23.4 Quick launcher

A Spotlight / PowerToys Run style search box over whatever app is in front: the dashboard's command palette (Ctrl+K:
`lock laptop`, `shutdown desk in 30`, `call mom`, `timer 25 tea`, shortcuts, clips …) in a window of its own.
Windows and macOS only (Linux has none; the Android app has nothing like it).

- **Hotkey presets** (`platform.LauncherKeys`, in fallback order; the first is the default):
  Windows `alt+space` Alt+Space, `ctrl+alt+space` Ctrl+Alt+Space, `win+shift+k` Win+Shift+K, `ctrl+shift+space`
  Ctrl+Shift+Space (`RegisterHotKey`, `MOD_NOREPEAT`, on the hotkey thread of the Win+Alt+O hotkey, id 2);
  macOS `opt+space` ⌥Space, `cmd+shift+space` ⇧⌘Space, `ctrl+opt+k` ⌃⌥K, `cmd+opt+k` ⌥⌘K (Carbon
  `RegisterEventHotKey`, id 2). Not offered: Win+K / Win+Space and ⌘Space / ⌃Space / ⌃⌥Space (the OS's own), a plain
  Ctrl+K (it would take Ctrl+K away from every other app).
- **Automatic** (key `""`, the default): the preset automatic mode settled on before (`launcherAuto`) is tried first,
  then the presets in order; the first that registers is used and remembered, so the shortcut doesn't change with
  which app happened to start first. It skips presets another launcher holds or is set up for:
  - Windows: one another app registered (`RegisterHotKey` fails), and PowerToys Run's configured activation shortcut
    (`%LOCALAPPDATA%\Microsoft\PowerToys\settings.json` with Run enabled, and `PowerToys Run\settings.json`
    `open_powerlauncher`; Alt+Space when unset) even before PowerToys has started this boot.
  - macOS: an enabled system shortcut (`CopySymbolicHotKeys`: Spotlight, input sources, Mission Control …) and one
    another app registered through Carbon (an exclusive registration probes, then is swapped for a plain one so Orbit
    never blocks an app started later).
  - Not detectable: apps that read keys through a keyboard hook / `CGEventTap` or (macOS) a plain Carbon registration
    the exclusive probe can't see. If the shortcut doesn't open quick search, pick another in Settings (Settings
    says so).
  A **chosen** preset is the only one tried: taken → not active, reported (`"Alt+Space is used by another app"`),
  never silently replaced. Every change unregisters first, then registers.
- **Window**: borderless, 680 px wide, 64–560 px tall (the page reports its content height; the window grows and
  shrinks downwards, its top edge stays), centred horizontally on the screen the pointer is on with its top 20 % down
  the work area, above all windows (Windows: a topmost tool window; macOS: a non-activating panel at status level, on
  every Space), no taskbar button / Dock icon, not activating Orbit's main window. The hotkey toggles it; the tray
  item too (a tray / menu bar click that itself just hid it by taking the focus counts as the closing click, a hotkey
  press never does). It hides on Esc, when it loses the focus (macOS: also a click in another app), after running
  something, and on `{"op":"hide"}`. Hidden, the web view stays loaded (the next open is instant) and is freed after
  10 min, at once on `{"op":"reset"}`, and when its web process fails (Windows); the next open loads a fresh launch
  URL. Its web storage is its own (Windows: WebView2 profile `%LOCALAPPDATA%\Orbit\WebView2-launcher`; macOS: a
  non-persistent `WKWebsiteDataStore`), so its session never replaces the Orbit window's. No launcher window possible
  (no WebView2, or creating it failed within the last minute) → the hotkey shows the Orbit window with intent
  `palette` instead.
- **Page**: the dashboard bundle at a fresh launch URL (19.4) with `&launcher=1` in the fragment
  (`#launch=<token>&launcher=1`, like the pop-out's `&pop=…`, 20.6). Typing filters, Enter runs (a second Enter for
  what can't be undone), Esc clears the field, then hides.
- **Session and app lock**: the launcher has **one session at a time** — loading a fresh launcher page replaces the
  last launcher session — with a browser-session cookie whose server expiry **slides** with every request (12 h after
  the last use), so a warm page never goes stale. The launch is not unlocked as such: it **follows the Orbit window's
  unlock** — it starts unlocked, and is unlocked again on its next request, while an Orbit window (or pop-out)
  session is unlocked and was used within 5 min — and **relocks with it** (idle 5 min, the tray's lock, any relock:
  `LockSessions`). Unlocking the launcher itself never unlocks anything else. Locked, the page's field takes the
  **PIN** (`POST /api/app/unlock {pin}`, as on the lock screen, same wrong-PIN waits); with Windows Hello / Touch ID
  mode a row offers that (`POST /api/app/hello` + `/api/app/unlock {hello,nonce}`, wrapped in `{"op":"hold"}` so the
  window stays up below the system prompt; on Windows the prompt is parented to the held launcher); another row
  hands off to the Orbit window (`{"op":"open"}`), where a PIN that must be replaced is replaced. Each show asks
  `GET /api/status` first (Enter waits for it), so a session that relocked while hidden shows the PIN field.
- **Session cap**: at 32 sessions the **least recently used** one is evicted (expired ones first), never an arbitrary
  one, so the open Orbit window's and a warm launcher's sessions are the last to go.
- **Hand-offs**: what needs the full dashboard (a device, a sheet) is opened in the Orbit window through
  `POST /api/app/open {"intent"}` (an unlocked session), then the launcher hides: it shows the Orbit window and leaves
  the intent for `POST /api/app/intent`, like the tray's (`{url}` still opens a web link in the browser). Intents
  (also `Show(intent)` in the core): `palette` (the Orbit window's Ctrl+K palette), `sheet:<name>` and
  `sheet:<name>:<arg>` (name `[a-z]{1,24}`, arg `[A-Za-z0-9._:-]{1,64}`: the page's `openSheet(name, arg)`),
  `device:<id>` (as for the Jump List), and the existing `notifs` / `screen` / `shortcut:<id>`. Anything else → 400
  `unknown intent`.
- **`shell.json`** gains `launcherOff` (bool; absent = the launcher hotkey is on), `launcherKey` (preset id; absent /
  `""` = automatic; an id this OS doesn't know reads as automatic) and `launcherAuto` (the preset automatic mode
  settled on; cleared when the user picks a preset or Automatic again).
- **Endpoints** (local, like the rest of `/api/app/*`):
  - `GET /api/app/shell` → the fields above plus `"launcher": {"supported","on","key","name","error"?,"keys":[{"id",
    "name"}]}`: `supported` = this OS has presets and the shell glue runs (not in demo mode); `key` the chosen preset
    (`""` automatic); `name` the active hotkey's display name (`""` = none registered); `error` why none is active
    although `on`; `keys` this OS's presets in fallback order.
  - `PUT /api/app/shell` takes any of `{"hotkeyOn":bool,"launcherOn":bool,"launcherKey":string}`, at least one (400
    otherwise); `launcherKey` must be `""` or a preset id of this OS (400 otherwise). Answers like `GET`. No shell glue
    → 501.
  - `POST /api/app/launcher` → `{"ok":true}`; any other `op` or a malformed field → 400:
    - `{"op":"hide"}`: hides the window.
    - `{"op":"size","h":<1–16384 CSS px>}`: the page's content height (clamped to 64–560).
    - `{"op":"open"}` (alias `"orbit"`): hides it and shows the Orbit window with intent `palette` (its lock screen
      first while locked).
    - `{"op":"hold","on":bool}`: on — losing the focus doesn't hide the window and it drops below the system prompt
      (Windows: out of the topmost band; macOS: floating level); off — on top again and, if it still shows, focused.
      A hold lapses after 3 min (then hidden if something else has the focus).
    - `{"op":"reset","open"?:bool}`: the page's session is gone — hides the window and frees its web view so the
      next open loads a fresh launch URL; `open`: opens it right away (no launcher window → intent `palette`).
    All of them work with a **locked** launcher session. **Without a session**
    (expired, evicted) they still work from the dashboard origin for the same OS user (`Origin` / `Sec-Fetch-Site`
    checks and the loopback peer's user, as for `POST /api/app/session`), so Esc, the hand-off and `reset` never fail
    on a dead page: they only move this PC's own launcher window or show the Orbit window, which the tray does for
    anyone at the PC. Other PCs and the tailnet → 403.
- **Tray**: *Quick search…* (Windows: with the active hotkey right-aligned; macOS: *Quick Search…* in the menu bar
  menu) toggles the launcher like the hotkey.
- **Platform functions** (`platform/launcher.go`; stubs on Linux): `LauncherKeys`, `SetLauncherHotkey(id, onPress)`,
  `OpenLauncher(launch) bool`, `HideLauncher()`, `SizeLauncher(h)`, `HoldLauncher(on)`, `FreeLauncher()`.

## 24. A phone's screen on a PC, over ADB (v3.7)

See and control an Android phone from a PC's dashboard. Needs the phone's *Wireless debugging* (Developer options,
Android 11+) and Google's `adb` from Android platform-tools on the PC — Orbit never ships or downloads adb.

**adb.** The agent looks for `adb.exe` (Windows) / `adb` in config `"adbPath"`, then `PATH`, then
`%LOCALAPPDATA%\Android\Sdk\platform-tools`, `~/Library/Android/sdk/platform-tools` (Mac) and
`%ProgramFiles%\…\platform-tools`. It runs only these, with fixed arguments: `version`, `pair <host:port> <code>`,
`connect <host:port>`, `disconnect <host:port>`, `devices -l`, `-s <serial> exec-out screenrecord …`,
`-s <serial> shell pm path dev.orbit` (the APK's package), `-s <serial> shell CLASSPATH=<that path> app_process / dev.orbit.app.mirror.Injector`
and `-s <serial> push <temp file in Orbit's data folder> /sdcard/Download/<name>` (a file dropped on the viewer, below),
plus `-s <serial> shell pkill screenrecord` (v4.9.1: a recorder left running by a cut stream holds the phone's
encoder and makes the next one crash). Nothing else, never an arbitrary shell command.

**Orbit's own adb server (v4.9.1).** Every command runs with `ANDROID_ADB_SERVER_PORT=15037`, so Orbit talks to an
adb server of its own instead of the shared one on 5037. Any other adb client on the PC whose version differs —
Android Studio, an older platform-tools on `PATH`, or an adb inside WSL (mirrored networking shares Windows'
loopback) — kills the 5037 server it finds and starts its own, which dropped the phone's wireless connection right
after it connected ("Connected" for a moment on the phone, then an error on the PC). Pairing is unaffected: both
servers use the same `~/.android/adbkey`. If the connection still drops mid-stream (`device not found`, `daemon not
running`), the stream connects again, up to 3 times in a row, and restarts input before it gives up.

**Dashboard (local only).**
- `GET /api/devices/{id}/adb` → `{"adb":"C:\\…\\adb.exe"|"","version":"…","serial":"100.64.100.21:41237"|"",
  "connected":bool,"host":"<phone IP to use>"}` — `host` = the phone's Tailscale IP (else its home-network IP).
  `serial` is the remembered `config.adb[<deviceId>]` endpoint.
- `POST /api/devices/{id}/adb/pair {"port":37099,"code":"123456"}` → runs `adb pair <host>:<port> <code>` (once per
  phone; the port and six-digit code come from *Wireless debugging → Pair device with pairing code*).
- `POST /api/devices/{id}/adb/connect {"port":41237}` → `adb connect <host>:<port>`; on success the endpoint is
  remembered (`config.adb`). The port is the one *Wireless debugging* shows (it changes when debugging is toggled).
- `DELETE /api/devices/{id}/adb` → disconnect and forget.
- `GET /api/devices/{id}/mirror/stream?kbps=6000&max=1600` → `application/x-orbit-video` records exactly as 20.6
  (config with the phone's size, frames, info; no cursor records): the agent runs `screenrecord --output-format=h264
  --bit-rate <kbps×1000> --size <fit within max, even> --time-limit 0 -` (retried without `--time-limit` on older
  Androids, restarted when it exits — a new config + key frame follows), splits the Annex B stream into access units
  (a slice with first_mb_in_slice = 0 starts one; SPS/PPS go with the next IDR). One mirror per phone; it ends when the
  viewer goes. 409 `{"error"}` = not connected / adb missing. Info records (each second and on change):
  `{"fps","kbps","input":bool,"why"?}` (`why` = why there's no input: Orbit not on the phone / too old / stopped),
  `{"error":"…"}` (the injector's error lines), `{"error":"…","fatal":true}` (screenrecord wouldn't start; the stream
  ends). The config adds `"rot"` (0–3). `GET …/adb` also returns `"state"` (adb's word: `device` / `unauthorized` /
  `offline` / `""`) and `"mirroring"`; a remembered endpoint adb doesn't list is connected once by that GET.
  The adb path is set with `PUT /api/config {"adbPath":"…"}` (adb itself or its folder; `""` = look for it).
- `POST /api/devices/{id}/mirror/input {"events":[…]}` (only while a mirror stream is open) → the injector, in order.
  Events: `{"t":"down"|"move"|"up","x","y"}` (0..1 of the phone screen, one finger), `{"t":"scroll","x","y","dy","dx"}`,
  `{"t":"key","k":"back"|"home"|"recents"|"power"|"volume_up"|"volume_down"|"enter"|"del"|"tab"|"esc"|"left"|"right"|"up"|"down"|"menu"|"notifications"}`,
  `{"t":"text","s":"…"}` (≤ 4 KB), `{"t":"rotate"}`.

**On the mirror: files and apps (v3.9).** These need the open mirror *and* its injector (409 `{"error"}` with the
reason otherwise: no mirror open / view only / still starting); an injector from an older Orbit app answers
`error unknown command: <verb>` → 502 "the Orbit app on the phone is too old for this — update it".
- `POST /api/devices/{id}/mirror/push` — body = the file's bytes (≤ 2 GB; 413 above), header `X-Orbit-Name` = its
  URL-encoded name. The name is made safe (as `/api/files`: no folders, control/format characters or `<>:"/\|?*`,
  no leading `.`/`-`, ≤ 150 bytes, else `file`). The body goes to a temp file in Orbit's data folder (`adb-push/`,
  deleted afterwards; leftovers older than a day are removed). A free name is found with the injector's `exists`
  (never overwrite: `photo.jpg` → `photo (2).jpg` … `(999)`; `a.tar.gz` → `a (2).tar.gz`), then
  `adb -s <serial> push <temp> /sdcard/Download/<name>` (time limit 2 min + 1 s per 256 KB), then the injector's `scan`
  (best effort). → `{"ok":true,"name":"photo (2).jpg","path":"/sdcard/Download/photo (2).jpg","size":N}`; 502 with
  adb's last line when the copy fails (a cancelled copy may leave a partial file on the phone). One push per phone at a
  time. The viewer: drop files on the phone picture → one by one with a progress line (bytes and percent to Orbit,
  then "Saving on the phone…"), Cancel; folders and files over 2 GB are refused up front; toast "Saved to Downloads on
  <phone>".
- `GET /api/devices/{id}/mirror/apps` → `{"apps":[{"pkg","label"}]}` — the launchable apps (MAIN/LAUNCHER), each
  package once, sorted by label (case-insensitive); a missing label is the package.
- `POST /api/devices/{id}/mirror/launch {"pkg":"com.android.chrome"}` → the app's launch activity on the phone's default
  display (the mirror shows it). 400 for anything not an application id (`[A-Za-z][A-Za-z0-9_]*` parts, two or more,
  ≤ 255 bytes); 502 `{"error":"couldn't open the app: …"}`.
- `GET /api/devices/{id}/mirror/icon?pkg=…` → `image/png` (48 px), 404 when it has none; kept by the agent while the
  mirror lives (`Cache-Control: private, max-age=3600`).
- The viewer: an *Apps* button (Ctrl+Alt+A) opens a searchable grid (name or package; accents ignored), recently
  launched first (pref `mirApps`, per phone, the last 8, with their names), icons or letter avatars; Enter in the
  search opens the first. A tile's pin makes the Home shortcut `phoneapp:<deviceId>:<base64url package>` (same form
  as `app:`; the agent's island accepts it too): it opens the mirror and launches the app once input is ready.
- Future (not in this version): each phone app in its own PC window (Android virtual displays, one screenrecord per
  display).

**Injector (phone side, inside the Orbit APK).** `dev.orbit.app.mirror.Injector`, started by adb as the shell user via
`app_process` (kept by R8). It reads one command per line on stdin and writes events on stdout:
- in: `down X Y` · `move X Y` · `up X Y` (X, Y floats 0..1) · `scroll X Y DX DY` (wheel notches, + = up / right) ·
  `key NAME` (names above) · `text <JSON string>` · `rotate` · `ping`; questions (v3.9; the agent asks one at a time
  and drops late answers): `apps` · `launch <package>` · `icon <package>` · `exists <JSON path>` · `scan <JSON path>`
  (paths only directly in `/sdcard/Download/`, names by the push rules; packages as above — anything else is
  `error bad …`).
- out: `ready` then `size W H ROT` (physical px of the default display, rotation 0–3) at start and whenever it changes,
  `pong`, `error <message>`; answers: `app <package> <JSON label>` per app then `apps end` · `launched <package>` or
  `launch-failed <package> <JSON why>` · `icon <package> <base64 PNG>` or `icon <package> -` ·
  `exists yes|no <JSON path>` · `scanned <JSON path>`.
- Apps come from PackageManager on a system Context (an ActivityThread made in the process, as scrcpy does;
  `queryIntentActivities` MAIN/LAUNCHER, `loadLabel`, `getApplicationIcon` drawn at 48 px); without one, from
  IPackageManager with package names as labels. `launch` runs `/system/bin/am start -a MAIN -c LAUNCHER -f 0x10200000
  -n <its launch component>` and `scan` `am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d file://…`
  (argument lists, no shell; Android 11+ indexes pushed files by itself anyway); `exists` is `File.exists()`.
- It injects with the platform's InputManager (reflection, as the shell user may), touch as a single-pointer
  finger, text as key events from the virtual key character map (characters it can't type are skipped and reported).
  It exits when stdin closes.

## 25. Calendar on the island, timers & Pomodoro, focus (v3.8)

Three small features that meet on the PC's island (docs/SYNC.md 2c: cards). Everything here is in memory only —
nothing below is written to disk, except the two island settings in 25.1.

### 25.1 Calendar (phone → PCs), meeting cards

**Phone.** Opt-in switch *Show my calendar on my PCs* (off by default; asks for `READ_CALENDAR` when turned on). It
reads the event instances of the next 24 h from every calendar the phone shows (`CalendarContract.Instances`,
`VISIBLE = 1`), skipping all-day events, cancelled ones and ones the user declined, at most 100, earliest first, and
sends them to its paired PCs (the same message to each PC it can reach, `to: "*"`; the PCs relay to their paired PCs
and dedupe by id) when the calendar changes (content observer, ≥ 10 s apart), every 15 min while the switch is on,
and once when it is turned on. Turning it off sends one empty list (PCs forget the phone's events).

`calendar_sync`, to `*`, body:

```json
{"events":[{"id":"812:1730800800000","title":"Standup","start":"2026-11-05T10:00:00Z","end":"2026-11-05T10:15:00Z",
            "location":"Room 4","url":"https://meet.google.com/abc-defg-hij","busy":true}],
 "at":"2026-11-05T09:41:07Z"}
```

- `id` ≤ 64 (the event id + its begin: stable while Android rebuilds its instances table), `title` ≤ 200 (empty → "Busy"), `location` ≤ 200, `url` ≤ 500 and `https://`
  only, `busy` = the event shows as busy (`AVAILABILITY_BUSY`). `start` < `end`; at most 100 events.
- Meeting link (phone, `MeetingLinks.find(location, description)`): the first match in the location, then in the
  description, of `https://meet.google.com/…`, `https://*zoom.us/…`, `https://teams.microsoft.com/…` /
  `https://teams.live.com/…`, `https://*.webex.com/…`; else the first other `https://` link; trailing `.,;:)>]"'`
  trimmed. `http://` links are never used.
- Permission: a paired phone only (like `contacts_sync`), trust `notify`. Never put into other phones' inboxes.
- PC: keeps each phone's latest list in memory (replaced by each message, dropped on unpair and 26 h after it
  arrived), merges the phones' lists (same title + start = one event), ignores events that ended.
- Ordering (also for `timer` and `focus`): an `at` ahead of the receiver's clock is taken as now + 2 s; an old `at`
  stays old (not raised to now − 5 min like other messages), so a late message never beats a newer change.

**Meeting card (PC).** `island.meetings` (bool, default true) and `island.meetingLead` (minutes 1–15, default 5) in
`GET/PUT /api/config` (`PUT` partial like the rest of `island`). `island.meetingLead` before an event starts, the
PC shows a `meeting` card (once per event and PC, and once more as "Standup now" at the start; × = not again): title "Standup in 5 min", text "10:00 – 10:15 · Google Meet"
(local times, then the link's service or the location), `Ends` = the start (the island counts down), buttons
**Join** (primary; only with a `url`: opens it in this PC's default browser) and **Snooze 2 min** (the card comes
back 2 min later, while the event hasn't started). The card goes 5 min after the start (or at the end, if sooner).
When the island can't show it (island off or snoozed, no island on this OS) the PC posts a notification instead.

**During a meeting** (start ≤ now < end, with a `url` or `busy`) the call island folds into its bar 5 s after the
calls last changed (`island.callHideAfter` if that is shorter): an incoming phone call doesn't cover the meeting,
the green bar still pulses and the mouse on it (or at the edge) opens it. On the Mac it folds into wings beside the
notch instead, which open when the pointer rests on them. Go: `IslandPrefs.Meeting`.

`GET /api/calendar` (local) → `{"events":[…merged, upcoming…],"next":{…}|null}`; the `calendar` event carries the
same body when it changes; `hello.calendar` too.

### 25.2 Timers and Pomodoro

A timer is the same object on every device:

```json
{"id":"a1b2c3d4e5f60718","label":"Tea","minutes":4,"pomodoro":false,"state":"running","phase":0,
 "ends":"2026-11-05T10:04:00Z","left":0,"by":"<device id>","at":"2026-11-05T10:00:00Z","focus":false}
```

- `minutes` 1–600: the timer's length, or a Pomodoro's focus length (default 25). A Pomodoro is 8 phases: even
  `phase` (0, 2, 4, 6) = focus (round `phase/2 + 1` of 4), 1, 3, 5 = a 5 min break, 7 = a 15 min long break; a
  plain timer has phase 0 only.
- `state`: `running` (`ends` = when the current phase ends), `paused` (`left` = ms left in the current phase,
  `ends` omitted), `done` (`ends` = when the last phase ended). `label` ≤ 48 (empty = "Timer" / "Pomodoro").
- Rolling forward is the same everywhere, without messages: while `running` and now ≥ `ends`: the next phase
  starts at the old `ends` (`ends` += its length), or after the last one `state` = `done`. Each device notices phase
  ends itself (card + sound on PCs, a notification on phones).
- `focus: true` = the timer of a focus session (25.3).

`timer`, to `*`, body = the timer (or `{"id","state":"stopped","at"}` = remove it). Newest `at` wins per `id`
(an equal or older `at` is ignored). Permission `media` (the "control" level, like SYNC 3). PCs relay and queue it
for phones like other messages. A device keeps at most 10 timers (oldest done ones go first) and forgets a `done`
one 10 min after it ended.

**PC API** (local dashboard session):
- `GET /api/timers` → `{"timers":[…]}` (rolled forward to now, oldest first).
- `POST /api/timers {"label"?,"minutes","pomodoro"?}` → `{"timer":…}`; 400 for minutes outside 1–600 (pomodoro:
  0 = 25).
- `POST /api/timers/{id} {"action":"pause"|"resume"|"add","minutes"?}` → `{"timer":…}` — `add` (default 5 min,
  1–60) lengthens the current phase; on a done timer it starts again with that many minutes. 404 unknown.
- `DELETE /api/timers/{id}` → `{"ok":true}`: stops it everywhere.
- Event `timers` `{"timers":[…]}` on every change; `hello.timers`.

**Island (PC).** A running or paused timer is a `timer` card `timer:<id>`: title = the label ("Focus 2/4 · Write
report", "Break 2/4", "Long break" for a Pomodoro), `Ends` = the phase end (mm:ss countdown), text "Paused · 12:30
left" when paused, buttons **Pause**/**Resume**, **+5 min**, **Stop**. When a phase ends, the card changes (and
opens again) and the PC posts a notification with the system sound ("Time's up", "Break time", "Back to focus");
when the timer is done, an `alert` card "Time's up" with **+5 min** and **Done** that stays for 2 min (Sticky: open
for 20 s, then waiting in the bar).

**Phone.** A running or paused timer is an ongoing notification with a countdown chronometer (`setWhen(ends)`,
`setUsesChronometer`, `setChronometerCountDown`) and Pause / Resume, +5 min, Stop actions (they send `timer` with
the change); a phase end posts a notification with sound.

### 25.3 Focus

One switch for every device: `POST /api/focus {"on":true,"minutes"?:25,"pomodoro"?:true}` (local session, or a paired
device with permission `media` — the phone's Home "Focus" chip) starts a focus
session — a timer with `focus: true` (a Pomodoro by default, else a plain timer of `minutes`) — and `{"on":false}`
ends it. `GET /api/focus` → `{"focus":{"on":bool,"device":"<who started it>","since":RFC3339,"timer":"<id>"}}`;
event `focus` with the same body; `hello.focus`. The Home shortcut and island shortcut id `focus` toggles it (starts
a 25 min Pomodoro).

`focus`, to `*`, body `{"on":bool,"device":"<id>","timer":"<id>","at":RFC3339,"calls":"starred",
"repeatCallers":true,"allowApps":["com.Slack"]}` (the last three: the starting PC's "Allowed during focus", below);
newest `at` wins; permission `media`. Every device (the starting PC included) applies it to itself and remembers what it changed, so ending it
puts back exactly that and nothing else:

| device | focus on | focus off |
|---|---|---|
| PC | pauses its own media if it plays; Do Not Disturb on where Orbit can switch it (`dndSettable`; Windows: docs/SYNC.md 4; not macOS) | plays the media it paused; DND off if it switched it on |
| phone | Do Not Disturb on (priority only; with DND access, counted as applied-from-sync so `dnd_sync` doesn't echo it); ringer to vibrate (a silent phone stays silent); pauses its media if it plays | ringer and DND back to what they were; plays the media it paused |

Focus ends when its timer is stopped or done (the device that started it sends `focus` off), from any device's
switch, or by itself 4 h after it started if no "off" ever arrives.

**Allowed during focus.** Config `focus` in `GET/PUT /api/config` (PUT partial): `allowApps` (≤ 64 Android package
names, `[A-Za-z0-9._]`, ≤ 128 each; `"sms"` = the phones' text messages), `calls` `"all"` | `"starred"` (default) |
`"none"`, `repeatCallers` (default true). While focus is on, a PC uses the policy from the `focus` message (its own
for what the message leaves out):
- mirrored notifications toast only for the allowed packages (and SMS toasts only with `"sms"`); everything else
  still lands in the notification list, silently. One-time-code cards (PROTOCOL 27) still show.
- an incoming call pops up (call island / toast) only when `calls` is `all`, or `starred` and
  the caller is a starred contact (the phone's `call` message carries `"starred": true`, or the number matches a
  starred contact from `contacts_sync`), or — with `repeatCallers` — the same number rang within the last 3 min. A
  held call stays off this PC until it ends.
- phones: Do Not Disturb with a matching policy (`PRIORITY_CATEGORY_CALLS` + starred / any senders, none for
  `"none"`; `PRIORITY_CATEGORY_REPEAT_CALLERS`; alarms, so timers sound), the previous policy put back after. Android
  DND has no per-app allowlist: `allowApps` only filters what the PCs show; the phone itself stays quiet.

`GET /api/focus/apps` (local) → `{"apps":[{"pkg","app"}]}`: the apps whose mirrored notifications reached this PC
(plus `sms`), for Settings → Focus.

## 26. Smart triggers (rules) (v3.9)

Each PC agent runs its **own** rules (config `rules`, at most 32): when a trigger happens and every condition holds,
the actions run in order, **once per occurrence**. Rules never travel between PCs; "When I sit at my laptop" lives
on the laptop.

### 26.1 Config and API

```jsonc
"rules": [{ "id": "r:1a2b3c4d", "name": "When I leave home", "enabled": true,
  "trigger": { "type": "leave_home", "device": "" },
  "conditions": [ { "type": "pc_idle", "min": 15 } ],
  "actions": [ { "type": "device", "deviceId": "*pc", "action": "lock" },
               { "type": "left_behind_alerts", "on": true },
               { "type": "device", "deviceId": "<desktop id>", "action": "sleep", "delaySec": 600 } ] }]
```

| trigger `type` | fields | fires |
|---|---|---|
| `leave_home` / `arrive_home` | `device` = a phone id, "" any of yours | a paired phone's `home_state` changes (26.2) |
| `active_on` | `idleMin` 1–240 (default 5) | input on **this** PC after ≥ `idleMin` without any (read every 5 s) |
| `battery_below` | `device` ("" = any device or accessory), `percent` 5–95 (default 20) | level < percent, not charging / plugged |
| `battery_full` | `device`, `percent` 50–100 (default 100) | level ≥ percent while plugged or charging |
| `accessory_connected` / `accessory_disconnected` | `device` (accessory id, `acc:` optional), `kind` (earbuds…), "" = any | a paired phone's `accessory_state` |
| `time` | `at` "HH:MM" (this PC's local time), `days` [0 = Sun … 6] (empty = every day), `windowMin` 0–720 | inside [at, at + max(windowMin, 1 min)), on a day in `days` (the day the window starts; a window may run past midnight) |

Conditions (≤ 8): `{"type":"pc_idle","min":1–1440}` (this PC idle that long), `{"type":"between","from":"HH:MM","to":"HH:MM"}`
(local time in [from, to), may cross midnight; from = to = all day). Actions (1–20), run in order, failures don't stop
the rest, this PC's own power actions last (like scenes):

| action `type` | fields | does |
|---|---|---|
| `device` | `deviceId` (or `"*pc"` = every online PC listing the action, this one last), `action` (any scene step action, 16), `delaySec` 0–3600 (delayable actions only), `value` (volume_set) | the device-action routing of scenes (16) |
| `scene` | `sceneId` | runs that scene: one of this PC's own (a scene that only another PC holds is never run by a rule or an island shortcut, only by hand from the dashboard or tray) |
| `island_alert` | `text` 1–200 chars; `{device}` / `{level}` are filled from the trigger | an `alert` card on this PC's island (id `rule:<rule id>`, 30 min) |
| `pause_media` | `target` `this` (default) / `all` (every PC) | `pause_media` step(s) |
| `notifications_here` | — | this PC's `notify` on + takes notifications (26.4) |
| `left_behind_alerts` | `on` (required), `deviceId` (a phone; "" = every paired phone) | `left_behind_alerts` message (26.3) |

- `GET /api/rules` (local session, or a paired device with **scenes**) → `{"rules":[…]}`.
- `PUT /api/rules` (local only) `{"rules":[…]}` replaces the list: validated as above (400 with the reason), new ids
  `r:<8 hex>`, fields a type doesn't use dropped, defaults filled in. Answers the saved list. A config edited by hand
  is checked again when it runs: invalid or disabled rules are skipped.
- `GET /api/rules/log` (same as GET) → `{"runs":[{"time","ruleId","name","trigger":"Pixel 8 left home","ok","message":"done" | "1 of 3 done · <first error>"}]}`,
  newest first, the last 20, in memory only.

**Once per occurrence**: home and accessory events are keyed by (rule, phone, state, since/at); `active_on` by the
moment of input; `time` by (rule, window start) — inside the window the conditions are checked every 5 s until they
hold once; batteries per (rule, device) with a 5 % hysteresis: after firing, a rule fires again for that device only
once the level was back ≥ percent + 5 (below) or ≤ percent − 5 (full). The first reading of a battery only arms the
latch (a battery already low when Orbit or the rule starts doesn't alert). For event triggers the occurrence is used
up even when a condition fails. Home / accessory events whose `since` / `at` is more than 10 min old only update the
state (a phone's late retry never locks your PCs hours later). The phone chooses `since` / `at`, so: a home or
accessory event fires only when the state changes (a new `since` / `at` for the same home / connected state is
ignored; a first report counts as a change); one rule runs at most once a minute per phone for these events; at
most 2048 occurrence keys and 256 accessory states are remembered (the oldest dropped first).

### 26.2 Phone → PC messages

Sent by the phone to `"*"` through its home PC (`POST /api/msg`), forwarded to every paired PC as usual and **never
queued in other phones' inboxes**. A PC uses them only when `from` is a paired phone (permission `notify`, like other
phone messages).

| type | body | when |
|---|---|---|
| `home_state` | `{"home":true,"since":"<RFC 3339>"}` | the phone's decision changes; resent (same `since`) until a PC accepted it |
| `accessory_state` | `{"id":"bt:AABB…","name":"Buds","kind":"earbuds","connected":true,"at":"<RFC 3339>"}` | a bonded accessory the phone lists connects / disconnects (ACL) |

Home / away (phone, no location permission): a list of **home Wi-Fi** networks (≤ 8), each a fingerprint of the
network — IPv4 prefix + default gateway (+ DHCP server where Android reports it; it must agree only when both sides
know it). Entries are learnt when a request to a paired PC succeeds over the home-network transport (20.1) on that
Wi-Fi, or added with "This Wi-Fi is home" (phone Settings → Home Wi-Fi; removing a learnt one stops it being learnt
again). **Home** as soon as a connected Wi-Fi matches; **away** after 2 min without a match. No entries → no decision,
nothing sent. The label shows the Wi-Fi name only when the phone already may read it ("Show Wi-Fi name"); otherwise
"Wi-Fi 192.168.1.0/24". Weakness: common router defaults (192.168.1.0/24, gateway .1) look alike.

### 26.3 PC → phone

`left_behind_alerts` `{"on":bool}` to one phone: its master switch for left-behind alerts (12; default on). Off: no
accessory or other-phone left-behind alert is armed or raised; the per-accessory switches keep their own state. The
phone accepts it only from a paired PC.

### 26.4 Notifications "here"

`notifications_here` switches this PC's existing setting on (`notify`) and makes it the claimant: it sends
`rules_here` `{"what":"notifications","at":"<RFC 3339>"}` to every online paired PC (addressed to each, accepted only
from a paired PC; newest `at` wins). While a claim is less than 12 h old and its PC is online, the other PCs keep
mirrored notifications in their feed but don't toast them.

Claims live in memory (a restart forgets them).

### 26.5 A device left home (optional)

A phone leaving its home Wi-Fi while the rest of the household's devices stay home is not the user leaving, so no
trigger fires and no left-behind alarm sounds. With config `leftHomeNotice` (PUT `/api/config`, local; default off)
each PC shows a notification "<phone>: Left the home network" when a paired phone's `home_state` changes to away
(fresh, as for `leave_home`) and:

- this PC is connected to one of its **trusted home networks** (the `lan.networks` list; `lan.anyNetwork` does not
  count), and
- no other paired phone went away within 10 min of it (phones leaving together = the user left).

Whether the phone was unlocked or locked does not matter: away is decided from its Wi-Fi only. Dashboard: Settings →
Connections → "Tell me when a device leaves home".

## 27. Clipboard history, codes on the island, send to a device (v3.10)

### 27.1 Clipboard history (each PC agent)
- The agent keeps the last **50** clips (text; images since v4.9: section 41), newest first: this PC's own copies (the clipboard listener of 15, which
  now runs while *Clipboard sync* **or** *Clipboard history* is on) and clips received from paired devices
  (`clipboard` Msgs, auto or sent on purpose, once applied; `share` `text`). Each clip ≤ **64 KB** (bigger ones are
  not kept), with `from` (device id; this PC's own id for local copies) and `fromName`. Equal text = one clip: it moves
  to the top, keeps its id and pin, takes the newer source and time. Up to **10** pinned clips are kept beyond the 50.
- Never kept: clips marked private (the privacy formats of 15 / 19.6, `org.nspasteboard.*` on macOS — the text isn't
  even read), Orbit's own writes (a received clip seen again by the listener, a clip copied from the history, a
  one-time code from 27.2: their hash is remembered as in 15), clips with *Clipboard history* off.
- Storage: `%LOCALAPPDATA%\Orbit\clips.bin` (macOS `…/Orbit/data/clips.bin`) = `platform.ProtectSecret(JSON
  {"v":1,"items":[ClipItem]})` — DPAPI (current user) on Windows, the Keychain AES-256-GCM key on macOS (same as
  pairing tokens), written 2 s after a change (tmp + rename, 0600), deleted when empty. Other OSes: memory only.
  An unreadable file is ignored (a new history starts). Turning the history off forgets every clip (pins included)
  and deletes the file. Clips are never logged and never leave the PC except by an explicit send.
- Config: `clipHistoryOff` (default false = on), `otpIslandOff` (27.2), both changed only through this API.

Local endpoints (dashboard session only, 19.7 **local**):
- `GET /api/clips?q=` → `{"on","otpIsland","stored":bool,"max":50,"pinMax":10,"items":[{"id","text","from","fromName",
  "time","pinned"?,"size","truncated"?,"self"?}]}` — pinned first, then the rest, each newest first; `q` matches text
  or device name (case-insensitive, ≤ 256 B). `text` is capped at 4 KB (`truncated`, `size` = full bytes).
- `POST /api/clips/{id}/copy` → puts the full clip on this PC's clipboard; its hash is remembered first, so it is
  neither synced again nor re-added. 404 = gone.
- `POST /api/clips/{id}/pin {"pinned":bool}` (no body = pin) → `{"ok","item"}`; 409 with 10 pins.
- `POST /api/clips/{id}/send {"to":"<device id>"|"*"}` → the clip as a `clipboard` Msg (not `auto`), like
  `POST /api/clipboard`; 404 unknown device.
- `DELETE /api/clips/{id}`; `DELETE /api/clips` (unpinned ones; `?pinned=1` everything).
- `PUT /api/clips/settings {"history"?:bool,"otpIsland"?:bool}` → `{"ok","on","otpIsland"}`.

Dashboard: Ctrl+K then `clip …` / `clips …` / `v …` — or Ctrl+Shift+V inside the palette — lists clips (Enter copies);
the *Clipboard history* sheet searches, pins, copies, deletes and sends a clip to a device; Settings → Clipboard has
the two switches and *Clear history*.

### 27.2 One-time codes on the island
- A paired phone forwards codes only with its **"Forward one-time codes"** on (19.6, default **off**: the phone
  redacts them to `••••••`, so the PC finds nothing). PC setting **"Show codes on the island"** (`otpIslandOff`,
  default on) — so codes show only when the phone forwards them.
- On a mirrored `notification` (title + text, capped as in 19.6) and an inbound `sms` body, the agent runs the
  one-time-code search (`otpCode`, the toast's *Copy code* pattern). A code → island card (`ShowCard`):
  `{"id":"otp","kind":"otp","icon":"key","title":"Code from <app | SMS sender>","text":"<code>","secret":true,
  "until":now+2 min,"buttons":[{"id":"copy","label":"Copy","primary":true},{"id":"dismiss","label":"Dismiss"}]}`.
  One card: a newer code replaces it.
- **Copy** sets the clipboard **private**: Windows adds `ExcludeClipboardContentFromMonitorProcessing`,
  `CanIncludeInClipboardHistory`=0 and `CanUploadToCloudClipboard`=0 (not synced by Orbit, not in Orbit's or
  Windows' clipboard history, not in the cloud clipboard); macOS adds `org.nspasteboard.ConcealedType` and
  `TransientType`. After **60 s** the clipboard is emptied if it still holds that code. Codes are never logged.

### 27.3 Send to a device
Targets = paired phones and PCs (this PC and accessories never; PCs need this PC's token for them), online first.
Text goes as a `clipboard` Msg; a lone http(s) link as `share` `url` (the device offers Open). Files as the dashboard
sends them, announced with `share` `file` (`via` = this PC). Since 4.9 a file on this PC goes by reference, not a
copy (`files/<id>.ref`, 43.2), a folder as its files (43.3), and a send to an offline device waits in the queue
(43.4). Origin `local` (the user at this PC).
- **Tray**: *Send clipboard to* → *All phones* (as before) or one device (submenu refreshed every 30 s).
- **Island / Home shortcut** `send:<device>` (URI-encoded id, as `screen:`): sends this PC's clipboard (≤ 1 MB) to
  that device. The dashboard's `act:<device>:send_clip` pin runs the same on the island.
- **Ctrl+K**: "send clipboard to pixel" (the device action `send_clip`).
- **`Orbit.exe send --device <id> [--text <text>] [<file or folder>…]`**: at most 32 paths, each an existing regular
  file ≤ 8 GB or a folder (43.3), text ≤ 1 MB, id `[A-Za-z0-9._:-]{1,64}`. Exit 0 handed over, 1 Orbit didn't answer,
  2 bad arguments (also shown in a dialog). The pipe (19.4) carries 128 B, so the job is written to
  `%LOCALAPPDATA%\Orbit\send\<16 hex>.json` (0600, this user) and `send <16 hex>` goes over the pipe; the running copy
  reads and deletes it, checks it again and answers `ok` / `bad job` / `not ready`. Jobs older than 5 min are deleted
  unread. Not running → Orbit starts in the tray (`--background`) and the job is handed over once it listens (20 s).
  Toasts report "Sent to <device>" or what went wrong.
- **Explorer "Send to"** (Windows, installed copy only): one shortcut per send target (≤ 16) in the user's SendTo
  folder (`FOLDERID_SendTo`), `"<device name> (Orbit).lnk"` → `Orbit.exe send --device <id>` (Explorer appends the
  selected files), refreshed with the tray tooltip (30 s, rewritten only when the list changed): added on pairing,
  renamed with the device, removed on unpairing. Orbit only touches `* (Orbit).lnk` links whose arguments start with
  `send --device `. An entry the user deletes is remembered in `%LOCALAPPDATA%\Orbit\sendto.json` and not re-added
  while that device stays paired. `Orbit.exe uninstall` removes every entry and `sendto.json`.
- **Selected text**: copy it, then *Send clipboard to…* (tray or Ctrl+K). Orbit adds no keyboard hook, no context-menu
  shell extension and no browser extension for it.
- **macOS**: no Services / Share-sheet entry (it needs an app extension or an NSServices provider with its own
  pasteboard handling; not worth it yet); the menu bar has *Send Clipboard To* and `Orbit send …` works from a
  terminal while Orbit runs (the control socket instead of the named pipe).

## 28. Developer flow: commands with output, port bridge, job watch, wake to coding (v3.11)

New permissions (19.5): `commands` and `bridge`, both **ask** by default for every device (like `screen_*`, "Always
allow" keeps the trust level; `control` and `full` leave them on ask). Every endpoint below is PC ↔ PC over Tailscale
or the local dashboard; nothing here is reachable over the home network or Bluetooth transports.

### 28.1 Run a saved command with its output
- Only commands in the **target** PC's `config.json` `commands` (`{"id","label","run","args"}`; config only, never over
  the network). New optional fields: `"output": true` = run without a window (Windows `CREATE_NO_WINDOW`; elsewhere its
  own process group) with stdout+stderr piped back; `"killOnClose": true` = end it (with everything it started:
  `taskkill /T` / the process group) when the viewer goes away. Without `output` a command starts visibly, as a
  custom action always did.
- Status / devices: `customActions[]` gains `"output": true` for those commands.
- `POST /api/commands/{id}/run?stream=1` (dev; permission `commands`, checked after the id is known so the prompt
  names it: "Run “Build” and send its output back"). 400 without `stream=1`, 404 unknown id, 429 when 4 output
  commands already run there. 200 → `text/plain; charset=utf-8`, header `X-Orbit-Job: cmd<N>`; the output as it comes
  (chunks, not necessarily whole lines; stdout and stderr together; at most 1 MB, then one line
  `[Orbit: output stopped at 1 MB; the command keeps running]`), then a final line `{"exit":N}` (`"stopped":true` when
  Stop ended it). A command without `output` answers one text line and `{"started":true}`. Demo / dry-run: one line,
  `{"exit":0}`.
- While it runs the target PC's island shows a `job` card "Running <label>" / "for <device>" with **Stop**.
- `POST /api/commands/jobs/{job}/stop` (dev; only the device that started the run, or the local dashboard) → `{"ok"}`; 404 otherwise.
- Dashboard (local): `POST /api/devices/{id}/commands/{cmd}/run` → the same stream from that PC (as this PC; relayed
  chunk by chunk, always `text/plain`, `X-Orbit-Job` passed on), or this PC's own command; `POST
  /api/devices/{id}/commands/jobs/{job}/stop`. Closing the request = the viewer went away.

### 28.2 Port bridge
- Config `bridge: {"ports":[…]}` (default `[]`, ≤ 32, 1–65535, never Orbit's own ports). Local dashboard:
  `GET /api/devflow` → `{"bridgePorts":[…],"watchDownloads":bool}`; `PUT /api/devflow {"bridgePorts"?,"watchDownloads"?}`
  → the same (400 for a bad or own port).
- Target PC: `GET /api/bridge` (dev, paired PCs not denied `bridge`) → `{"ports":[…]}`.
  `GET /api/bridge/{port}` with `Connection: Upgrade`, `Upgrade: orbit-tcp` (devSoft `bridge`; paired PCs only, 403 for
  phones and for a port not listed; 426 without the upgrade headers; 502 when nothing listens) → `101 Switching
  Protocols` and the connection becomes a raw TCP pipe to `127.0.0.1:{port}` there. "Ask" prompts once per device and
  port, then holds for 10 min after the last connection (a page opens many). ≤ 32 open pipes per PC (429 beyond).
  A pipe ends when its port is no longer listed, when the PC is unpaired or its `bridge` decision narrowed (its
  "ask" grants go too), and on either side after 15 min without a byte either way.
- This PC (local): `GET /api/devices/{id}/bridge` → `{"ports":[what it shares],"open":[bridge…]}`;
  `POST /api/devices/{id}/bridge {"port","local"?}` → `{"device","name","port","local","url":"http://127.0.0.1:<local>"}`:
  listens on `127.0.0.1:<local>` (else the same port when free here, else any free one) and carries every accepted
  connection as one upgrade request through the agent client (`resp.Body` is the pipe); a connection from another
  Windows user is dropped. A connection whose first bytes are an HTTP/1 request (`METHOD ` start) must carry one
  `Host` that is `localhost`, `*.localhost`, `127.0.0.1` or `[::1]` (any port), else `421` and close (DNS rebinding);
  other protocols pass untouched; a client that sends nothing in 1 s gets the tunnel and is checked when it does.
  Temporary `Accept` errors are retried with back-off (5 ms → 1 s). `"error"` = why the other PC refused the last connection. `DELETE
  /api/devices/{id}/bridge/{port}` closes the listener and its connections; `GET /api/bridges` → `{"open":[…]}`. ≤ 16 open.

### 28.3 Watch a long job
- Phones are told with an `alert` message (10) `{"title","text","deviceId"}` to every paired phone; this PC also
  shows a `job` card for finished jobs (10 min).
- CLI, through the running instance's pipe (19.4; one line ≤ 128 bytes, text cut to fit):
  `Orbit.exe notify [--title T] <text>` → `notify <title>\x1f<text>`; `Orbit.exe done -- <command…>` runs the
  command in the current console (stdin/out/err inherited), passes its exit code on and sends
  `jobdone <exit> <ms> <name>` → "Finished: <name>" / "Failed: <name> (exit N)", "after 3 min 12 s on <PC>". Pipe
  answers `ok`, `not ready`, `empty`, `bad`. Orbit.exe is a GUI-subsystem program, so `cmd.exe` and PowerShell don't wait for it:
  use `start /wait Orbit.exe done -- …` (cmd) or `Orbit.exe done -- … | Out-Default` (PowerShell) to keep the prompt
  until the command ends.
- Downloads (config `watchDownloads`, default off): polls the user's Downloads folder every 5 s; a download is a
  `.crdownload` / `.part` / `.partial` / `.download` / `.tmp` name that goes away after ≥ 30 s while the file appears
  (same name without the extension, else a file that just appeared) → "Downloaded <file>". Cancelled downloads say
  nothing. File names only, never contents.
- Processes (local): `GET /api/procs` → `{"procs":[{"name","count"}]}` — this PC's top-level processes by name
  (this Windows session / `ps -x`; a process started by one of the same name is left out); no ids, paths or command
  lines. `POST /api/procs/watch {"name"}` → `{"id","name","since"}` (404 not running, ≤ 8); polls every 3 s until
  every one of those processes has exited → "Finished: <name>". `GET /api/procs/watch` → `{"watches":[…]}`,
  `DELETE /api/procs/watch/{id}`.

### 28.4 Wake to coding
- Shortcut id `code:<device>:<base64url app name>` (same encoding as `app:`; server `parseShortcutID` accepts it, the
  island hands it to the dashboard like `app:`).
- `POST /api/devices/{id}/code {"app"}` (local) → `application/x-ndjson`: `{"step":"wake"}` (offline: magic packet,
  a second one at 30 s), `{"step":"wait","sec":N}` until the registry sees it online (≤ 90 s, else
  `{"error":"… didn't come online in 90 s"}`), `{"step":"launch","command":"<label>"}` when **its** `commands` has one
  whose label or id matches the app (case and spaces aside; started with `POST /api/action {"action":"custom:<id>"}`,
  permission `power` there), else `{"step":"screen"}`; last line `{"ok":true,"launched":bool}` or `{"error"}`. This
  PC's island shows "Waking <PC>" / "Then <app> · 23 s" with Cancel meanwhile. The dashboard then opens the screen
  viewer on that app's window (`app:` behaviour). Shortcut editor: "Wake <PC> and open <app>" from that PC's commands
  and recent apps.

## 29. Phone ↔ PC media: phone mic, PC audio on the phone, audio handoff, screenshots, phone camera (v3.12)

<!-- §29 phone-pc-media: start -->
The phone is always the HTTP client (it reaches the PC over Tailscale, the home network or Bluetooth, 20); a PC
asks the phone to do something with an inbox message. Every stream is plain HTTP inside the same transports, with the
phone's device token. Bluetooth (≈ 1–2 Mbit/s) carries the mic and "Low data" listening only; the phone refuses the
camera, handoff and full-quality listening over it ("Needs Tailscale or the home network").

### 29.1 Kinds and permissions
| kind | what | PC permission (19.5) | default |
|---|---|---|---|
| `mic` | the phone's microphone → this PC's virtual cable (VB-CABLE "CABLE Input"), for apps on the PC that use "CABLE Output" as their mic | **`mic`** (new) | ask (every trust level; "Always allow" keeps the level) |
| `listen` | what this PC plays (WASAPI loopback of the default output) → the phone's speaker / headphones | **`listen`** (new) | ask (as `mic`) |
| `speakers` | what the phone plays (AudioPlaybackCapture, Android 10+) → this PC's default speakers ("Play on PC speakers") | `media` | as `media` |
| `camera` | the phone's camera → a viewer window in this PC's dashboard. **Not a webcam**: Windows only takes new cameras from drivers or registered COM media sources (out of scope); apps on the PC can't pick it | none beyond the ticket | only when this PC's dashboard asked (ticket) |
Only phones (kind phone/tablet) may open these; paired PCs get 403. A **ticket** (29.3) — minted when the user at this
PC started the link from the dashboard or the island — stands in for the PC-side permission once (the user at the
PC asked for it). The phone side always decides for itself (29.5).

### 29.2 Phone → PC
- `GET /api/phone/link` (any paired phone) → `{"cable":"CABLE Input"|"","loopback":bool,"speakers":bool,
  "perms":{"mic","listen","media":"allow|ask|deny"},"active":["mic",…]}` — what this PC can do (cable installed,
  loopback capture available (Windows), default speakers present) and this phone's decisions, for the PC card.
- `POST /api/phone/link {"kind","ticket"?,"low"?:bool,"mute"?:bool}` → the permission check (an `ask` prompts on the PC now, 30 s),
  then `200 {"stream":"<id>","kind","rate","channels","mic"?:"CABLE Input"}`. `stream` is single use, valid 30 s,
  bound to this phone. Errors: 403 denied / not a phone / bad ticket, 409 `{"error"}` no virtual cable (the install
  hint text: "Install VB-CABLE on <PC> (free, vb-audio.com/Cable), then pick “CABLE Output” as the microphone in your
  call app") or no loopback / no speakers, 400 unknown kind.
  Formats (`rate`/`channels`): `mic` 16000/1; `speakers` 48000/2; `listen` 48000/2, or 24000/1 with `"low":true`;
  `camera` → 0/0 (video).
- `POST /api/phone/link/mic?stream=…` body `audio/L16; rate=16000; channels=1` (PCM16LE), streamed (chunked) →
  played into the cable exactly like the remote mic (15). `POST /api/phone/link/speakers?stream=…` body
  `audio/L16; rate=48000; channels=2` → played on the default output. The PC answers `200 {"ok":true}` when the body
  ends; it ends the link early by closing the connection (the phone sees its write fail).
- `GET /api/phone/link/listen?stream=…` → `200`, `Content-Type: audio/L16; rate=<r>; channels=<c>`, body = PCM16LE
  interleaved, streamed until the phone closes it or the PC stops it. 10 ms packets; when nothing plays the PC sends
  silence (the clock keeps running); when the network falls behind the PC drops audio (never queues > 200 ms).
- **Echo guard** (`"mute":true`, listen only; the phone sends it by default): the PC mutes its default output when
  the stream opens — only if it wasn't muted — and the response carries `X-Orbit-Muted: 1` while this link holds the
  mute. The last listening phone to let go (stream ends any way, Stop, unpair, Orbit quits) unmutes it; a marker file
  (`listen-muted` in the data dir) makes the next start unmute after a crash. Mid-stream:
  `POST /api/phone/link/listen/mute {"on":bool}` → `{"ok":true,"muted":bool}` (409 not listening / couldn't mute).
  Some drivers silence the loopback too when muted: a phone that gets exact digital silence for 3 s while the PC
  reports media playing unmutes it again and stops asking for that PC ("<PC> silences Orbit too when muted").
  The phone side of `speakers` mirrors it locally: the phone mutes its own media volume while it plays on the PC
  (restored when the link ends or on the next app start after a crash), with the same silence check.
- `POST /api/phone/link/camera?stream=…` body `application/x-orbit-video` (20.6 records, below), streamed.
- `DELETE /api/phone/link/{kind}` → the phone's own Stop: ends that link on this PC at once.
- `POST /api/phone/screenshot` (perm `files`), headers `X-Orbit-Name: <percent-encoded file name>`, body = the image
  (PNG / JPEG / WebP, ≤ 25 MB, counted against the file quota, 19.6) → `{"ok":true,"saved":"<file name>"|"","clipboard":bool}`.
  415 when the bytes aren't one of those images (checked by signature, not by name). 409 when "Screenshots from
  phones" is off on this PC (the phone then falls back to a normal file share). Two are read at a time (503 after
  30 s waiting for a slot); a body that stalls 20 s or averages under 16 KB/s after the first 20 s → 408.
- Camera stream records (20.6 framing — `"OV"` · u8 type · u8 flags · u32 length · payload, big-endian):
  type 1 config JSON first and on every change, each followed by a key frame:
  `{"codec":"avc1.42e01f","w":1280,"h":720,"fps":30,"kbps":2500,"encoder":"c2.android.avc.encoder","hw":true,
  "facing":"back"|"front","torch":false,"rotation":0|90|180|270,"torchAvailable":bool}` (`w`/`h` = the coded
  size as encoded; `rotation` = clockwise degrees the viewer turns the picture to show it upright);
  type 2 frame (flags bit0 = key; payload = u32 captureMs · one Annex B access unit, SPS + PPS before each key frame,
  a key frame at least every 2 s); type 0 keep-alive every 2 s without frames. Max 1920×1080, 30 fps, 8000 kbps; the
  PC drops a stream whose record is > 4 MB or malformed.

### 29.3 This PC's dashboard and island (local)
- `GET /api/devices/{id}/link` (a paired phone) → `{"cable":"…"|"","loopback":bool,"links":{"<kind>":{"on":bool,
  "waiting":bool,"since"?,"error"?,"low"?}}}` — `waiting` = asked, the phone hasn't connected yet (ticket alive, 2 min).
- `POST /api/devices/{id}/link {"kind","op":"start"|"switch"|"torch","low"?,"facing"?:"front"|"back","on"?:bool}` →
  `start` mints a ticket (`kind` + phone id, single use, 2 min) and queues Msg `media_link` to the phone → `{"ok":true,
  "waiting":true}`; `switch` / `torch` (camera only, while it runs) just queue the message. 404 not a paired phone,
  409 `mic` without a cable (same hint), `listen` without loopback, `speakers` without a default output; 400 an
  unknown kind / op, `facing` other than front/back, `switch`/`torch` for another kind, `torch` without `on`;
  409 `switch`/`torch` while the camera isn't running.
- `DELETE /api/devices/{id}/link/{kind}` → ends that link here at once and queues `media_link {"op":"stop"}`.
- `GET /api/devices/{id}/camera` → `application/x-orbit-video`: the phone's camera records relayed as they arrive
  (config replayed first, then from the next key frame; a slow viewer skips to the next key frame instead of
  queueing). 404 when no camera stream runs for that phone; the response ends when the phone's stream ends.
- `GET|PUT /api/phone/screenshots` → `{"on":true,"clipboard":true,"save":true,"folder":"C:\\Users\\…\\Pictures\\Orbit Screenshots",
  "defaultFolder":"…"}`; PUT takes any subset (`folder` "" = the default; else an absolute local path, created on first
  use: on Windows a drive-letter path — UNC `\\server\share`, `\\?\…` and `\\.\…` device paths are 400; a stored one falls back to the default).
- Island: the media island's right-click menu shows **Play on this PC** when a paired phone's media is showing
  (→ `media_link {"kind":"speakers","op":"start","ticket"}` to that phone) and **Play on <phone>** when this PC's media
  is showing and a paired phone is online (→ `media_link {"kind":"listen",…}` to the phone seen most recently).
  A received screenshot shows an island `info` card "Screenshot from <phone>" with **Open** and **Copy** (an unsaved
  one keeps its bytes for Copy only while the card shows, and only the newest 3).

### 29.4 PC → phone: Msg `media_link`
Body `{"kind":"mic"|"listen"|"speakers"|"camera","op":"start"|"stop"|"switch"|"torch","ticket"?,"low"?,"facing"?,"on"?}`,
to one phone, expires from the inbox after 2 min (like `ring`). The phone acts only on messages from a paired PC
(`from` is one of its PCs) and passes `ticket` back in `POST /api/phone/link`.

### 29.5 Phone side
- Starting from the phone (its PC card: "Use as PC microphone", "Listen to <PC>" (+ Low data), "Play on <PC> speakers")
  needs no extra confirmation: the user tapped it. Started by a PC (`media_link start`): `listen` starts at once
  (it only plays sound) — if Android refuses a background start, a notification "<PC> wants to play its audio
  here · Listen" does it; `mic` and `camera` ask with a full-screen confirm (like telephony, 19.6) "<PC> wants to use
  your microphone / camera" with Allow / Deny and "Always allow <PC>" (remembered per PC, revocable in settings); the
  confirm is shown every time the app isn't in front, because Android starts mic/camera only from the foreground;
  `speakers` always needs the system's screen-capture consent (MediaProjection, once per session) via a confirm
  screen. Refused or unsupported (Android < 10, an app that disallows capture) → the phone says so and posts
  `DELETE /api/phone/link/{kind}` so the PC shows it.
- Each running link is a foreground service with a persistent notification and **Stop**: "Orbit is using your mic
  for <PC>" (type microphone), "Playing <PC>'s audio" (type mediaPlayback, media-style), "Sending this phone's audio
  to <PC>" (type mediaProjection), "Camera in use by <PC>" (type camera). RECORD_AUDIO / CAMERA runtime permissions
  are asked when first needed.
- Listening: AudioTrack (PCM16, low-latency mode where available), jitter buffer target 100 ms (80–120), drops
  what is beyond 250 ms behind, plays silence on underrun and re-primes.
- Screenshots: setting "Send new screenshots to <PC>" (default off; choose the PC). A MediaStore observer on images
  in a `Screenshots` folder (READ_MEDIA_IMAGES on 13+, READ_EXTERNAL_STORAGE below) sends each new one once
  (dedupe by MediaStore id + size; files older than 60 s at first sight are skipped) with `POST /api/phone/screenshot`.

### 29.6 PC agent as built (v3.12)
- Permissions: `mic` and `listen` are new in 19.5's list (after `bridge`); every trust level but `ask` still asks for
  them (like screen / commands / bridge), so "Always allow" sets `allow` without leaving the level. A ticket stands in
  for the PC-side decision once, `deny` included (the user at this PC asked). Without a ticket the camera is 403.
- `POST /api/phone/link` checks this PC can carry the kind (409) before any prompt; a denied phone-started link shows
  `error` "Not allowed on this PC" in 29.3's status. A phone may hold one unused stream id per kind (a new grant
  replaces it); `waiting` (29.3) = an unused ticket **or** granted stream id. `low` only applies to `listen`.
- Stream lifetimes: an upload (mic, speakers, camera) ends after 10 s without bytes; a `listen` or camera-viewer
  write that blocks 5 s ends that response. Links end at once when the phone is unpaired, when its permission for
  the kind is narrowed (allow → ask/deny, ask → deny; widening keeps them), on the other side's Stop and when the
  agent quits. A new stream for the same phone and kind replaces the running one. The 29.3 `error` says why a link
  ended by itself (stream lost, sound device gone, permission changed); a `DELETE /api/phone/link/{kind}` for a
  link this PC asked for that never connected shows "<phone> didn't start it".
- Listen: loopback of the default console output in its own mix format (WASAPI shared, follows a change of the
  default device), converted in Go to 48 kHz stereo PCM16 (linear resampling; front left/right of multichannel;
  mono doubled); "low" = pairs of frames of both channels averaged to 24 kHz mono. Packets go out on a 10 ms clock;
  more than 200 ms queued → only the newest 20 ms kept; a send that falls > 200 ms behind skips ahead.
- Speakers: 48 kHz stereo PCM16 to the default output (shared mode, Windows converts to the device's format), at
  most 160 ms queued. Mic: exactly the remote mic's playback into the cable (15).
- Camera: a config record must parse with `codec` `avc1.*`, the longer side ≤ 1920 and the shorter ≤ 1080 (portrait
  1080×1920 is fine), `fps` 1–30, `kbps` 1–8000, `rotation` 0/90/180/270; a frame before any config, a keep-alive with
  a payload, a frame payload < 5 bytes, a bad magic or an unknown record type are malformed — the PC answers
  `400 {"error"}` and drops the stream. At most 4 viewers per phone (429). A viewer queue over 90 records or 6 MB is
  dropped and resumes at the next key frame with the config in front of it.
- `POST /api/msg` with type `media_link` from a phone is 403; PCs may post it (forwarding to a phone's home agent).
- Screenshots: phones/tablets only (PCs 403), perm `files` checked after the phone check ("ask" prompts); the saved
  name is the phone's `X-Orbit-Name` cleaned like received files (19.6) with its extension replaced by the sniffed
  type's (`.png` / `.jpg` / `.webp`; no name → "Screenshot <date time>"), never overwriting ("name (1).png"), marked
  as downloaded. Copied to the clipboard only when the phone's `clipboard` permission is `allow` and the image is
  PNG or JPEG (≤ 40 megapixels; JPEG is converted to PNG; WebP is never copied): Windows gets CF_DIB + "PNG", macOS
  `public.png`. 413 > 25 MB, 429/507 quota or disk (19.6), 415 not an image. The island card lasts 2 min; with
  `save` off Copy uses the bytes in memory. Config `screenshots: {"off","noClipboard","noSave","folder"}` (all
  false/"" = the defaults); PUT folder must be absolute (400), its default = `<Pictures>\Orbit Screenshots`.
- Island: **Play on this PC** needs a default output, **Play on <phone>** WASAPI loopback, so neither shows on a Mac
  (no loopback or render path there yet). Only paired phones that report and are online count.
- Phone side, as built: "Always allow <PC>" is remembered per PC **and per kind** (allowing the mic doesn't allow
  the camera); `switch` without `facing` flips to the other camera; `listen` takes the format from the response's
  `Content-Type` (falling back to the `POST /api/phone/link` reply); `speakers` (AudioPlaybackCapture) also needs
  RECORD_AUDIO, so the phone asks for it along with the screen-capture consent; the "handoff" kind gated on Bluetooth
  is `speakers`; camera `captureMs` is the phone encoder's timestamp (wrapping at 32 bits), not the agent's clock.
<!-- §29 phone-pc-media: end -->

### 29.7 Earbuds on both the phone and the PC (v4.1.5)

Multipoint earbuds connected to the phone and to the PC don't take this PC's sound through the phone well: the PC's
own (muted) stream to them holds them. So for `listen`:
- The phone sends its current Bluetooth media output in `POST /api/phone/link`: `"out"` (address, when Android
  gives it) and `"outName"`. When one of this PC's outputs (22.3) is the same device (Bluetooth address of the
  endpoint, else its name), the PC makes it the default output and answers `200 {"kind":"listen","direct":true,
  "output":"<name>"}` — no stream. The phone shows "On <output> straight from <PC>" until Stop;
  `DELETE /api/phone/link/listen` switches the PC back to its previous output (unless the user picked another).
- Otherwise the stream runs as before; when the echo guard mutes the PC and its default output is Bluetooth, the PC
  first moves to another (non-Bluetooth) output for the link's length and moves back after it ends.

## 30. Home Assistant (MQTT) bridge (v3.9)

<!-- §30 ha-mqtt: start -->
Off by default. While it is on, this PC keeps **one outbound connection** to the user's own MQTT broker (usually
Home Assistant's Mosquitto add-on) and speaks MQTT 3.1.1 only (`internal/mqtt`: CONNECT with a clean session, QoS 0
and 1, retain, keepalive 30 s; no QoS 2, no persistent sessions, no MQTT 5). Nothing listens: Home Assistant never
connects to Orbit. Each PC with the bridge on publishes itself and the other devices it knows; with several PCs on
one broker each other device is published, and its commands run, by **one** of them (30.5).

### 30.1 Settings and the local API
- Config `mqtt: {"enabled":false,"url","username","password","ca","powerActions":false}`. `url` is `mqtt://host[:1883]`
  or `mqtts://host[:8883]` — no user info, path or query (400). `password` is protected like a paired agent's
  `outToken` (19.2: DPAPI on Windows, the Keychain-held key on a Mac; base64) and never leaves `config.json`:
  `GET /api/config` blanks it. `ca` (PEM, ≤ 64 KB, `mqtts://` only): the broker must chain to these certificates
  instead of the system roots. Certificate verification is never skipped; there is no "insecure" switch.
  `mqtt://` (no encryption) is only accepted for a broker on this PC, a private network or the tailnet (400, or a
  connection error when a name resolves to a public address); any other broker takes `mqtts://`.
- All local (the dashboard session on this PC; 403 for paired devices, even from loopback):
  - `GET /api/mqtt` → `{"enabled","url","username","set":bool,"ca","powerActions"}` — `set` = a password is saved.
  - `PUT /api/mqtt` with any subset, plus `"password"` (write-only; `""` forgets it; absent = unchanged) → the same.
    400: bad URL, a password without a user name, a CA that isn't PEM or with `mqtt://`, `enabled` without a URL,
    user name / password over 256 bytes.
  - `GET /api/mqtt/status` → `{"enabled","connected","broker":"host:port","error","entities":N,"since"}`; `error` is
    for people ("The broker refused the connection: bad user name or password", "The broker's certificate isn't
    trusted: add its CA certificate") and never contains the password.
  - `POST /api/mqtt/test` (same body as PUT, nothing saved; absent fields = the saved ones) → `{"ok":true}` or
    `{"ok":false,"error"}`: one CONNECT with client id `orbit<id>test` and no will, then DISCONNECT (≤ 12 s).
- Connection: client id `orbit<this PC's id>`, last will `orbit/<self>/availability` = `offline` (QoS 1, retained);
  `online` is published (retained) after every CONNACK and again whenever the topic is seen saying anything else
  while connected (an older connection's will published late), `offline` before a clean stop. A dropped connection is
  redialled with exponential back-off from 1 s to 2 min, each wait a random point in its upper half; a connection
  that lasted ≥ 1 min starts over at 1 s, a refused user name / password waits the full 2 min. Changing the URL,
  user name, password or CA reconnects; `powerActions` doesn't. Packets over 256 KB from the broker drop the
  connection.

### 30.2 Topics
`<tid>` is a device id when it is `[A-Za-z0-9_-]{1,64}`, else the id with other characters as `_` (cut to 40) plus
`_` and 8 hex digits of its SHA-256. `<self>` is this PC's `<tid>`.

| topic | retained | who | payload |
|---|---|---|---|
| `homeassistant/<component>/orbit_<tid>/<object>/config` | yes, QoS 1 | Orbit | discovery (below); empty = entity removed |
| `orbit/<tid>/state` | yes, QoS 1 | Orbit | `{"online":bool,"battery":N\|null,"charging":bool\|null,"media_title","media_artist","media_app","media_state","focus"?:bool}` |
| `orbit/<self>/availability` | yes (and the will) | Orbit | `online` / `offline` |
| `orbit/<self>/bridge/entities` | yes | Orbit | JSON array of the discovery topics it published, sorted |
| `orbit/<self>/bridge/devices` | yes | Orbit | JSON array of the other devices' `<tid>`s it knows (would publish), sorted (30.5) |
| `orbit/<tid>/cmd/<action>` | **never acted on when retained** | Home Assistant | `PRESS` (buttons), `ON`/`OFF` (focus) |

Orbit subscribes to `orbit/+/cmd/+` (QoS 0), its own `bridge/entities`, and every PC's `orbit/+/availability` and
`orbit/+/bridge/devices` (30.5); the retained list from an earlier run is
how entities of devices that went away meanwhile are removed (only topics of the shape above are ever cleared).
States are polled from the device list every 5 s and published only when they change.

### 30.3 Entities
Every device in the device list (`GET /api/devices`, hidden ones left out; at most 64) is one Home Assistant device
`{"identifiers":["orbit_<tid>"],"name","manufacturer":"Orbit","model":<kind>}`, `via_device` this PC's; each entity
has `unique_id` `orbit_<tid>_<object>`, `availability` = this PC's availability topic and `origin` Orbit + version.

| object | component | when | notes |
|---|---|---|---|
| `online` | binary_sensor, connectivity | always | this PC is always on while it publishes |
| `battery` | sensor, battery, % | the device reports one | stays (state `None` = unknown) once seen |
| `charging` | binary_sensor, battery_charging | with `battery` | |
| `now_playing` | sensor | the device has media (22) | title; attributes `artist`, `app`, `state`; "" when nothing plays |
| `lock`, `sleep`, `play_pause`, `next` | button | this PC, when it supports the action | |
| `shutdown`, `restart` | button | this PC, only with **"Allow power actions from Home Assistant"** (`powerActions`, default off) | turning it off removes them |
| `ring` | button | a phone (report) that lists `ring` | rings the phone (10) |
| `focus` | switch | this PC | ON = a 25 min Pomodoro focus (25.3), OFF = end focus |

### 30.4 Commands
- Only a command topic of an entity this PC currently publishes is accepted, with exactly its payload; anything
  else (other actions, custom commands, other PCs, retained messages delivered on subscribing) is dropped
  silently. At most 10 of one command and 30 in all per minute (more are dropped and logged).
- Buttons run through `POST /api/devices/{id}/action`'s own handler, as a caller **Home Assistant** whose permissions
  (19.5) are `power`, `media` and `ring` = allow and everything else deny (never ask): the same routing, validation,
  "respond first, act after" and action events (V3-API 2) as any other caller, and no relaying to other PCs. The
  focus switch calls the dashboard's focus on/off directly.
- The log says `mqtt: lock from Home Assistant: Desk is locked`; the broker URL is logged, the password never.
- Anyone who can publish to `orbit/<self>/cmd/#` on the broker can press these buttons: give Orbit its own broker
  user and restrict others with the broker's ACLs. Command topics carry no secret of their own: the broker's ACLs
  are what protects them.
- A power button (`shutdown`, `restart`) runs only while `powerActions` is on at the moment the command arrives.

### 30.5 Several PCs on one broker
Without coordination every PC would publish a shared phone's entities (retained configs overwriting each other) and
run its `ring` command, so the phone would ring once per PC. Ownership is decided from what the PCs leave on the
broker, without talking to each other:
- Each PC's other devices — everything but itself — are the `<tid>`s of its entities; it publishes them as
  `orbit/<self>/bridge/devices` (retained) and learns the others' lists and `availability` (retained; reset on every
  connect, at most 64 PCs remembered).
- An Orbit PC online on the broker speaks for itself: no other PC publishes its entities. Any other device is
  **owned by the online PC with the smallest `<self>`** (byte order) that lists it. Only the owner publishes its
  discovery and `orbit/<tid>/state` and accepts its command topics (30.4); the others drop them.
- When the owner goes offline (its will, or a clean stop) the next PC takes over and republishes; when a smaller one
  comes back, the current owner hands over **without clearing** the retained topics. A PC never clears a device's
  topics while another online Orbit PC lists it. For 3 s after connecting a PC publishes only itself, so the
  retained lists are in before it decides.
- Trade-offs: a PC that is online but can't reach the phone itself still owns it (pressing Ring sends the `ring`
  message through that PC's normal delivery, 10); PCs on Orbit before 4.0 publish no device list and still act on
  every shared command; anyone who may publish `orbit/+/availability` or `bridge/devices` can make the PCs hand
  entities to a PC that doesn't exist (restrict with ACLs as above).
<!-- §30 ha-mqtt: end -->

## 31. PC screenshots: to the phone, grabbed from the phone, quick access (v4.0)

<!-- §31 pc-shots: start -->
### 31.1 PC screenshots → phone (auto)
- PC setting `pcShots: {"on":false,"phone":"<phone id>"|""}` (GET|PUT `/api/pc/screenshots`, local only; `phone` must be
  a paired phone — 400 otherwise, and `on:true` without a phone is 400). GET (and PUT's answer) →
  `{"on","phone","phones":[{"id","name"}],"clipboard":bool,"folders":["…"],"status":""|"Off on <phone>"}`: `phones`
  = the paired phones to pick from, `clipboard` = Snipping Tool clips are watched too (Windows), `folders` = where new
  screenshots are looked for. A phone that is unpaired turns it off (GET reads `on:false`, `phone:""`). When on, the
  agent watches for new screenshots taken on this PC and sends each once:
  - Windows: new PNG files in the user's Screenshots folder (`FOLDERID_Screenshots`, PrtSc / Win+PrtSc / Snipping
    Tool auto-save) **and** a new image placed on the clipboard by the Snipping Tool / Win+Shift+S (clipboard
    sequence number change + an image format, ignoring images Orbit itself put there, debounced 500 ms).
  - macOS: new files in the screenshot location (`defaults read com.apple.screencapture location`, else Desktop)
    named like the system's screenshots, created ≤ 60 s ago.
  - Dedupe for 10 min (a snip that is both saved and copied goes once); files > 25 MB skipped.
  - As built: folders are listed every second (no change notifications); a new file goes once its size and time
    stood still for one listing, if modified ≤ 60 s ago (files already there when watching starts never go); links,
    folders and hidden files are skipped, the bytes must sniff as PNG / JPEG. The dedupe key is a SHA-256 of the
    **decoded pixels** (width, height, RGB; alpha ignored), not of the bytes: the PNG the Snipping Tool saves and the
    bitmap it copies differ byte for byte. A clipboard image counts only when the clipboard owner's process is
    `SnippingTool.exe`, `ScreenClippingHost.exe` or `ScreenSketch.exe` (a browser's "Copy image" never goes), never for
    clips marked private (19.6), read as the registered "PNG" format, else CF_DIBV5 / CF_DIB (24/32-bit), sent as PNG
    named `Screenshot <yyyy-mm-dd HHMMSS>.png`. macOS: a name like the system's (Screenshot / Screen Shot / a few
    translations) or Spotlight's `kMDItemIsScreenCapture` attribute; clipboard screenshots aren't watched.
- Delivery: Msg `pc_shot` to the phone `{"name":"Screenshot 2026-11-05 013210.png","size":N,"sha256":"…","mime":
  "image/png","fileId":"…","via":"<this PC>"}`, **then** the bytes as a normal `share` `file` Msg (27.3: staged in
  this agent's uploads for 2 h, the phone fetches `GET /api/files/{fileId}` from `via`; 19.6's total quota applies)
  with exactly the same `name` and `size`; the phone pairs the two by sender + name + size and checks `sha256`. The phone
  saves it to MediaStore `Pictures/Orbit` (album "Orbit"), shows a notification "Screenshot from <PC>" with
  Open / Share / Copy; never on the lock screen with content (VISIBILITY_PRIVATE).
- The phone may refuse (setting "Receive PC screenshots" on the phone, default on once the PC side is turned on).
  The phone is only an HTTP client, so "off" is a Msg back: `pc_shot` to the PC with
  `{"sha256","name","status":409,"error":"Off on <phone>"}`, and the phone drops the file. The PC acts on it only from
  the phone it sends to: its settings' `status` reads "Off on <phone>" and the island shows an `info` card once (not
  per screenshot); saving the settings clears it.

### 31.2 Grab a PC's screen from the phone
- `POST /api/screen/shot` (paired **phone or PC**, permission `screen` = view (19.5); `ask` prompts on the PC)
  `{"display":"primary"|"all"|"<display id>","format":"png"|"jpeg"}` → `200 image/png|image/jpeg` body (≤ 40 MB).
  403 without the permission, 409 while the PC is locked / on the secure desktop ("<PC> is locked"), 429 more than
  6 per minute per device.
  - As built: `screen_view` is the permission (19.5 has no `screen`); 403 also when screen control is off on the PC.
    An empty body = primary PNG; `<display id>` = the monitor `index` of `GET /api/screen/info`; `all` = every display
    at its desktop position (Windows; macOS: side by side, left to right). The rate limit counts every try, before
    the lock check and the prompt, so a device can't flood the consent dialog. "Locked" = the input desktop isn't
    `Default` (Windows: lock screen, UAC, Ctrl+Alt+Del) / `CGSSessionScreenIsLocked` (macOS); a capture that fails
    there is 409 too. A PNG over 40 MB is sent as JPEG (quality 90); still over → 413. The local dashboard may grab
    its own PC (no permission, same limit and card).
- Every grab shows an island `info` card on that PC: "Screenshot taken by <device>" (8 s), and is logged.
- Phone UI: "Screenshot" action on a PC's card and a Quick Settings tile "Screenshot PC" (the last-used PC; long-press
  picks). Saved to `Pictures/Orbit`, notification with Open / Share.
- Dashboard (another PC): "Screenshot" in a PC's device page and Ctrl+K "screenshot <PC>", saved to that PC's
  Pictures\Orbit Screenshots (the §29 folder) and shown as an island card with Open / Copy.
  As built: `POST /api/devices/{id}/screen/shot {"display","format"}` (local) asks that PC's `/api/screen/shot` with this
  PC's token and answers `{"ok":true,"name","path"}` (the other PC's errors relayed; 501 when it predates 4.0). Saved
  as `<PC name> <yyyy-mm-dd HH.MM.SS>.png|jpg` into the folder (even with saving phone screenshots off; quota 19.6),
  card "Screenshot of <PC>" with Open / Show / Copy. Shown only for online PCs whose screen is shared (caps `screen`)
  while the screen module is on.

### 31.3 Quick access on the PC
- The received-screenshots folder (§29.3 `folder`) is pinned: Windows — Explorer Quick Access pin (shell verb
  `pintohome`, once; unpinned if the user turns saving off). As built: pinned when the first phone screenshot is saved
  there (not at install), remembered in config `screenshots.pinned`; turning saving or screenshots from phones off,
  or choosing another folder, unpins it with `unpinfromhome` (the new folder is pinned with its first screenshot); a pin
  the user removes isn't re-added; macOS — Finder sidebar is not scriptable without
  private API, so a Dock-less alias is not attempted; instead the tray / menu bar gets **Open phone screenshots**.
- Island card "Screenshot from <phone>": **Open** opens the image itself (default viewer), **Show** opens the folder
  with the file selected (`explorer /select,` / `open -R`), **Copy** copies the image.
- `GET /api/phone/screenshots/latest` (local) → `{"name","path","from","at"}` or 404; Ctrl+K "latest screenshot"
  opens it (`POST /api/phone/screenshots/latest/open` local). Paths are always inside the folder (no traversal).
  As built: the latest is the newest saved this session (a phone's, or one grabbed from a PC: `from` = its name) while
  it is still a regular file directly in the folder, else the newest PNG / JPEG directly in the folder (`from` ""). Links
  (symlinks, junctions) and subfolders are never followed or returned. The island card of a received screenshot has
  **Open**, **Show** and **Copy** (an unsaved one: Copy only).

### 31.4 Any device to any devices; Copy first (v4.0)
- Targets are a **list**, on every device: PC setting `pcShots.targets: ["<device id>",…]` (paired phones **and** paired
  PCs; replaces `phone`, which is read once as `[phone]` and dropped); phone setting "Send new screenshots to"
  becomes a multi-select of its PCs **and** the phones it is linked with (PHONE-LINK). Empty list = off.
- PC → PC: the sending PC posts the image to each target PC with `POST /api/phone/screenshot`-equivalent
  **`POST /api/shots/in`** (paired PC peers; permission `files`, quota 19.6; same signature sniff and 25 MB cap;
  headers `X-Orbit-Name`, `X-Orbit-From-Kind: pc`) → saved per the receiving PC's §29.3 settings.
  PC → phone: `pc_shot` + share (31.1). Phone → PC: §29.2 `POST /api/phone/screenshot` to each PC target.
  Phone → phone: over the phone link (PHONE-LINK; the receiver's own phone-trust applies; a `ask` prompts), Msg
  `pc_shot`-shaped `phone_shot` + the existing phone-link file transfer; the receiver handles it like 31.1.
- Each target is sent once per screenshot (dedupe 31.1 applies per target); a failing target doesn't hold up others;
  at most 4 targets × 1 in flight per sender.
- Receiving UI, everywhere: **Copy** is the first (primary) action. PC: island card "Screenshot from <device>" with a
  small thumbnail and **Copy** (primary) · Open · Show. Phone: notification "Screenshot from <device>" with **Copy** ·
  Open · Share (VISIBILITY_PRIVATE, redacted public version). Copy puts the image on the clipboard (PC: CF_DIB +
  PNG; Android: ClipData with a content URI from the app's FileProvider, image/png).
- Phone → phone without a phone link: Msg **`phone_shot`** `{"name","size","sha256","mime"}` (31.1's `pc_shot` fields
  without `fileId`/`via`) posted to a PC both phones are paired with, addressed to the other phone, then the bytes as
  the existing `share` `file` Msg; the receiver pairs them as in 31.1. The PC only relays it: phones only (403 from a
  PC or the dashboard), `to` must be another phone paired with that PC (400 for `*`, itself, a PC), permission
  `files` of the sending phone, `from` = the authenticated phone, origin `remote`, inbox expiry like `share` (10 min).
- As built (PC, v4.0): `GET|PUT /api/pc/screenshots` (local) → `{"on","targets":["<id>"],"devices":[{"id","name",
  "kind":"phone"|"pc","status":""|"Off on <device>","error":""}],"clipboard","folders"}`; PUT `{"on"?,"targets"?}`:
  every id a paired phone/tablet or PC (400 otherwise, and for more than 8 or `on:true` with none; duplicates dropped;
  `targets:[]` alone = off). Unpaired targets drop out (all gone = off). `status` = the target refused (a phone's
  `pc_shot` 409, a PC's 409: "Screenshots from phones" off there; an island card once per target), `error` = the last
  failure ("Couldn't reach <PC>", 401 "pair them again", 404/405 "needs a newer Orbit"); a success or saving the
  settings clears both. Phones share one staged copy; PCs get it in the background, one screenshot at a time per PC,
  ≤ 4 PCs at once, ≤ 4 waiting per PC (more are skipped). `POST /api/shots/in` = §29.2's handler for paired PCs only
  (403 for phones and the dashboard), card icon `monitor`. The island card has no image field, so no thumbnail;
  its buttons are Copy (primary) · Open · Show (unsaved: Copy only), and every clipboard write of a received
  screenshot is a private clip (Windows: the 27.2 markers; macOS: concealed + transient types), never in Windows
  clipboard history, cloud clipboard or Orbit's sync / history.
<!-- §31 pc-shots: end -->

## 32. Left-behind alerts on every device (v4.1.3)

A phone that notices something left behind — an accessory (12) or another paired phone (PHONE-LINK 4) — no longer
only notifies itself: it sends `left_behind` to `*` (permission notify; PCs relay it to every PC and phone inbox).

```jsonc
{"id":"acc:bt:AA:BB…","on":true,"item":"Galaxy Buds","kind":"accessory|phone","owner":"<phone id>","ownerName":"Pixel",
 "place":"where it disconnected at 14:05, 350 m away","why"?:"Left home Wi-Fi without Galaxy Buds · 350 m away",
 "lat":52.5,"lon":13.4,"at":RFC3339}
{"id":"acc:bt:AA:BB…"|"*","on":false,"at":RFC3339,"by":"<who answered>","snoozeUntil"?:RFC3339}
```

- **Shown big everywhere.** Phones: a full-screen activity over the lock screen (notification channel
  `left_behind`, full-screen intent; opened directly when the phone is unlocked) with a short double beep on the alarm
  stream (raised to 60 % of its maximum while it sounds if it was lower, put back after) and a repeating vibration.
  PCs: the dashboard window opens borderless over the whole monitor (`POST /api/app/window {"mode":"full"}`) with the
  alert, a sticky island card, and a double beep every 1.5 s (made in memory: PlaySound on Windows, afplay on macOS).
  Sound and vibration stop after 3 min; the alert stays until it is answered (or 6 h).
- **Answered on one device, gone on all.** "It's with me / I know where" sends `on:false` with the alert's `id`;
  every device clears it and ignores a later copy of the same id. On the phone that noticed an accessory it also
  mutes that accessory until it connects again (as "They're with me" did).
- **Global snooze.** "Snooze all 1 h" sends `{"id":"*","on":false,"snoozeUntil":now+1h}`: every open alert goes and
  every device drops new alerts until then (at most 24 h ahead) — for walking in and out of range.
- PC API (local session): `GET /api/left-behind` → `{"alerts":[…newest first],"snoozeUntil"?}`, also `hello.leftBehind`
  and event `left_behind`; `POST /api/left-behind {"id":"<id>"|"*","snooze"?:true}` answers here and on every device.

## 33. Pop-ups: only important phone notifications reach the system list (v4.1.4)

Every mirrored phone notification lands in Orbit's own Notifications (drawer, bell, `N`, tray count, taskbar badge)
as before. Only some also pop up as a system notification (Windows toast / macOS banner), so Windows' own list stays
this PC's and phone notifications are managed in Orbit.

- Config `popups` (PUT `/api/config`, local session; absent members stay): `{"mode":"important"|"all"|"none",
  "apps":[package…]}`. `mode` "" = `important`; `apps` at most 64 Android package names (or `sms`).
- `important` pops up a notification when its Android `category` is `call`, `missed_call`, `msg`, `alarm`,
  `reminder` or `event`, when its text carries a one-time code, or when its package is in `apps`. Received SMS count
  as `msg`.
- `none` keeps every phone notification and SMS in Orbit only; `all` pops up everything (the pre-4.1.4 behaviour).
- Applied after the existing gates: `notify` on, notifications not taken by another PC (26.4), focus (25.3).
  Orbit's own notices (calls popup, links, files, security, left-behind) are not affected.
- Dashboard: Settings → Modules → Notifications → "Pop up in Windows" Important / All / None, plus "Always pop up"
  apps (the app list of `GET /api/focus/apps`).
- Quiet hours and pause (v4.7): `popups.quiet` `{"hours":bool, "from":"22:00", "to":"07:00", "until":RFC 3339}`, per
  PC, not synced. `hours` on: every day from `from` to `to` on this PC's clock (`to` earlier than `from` = past
  midnight; empty times = 22:00 and 07:00). `until`: paused until then (at most 7 days ahead; a past time = not
  paused). PUT replaces `quiet` as a whole (no `until` = resume); 400 for a time that isn't `HH:MM`, equal times
  with `hours` on, or a longer pause. While either applies, a phone notification or SMS doesn't pop up here
  (checked first, in the same place as `mode`); it still lands in Orbit's Notifications. Two exceptions still pop
  up as `mode` allows: a notification or SMS with a one-time code (and its island card, 27.2) and one of category
  `call`. The call popup and island are not affected. Dashboard: "Quiet hours" and "Pause" ("1 hour", "Until
  tomorrow 8:00", Resume) under "Pop up in Windows".
- In Orbit only (v4.7.1): "Notifications from other devices" Pop up / In Orbit only, per device, not synced.
  - PC: `popups.inOrbitOnly` bool (PUT `/api/config`, absent = unchanged; default false = Pop up, `mode` decides).
    On: `mode` no longer applies. A phone notification or SMS pops up only when it is an SMS (`sms`, or a
    notification of a text app: `com.google.android.apps.messaging`, `com.samsung.android.messaging`,
    `com.android.mms`, `com.android.messaging`), of category `call`, carries a one-time code, or its package is in
    `apps`, which is the allowlist here (the same list as "Always pop up", at most 64 packages). The rest stays in
    Orbit's Notifications only, with no toast and no order card on the island (38); an allowed app keeps its card.
    Quiet hours are checked first, as above. The code card (27.2), the call popup and island, agent questions and
    calls, left-behind and Orbit's own notices are not affected. Dashboard: "Notifications from other devices" Pop
    up / In Orbit only above "Pop up in Windows" (hidden while In Orbit only), "Allowed to pop up" apps, and "Allow
    pop-ups" on an app's group in the Notifications drawer (adds its package to `apps`).
  - `alert` gains optional `kind` and `app`: `kind` `"app"` = a notification like an app's, named `app` (an
    AI agent's notification sent to all devices: the agent's name; a PC's job or download news to the phones:
    `"Orbit"`). No `kind` = one of Orbit's own notices (an agent's message, leave prep), which always pops up; older
    PCs send only that. A PC doesn't hush alerts from other PCs.
  - Phone (Settings → Modules → From other devices): In Orbit only, a mirrored notification from another device and
    an `alert` of `kind` `"app"` are listed in Orbit (Settings → Modules → Notifications in Orbit: newest first,
    device, app, time, title, text; swipe or ✕ dismisses here only; Clear all) but not posted, unless it is a text
    app's notification (the list above), of category `call`, carries a one-time code, or its key is allowed. The
    key is the notification's package, else the app name (`alert.app`); at most 64 keys. Approve from "Allowed to
    pop up" (apps seen in the list, a switch each) or "Allow pop-ups from <app>" on a listed item. Other phones'
    calls, Find / ring, left-behind, agent calls, pairing and consent prompts and Orbit's own status notifications
    are not affected. A `notification_removed` also drops it from the list. Mirrored notifications in the list stay
    in memory only, like before (19.6).

## 34. Appearance: theme and colour palettes (v4.1.6)

- Config `theme` (PUT `/api/config`, local; absent members stay): `{"mode":"system"|"dark"|"light",
  "palette":"mono"|"system"|"blue"|"violet"|"rose"|"amber"|"emerald"|"teal"}`. Defaults: `system`, `mono`
  (Orbit's monochrome). Fixed accents: blue #3b82f6, violet #8b5cf6, rose #f43f5e, amber #f59e0b, emerald #10b981,
  teal #14b8a6. `system` = the OS accent colour (Windows: `HKCU\Software\Microsoft\Windows\DWM` `AccentColor`,
  else `ColorizationColor`; macOS: `controlAccentColor`), read again whenever the dashboard gets focus.
- `GET /api/app/accent` (local) → `{"system":"#rrggbb"|""}`.
- Dashboard: `<html data-mode>` overrides `prefers-color-scheme`; `data-palette` + `--accent`, `--accent-text`
  (contrast-picked), `--tint` colour primary buttons, switches, selected segments, focus rings, selection and a faint
  glow at the top of the window. Settings → Appearance.
- Windows islands: the mode replaces "Choose your app mode"; the accent colours buttons, toggles, progress and focus
  on both islands (album art still tints the media island's body; cards and settings take the accent). macOS
  islands keep following the system for now.

## 37. First-run setup and pairing over Tailscale (v4.2)

The contract is [ONBOARDING.md](ONBOARDING.md) sections 2 and 3; this section records what the agent settled.
All routes are local dashboard session only (403 for paired devices).

**GET /api/setup** → `{"platform":"windows"|"darwin"|"linux","checks":[Check…]}`, always 200, within 4 s (3.5 s
budget). The slow parts — `tailscale status --json`, the firewall check, the `/health` self-probe — run
concurrently and are reused for 5 s; a successful fix drops the cache. Check order: `tailscale.installed`,
`tailscale.running`, `tailscale.login`, `tailscale.address`, `firewall`, `listen.tailscale`, `lan`, `os.<id>`…,
`autostart`, `phone.paired`. Rows that can't be judged because an earlier one failed say `unknown`.

- `tailscale.running`: `Running` ok; `NeedsLogin` warn with fix `tailscale.login`; `NeedsMachineAuth` / `Starting`
  warn; status error, `Stopped`, `NoState` bad with fix `tailscale.open`.
- `tailscale.login`: detail `<login> · <CurrentTailnet.Name>` (the tailnet part left out when it equals the login;
  a tagged node shows “tagged device”).
- `firewall` — Windows: the inbound rule named **`Orbit`** (the one the installer adds) for the running Orbit.exe:
  `dir=in action=allow protocol=TCP localport=<port> remoteip=100.64.0.0/10,fd7a:115c:a1e0::/48
  localip=<same> profile=any enable=yes`, read from the firewall store in the registry (no elevation). Missing,
  disabled or for another exe/port → bad, fix `firewall.allow` (one UAC prompt for `netsh advfirewall firewall
  add|set rule name=Orbit …`, the same `runElevated` helper the home-network rule uses; a declined prompt is
  `{"ok":false,"error":"Windows didn't allow the firewall rule (UAC declined)"}`). macOS:
  `socketfilterfw --getglobalstate`, `--getblockall`, `--getappblocked <exe>`; off, or on and Orbit not blocked →
  ok; block-all or Orbit blocked → bad; fix `firewall.open` opens
  `x-apple.systempreferences:com.apple.Network-Settings.extension?Firewall`. Elsewhere: `unknown`, no fix.
- `listen.tailscale`: `GET http://<this PC's 100.x>:<port>/health` must answer `ok` within 2 s. Fix
  `listen.restart`: re-reads the Tailscale addresses, closes and re-binds the Tailscale listeners (loopback stays),
  then refreshes discovery.
- `lan` (optional): ok while the home-network server listens (detail: its addresses); off → warn, fix `lan.on` (sets
  `lan.enabled` and `lan.allowed` — the click is the consent for the firewall prompt — and re-checks the transports);
  on but failing → warn with the reason, fix `lan.on` (“Try again”).
- `os.<id>`: from `GET /api/os/perms`; not granted → bad, fix `os.<id>` (only ids that list returns).
- `autostart`: `config.autostart`; off → warn, fix `autostart.on`; `unknown` where autostart isn't supported.
- `phone.paired`: detail = the paired phones' names.

**POST /api/setup/fix/{fix}** → 200 `{"ok":true,"checks":[…]}` (fresh checks); unknown fix (or the other OS's
firewall fix, or an unknown `os.<id>`) → 404 `{"ok":false,"error":"unknown fix"}`; the fix failed → 500
`{"ok":false,"error":"…"}`. Fixes: `tailscale.install` (opens https://tailscale.com/download), `tailscale.open`
(Windows: `tailscale-ipn.exe` next to the CLI; macOS: `open -a Tailscale`), `tailscale.login` (runs `tailscale
login` without a console, opens the sign-in link it prints, leaves it waiting up to 10 min; no link within 15 s →
error), `firewall.allow`, `firewall.open`, `listen.restart`, `lan.on`, `os.<id>`, `autostart.on`. `--demo`: every
fix answers ok and does nothing.

**POST /api/setup/test** → `{"results":[…]}` within 8 s (7.5 s budget, every target in parallel; one still running
at the end → `"error":"no answer in time"`). Targets: every paired device (`id`, `paired:true`, `ip` = the address it
was last seen at; none → `"error":"no Tailscale address known"`), then every tailnet phone not already listed
(`paired:false`). Each: `tailscale ping --c 1 --timeout 3s <ip>` (5 s cap, no console). Output parsing: the line
`pong from <name> (<ip>[, <port>]) via <via> in <duration>`; `via` = `DERP(<region>)` or `peer-relay(…)` →
`"via":"relay"`, anything else (an `ip:port` endpoint) → `"via":"direct"`; `ms` = the duration. The CLI's non-zero
exit for a DERP-only pong (“direct connection not established”) is ignored. Paired PCs must also answer `GET
http://<ip>:<port>/api/ping` (`app` = `orbit`): if Tailscale answers but Orbit doesn't → `ok:false`,
`"error":"Tailscale reaches it, but Orbit doesn't answer"`; if only Orbit answers (no CLI) → ok with the HTTP round
trip as `ms` and no `via`. Unreachable → `"error":"not reachable"`. `via:"lan"` is not produced yet.

**GET /api/pair/tailnet** → `{"phones":[{name, host, ip, os, online, paired}]}`: peers whose `OS` is
android/iOS (case-insensitive), never this PC; `name` = HostName, `host` = MagicDNS name, `ip` = the peer's IPv4;
online first, then by name; `paired` when a paired phone was last seen at one of its addresses or has its node id.
Tailscale not answering → `{"phones":[],"error":"Tailscale isn't running"}`.

**POST /api/pair/tailnet** `{"ip"}` → 400 unless `ip` is the IPv4 of one of those phones; 503 while Tailscale
doesn't answer. The code offered is the active pairing code when it has ≥ 60 s left and no wrong tries (so a QR
shown beside the list keeps working), else a fresh one (5 min, single use, `src` = `tailnet`) — the one-active-code
rule of 19.2 still holds, so a new code replaces the QR's. The address a code was offered to can pair only as a
phone with it (a PC kind from there is refused, also when the code is the dialog's own). The URI is `PairURI` with host = this PC's Tailscale IPv4
(plus `lan`/`bt` when on, as in the QR). The agent sends `POST http://<ip>:17801/orbit/pair-offer`
`{"v":1,"uri":…,"name":<PC name>,"kind":"pc"}` with a 4 s timeout, no proxy, no redirects. Phone 202/200 →
`{"ok":true}`; 409 → 409 `{"error":"busy"}`; 429, any other answer, or none → 502 `{"error":"Orbit isn't open on
that phone"}`.

## 36. Extensions (v4.2, removed in 4.8)

Orbit has no extensions since 4.8: Orbit and Forge are separate apps. The dashboard API `/api/extensions`, the
event stream `/api/x/v1/events`, panels, palette commands, `/api/x/v1/devices` and process extensions are gone (404).
`/api/x/v1` stays for Orbit's own MCP server only (40). A config.json written by 4.2–4.7 still loads: `extensions` is
dropped on the first load, and an enabled `orbit-mcp` entry becomes `agentLink` (agents stay allowed).

## 38. Orders on the island (v4.3)

Food, grocery and parcel orders placed on a paired phone show on each PC's island as a live card, the way delivery
apps show "Where is your order?" on the phone.

- **Phone** (`OrbitNotificationListener`): ongoing notifications are still never forwarded, except from the order
  apps in `DELIVERY_PACKAGES` (Zomato, Swiggy, Blinkit, Zepto, bigbasket, Dunzo, EatSure, Flipkart, Amazon, Myntra,
  JioMart, Uber Eats, DoorDash, Grubhub, Deliveroo, Instacart, foodpanda). `notification` gains `live` (the
  notification is ongoing) and `progress` / `progressMax` (its determinate bar; 0 = none). A change of the bar is a
  change (resent). A phone never mirrors a `live` notification from another phone.
- **PC** (`agent/internal/server/delivery_island.go`): a notification from one of those apps (same list) whose title
  or text names a stage — placed, preparing, on the way, arriving, delivered, cancelled (fixed phrases, so offers
  like "delivered in 10 minutes" match nothing) — or that is `live`, updates one `delivery` card per phone and app:
  "<App> · <stage>", the app's latest line, the progress (the app's own bar, else the stage), and a countdown plus
  "ETA h:mm" when the text says "in N min" ("arriving" more than 5 min out counts as on the way). A new stage
  opens the island; never backwards on the same notification. `live` updates never toast. Delivered: green, gone
  after 5 min. Cancelled, or the `live` notification removed before delivery: the card goes. × hides it until a
  later stage. Cards nobody updates go after 3 h.
- **Setting** `island.deliveries` (default on) and `island.deliveryStyle`: `bar` (a thin bar under the text),
  `steps` (one segment per step) or `wide` (default: a wider island, the steps named under a dotted track, the ETA
  under the countdown); `PUT /api/config` validates the style.
- (v4.4.7) Phone: for those apps, when the standard fields are empty or thin, the text also comes from the
  notification's lines, sub / info / summary text, a Live Update's short critical text, the ticker, and the text
  views of its own layout. PC: more Blinkit / Zomato phrases; a time with "your order / food / items …" and no
  stage word counts as on the way (arriving within 5 min); each order notification is logged by app and stage only.

## 39. Wake me before meetings (v4.4.6)

The PC that took notifications (PROTOCOL 26.4) wakes the user for each meeting from the phones' calendars (25.1):
an event with a link, marked busy, or a work meeting; never all-day events. `agent/internal/server/meetwake.go`.

- **Nudge** (`nudge`, default 30 min before): a question from the agent "Meetings" — "<title> at 10:00 (in 30
  min)", options I'm ready / Skip — as a toast and a sticky island card here, and an `alert` to every device whose
  title matches the agent inbox's (`Meetings: asks: …`), so the phone's notification gets Answer.
- **Call** (`call`, default 15): unless answered I'm ready, or when this PC has had no input for `awayAfter`
  (default 5 min): a new question escalated straight into an agent call (docs/NOTES.md 6) — an urgent island card here,
  `agent_call` on every paired phone. `priority` (default on) rings through Silent / DND / Focus.
- **Last call** (`last`, default 2): when this PC is still idle.
- **Work meetings** (a Teams / Zoom / Webex / Meet link, or one of `workWords` in the title or place) skip the
  nudge with `workCall` (default on): straight to the call.
- Skip (or dismissing a question), and Join or × on the meeting's island card, stop the steps for that meeting.
  0 minutes turns a step off; `off` turns it all off. Orbit started late runs only the latest step due.
- Settings: `GET/PUT /api/meeting-wake` (local only) `{off, nudge, call, last, awayAfter, priority, workCall,
  workWords}`; minutes 0..120, awayAfter 1..60, ≤ 30 words of ≤ 40 bytes. Config `meetingWake` (absent = defaults).

## 40. AI agents: Orbit's MCP server (v4.8)

`Orbit mcp` (agent/cmd/orbit/mcp*.go) is an MCP server on stdin/stdout that AI agents on this computer start
(Claude Code, Codex…). It is the only client of `/api/x/v1`; there are no third-party extensions.

- **Finding Orbit**: `<ConfigDir>/endpoint.json` `{"url":"http://127.0.0.1:<port>","version":"…","pid":n}`, written at
  every start (not in demo mode) to `%APPDATA%\Orbit` (Windows), `~/Library/Application Support/Orbit` (macOS),
  `~/.config/orbit` (Linux), removed at shutdown. A request carrying the token only goes to a loopback URL from that
  file whose `pid` still runs, never to the default port.
- **Guard on `/api/x/v1`**: loopback over the plain listener only (Tailscale, home network and Bluetooth → 403
  `forbidden`); any `Origin` header, or `Sec-Fetch-Site` other than `none`, → 403. A wrong or missing token → 401
  after the usual 250 ms failure delay (counted, never a lockout).
- **Connect** (once): `POST /api/x/v1/connect` with `X-Orbit-Extension: 1` (any JSON body; `Orbit mcp` sends
  `{name, version}`) → 202 `{request, poll, expiresIn: 300}`. Missing header → 403; a process of another OS user →
  403; at most 10 requests a minute (429, `Retry-After: 60`). A new request replaces the one still pending. Orbit shows
  a sticky island card "Orbit MCP — AI agents want to use Orbit" (id `xc:connect`) with **Allow** / **Deny**, and the
  same in Settings → Notes → For AI agents. `GET /api/x/v1/connect/{request}` with `Authorization: Bearer <poll>`:
  202 pending, 200 `{state: "allowed", id: "orbit-mcp", token: "orbx_<43 base64url>"}` once (then 404), 403 denied,
  404 unknown or expired (a wrong poll secret: 404 after the failure delay). Allowing replaces any earlier token.
  `Orbit mcp` keeps the token in `<ConfigDir>/mcp.json` (0600); several agent sessions share one request through
  `mcp-connect.json` next to it.
- **Stored**: config `agentLink` `{token: <SHA-256 hex>, addedAt}`; never in `GET /api/config` and never sent to
  other devices. Revoke deletes it: the token stops working at once and the next agent call asks again.
- **Dashboard** (local session only): `GET /api/agentlink` → `{connected, addedAt?, pending?: {request, at}}`;
  `POST /api/agentlink/pending/{request}` `{allow}` → `{ok}` (404 gone); `DELETE /api/agentlink` → `{ok}` (Revoke).
  Live: event `agentlink` (the same object) and `hello.agentLink`.
- **Routes** (Bearer token): `GET /me` → `{id, name, questions, orbit: {version, device, name}}`; `POST /notify`
  `{title, body?, id?, devices?: here|all, agent?}` (10 a minute); `PUT/DELETE /island/{card}` `{title, text?, icon?,
  accent?, ttl?, agent?}` (30 a minute, at most 3 cards, card id `x:orbit-mcp:<card>`); the agent messages (docs/NOTES.md
  6); `GET /presence` (12 a minute) and `POST /presence/calibrate` (3 a minute) (docs/PRESENCE.md); `/vault/…`
  (docs/NOTES.md 3). Over a limit → 429 with `Retry-After`.
- **Notifications** go into the feed as `{from: "x:orbit-mcp", fromName: <agent>, app: <agent>}` and as the
  dashboard's `notify` event; the toast's click (`orbit:x:…`) opens the notification centre. With `devices: "all"`
  every paired PC and phone also gets `alert` `{title: "<agent>: <title>", kind: "app", app: <agent>}` (33). Quiet
  hours, a pause, gaming mode and muting apply (docs/NOTES.md 6).
- **Questions and Forge**: `GET /api/x/v1/agent/config` (guard only, no token) → `{questions: "auto"|"orbit"}`, the
  user's "Questions from AI agents" (config `agents.questions`, "" = auto; `PUT /api/agent/settings {questions}`).
  `Orbit mcp` checks whether Forge is installed (Windows `%LOCALAPPDATA%\Programs\Forge` or `%APPDATA%\Forge`;
  macOS `/Applications/Forge.app`, `~/Applications/Forge.app` or `~/Library/Application Support/Forge`; Linux
  `~/.local/share/forge/bin/forge` or `forge` on PATH), at most every 30 s. Forge installed and `auto`: tools/list has
  no `ask`, the instructions and the descriptions of `reach_me`, `call_me` and `get_answer` send questions to Forge's
  `ask`, and `ask`, or `reach_me` with a `question`, answers a tool error: "Forge is installed: ask the user with
  Forge's `ask` tool. Use Orbit's call_me only when Forge's ask says you may escalate, or for an emergency."
  Everything else works as without Forge.

## 41. Images in clipboard sync (v4.9)

Copy an image on one device, paste it on the others. Images use the `clipboard` Msg of 15 with a reference instead
of text; the bytes never ride in the JSON relay (no base64 in phone inboxes or forwarded messages). They travel the
way shared files do (10, 27.3): staged in an agent's uploads and fetched with `GET /api/files/{fileId}`.

```jsonc
// clipboard, one Msg per recipient (never "*": see Who may fetch)
{"text":"","auto":true,"hash":"px:<64 hex>",
 "image":{"fileId":"9f…","via":"<agent id holding it>","size":123456,"sha256":"<hex of the PNG>","width":1920,"height":1080}}
```

- **Format**: always PNG with 8 bits a channel, ≤ **8 MB**, ≤ **16 megapixels** decoded (≤ 64 MB of RGBA; at most
  2 fetches at once on a PC). A bigger PNG is halved (area average, best compression) up to 3 times until it fits,
  else not sent; over 16 MP or 16-bit it is not sent (logged; a phone re-encodes a 16-bit PNG as 8-bit). `hash` is the
  **pixel key** (the 31.1 dedupe key: SHA-256 over width and height as big-endian uint32, then each pixel's R, G, B
  row by row, alpha ignored), prefixed `px:`. It shares the last-clip slot of 15 with text hashes.
- **What is sent**: a clip with text never sends its image (text wins: a spreadsheet's cells come with a picture of
  them). Private clips (15, 19.6 markers) are never read. Windows: the registered "PNG" format, else CF_DIBV5 /
  CF_DIB (24/32-bit). macOS: `public.png`, else `public.tiff` converted with NSBitmapImageRep. Linux: `image/png`
  through wl-paste / xclip (xsel can't; a clip marked `x-kde-passwordManagerHint` = secret is skipped).
- **Sender (PC)**: on a local change (the listener and debounce of 15) with no text: decode, compute the key, skip it
  when it is the last clip received or sent (echo), else stage the PNG as `files/<id>-Clipboard.png` (the 19.6 total
  quota, like 27.3), send the Msg with `via` = this agent, and delete the staged copy after **15 min** (the 2 h
  janitor otherwise).
- **Who may fetch**: the recipients of an image clip are the paired phones and PCs whose `clipboard` permission on
  the sending PC is **allow** (for `*`, automatic or sent on purpose; a device picked by hand gets it as picked).
  Each gets its own Msg (`to` = its id, so PCs never forward it elsewhere), and `GET /api/files/{fileId}` of that
  staged file answers 404 to every other device — a device with `files` allowed but `clipboard` denied included —
  and to everyone once the 15 min are over. Nobody allowed → nothing is staged (a manual send answers an error).
- **Sender (phone)**: never automatic. The Quick Settings tile, the notification / Messages "Clipboard" buttons and
  the app shortcut send the image when the clip's first item is a `content://` URI with an `image/*` type and no
  text; the share sheet offers **Copy to clipboards** for a single shared image. The phone converts it to PNG
  (sampled down to 16 MP, halved until ≤ 8 MB), uploads it with `POST /api/files` (`X-Orbit-Name: Clipboard.png`) to
  one PC, then posts the Msg (`auto` absent, `sha256` set) to **that same PC**, `via` = it. That PC accepts a `via`
  of itself only for an upload the sender itself made there (it remembers who uploaded what for the 2 h), and
  makes the upload an image clip as above: downloadable for 15 min by its own recipients other than the phone.
- **Receiver (PC)**: the 15 / 19 rules apply unchanged: `auto` only with *Clipboard sync* on, only from paired
  devices whose `clipboard` permission is allow (ask prompts only for clips sent on purpose). In addition `sha256`
  is required, and `via` must be the sender, the PC that relayed the message (`relayedBy`), or this PC holding the
  sender's own upload; anything else is refused (never another device's upload or a clip this PC staged). A clip whose
  `hash` is already the last one is not fetched. The fetch runs in the background (2 min limit; `via`'s
  `GET /api/files/{fileId}` with this PC's token — so the receiving PC also needs `files` there, which every trust
  level that allows `clipboard` gives), the size and SHA-256 must match and the bytes must decode as PNG within the
  limits. A newer clip (text or image) received or copied meanwhile wins: the late image is dropped. Applied as
  CF_DIB + "PNG" (Windows), `public.png` (macOS), `image/png` (Linux, needs xclip or wl-clipboard). Its key is
  remembered first, so the listener doesn't send it back. Sent on purpose → a quiet toast "Image copied to the
  clipboard · W × H" naming the sender.
- **Receiver (phone)**: `auto` only from a paired PC, with *Clipboard sync* on, and **not on a metered network**
  (`ConnectivityManager.isActiveNetworkMetered`); relayed clips sent on purpose follow the phone's own trust
  (PHONE-LINK; ask → "put an image on your clipboard"). `via` must be a paired PC. Fetched like 31.1's files, checked
  (size, SHA-256, PNG signature, ≤ 16 MP), written as the only file in `cache/clipimg/Clipboard-<ms>.png` (deleted
  after 15 min, when the next one comes, and on app start) and put on
  the clipboard as `ClipData(ClipDescription("Orbit", ["image/png"]), Item(content://<app>.files/clipimg/…))` from the
  app's FileProvider (Android 14+: `EXTRA_IS_REMOTE_DEVICE`). Sent on purpose → a quiet notification "Image from
  <device>" with a small preview (private on the lock screen, gone after 60 s) and a Messages entry.
- **Linux polling** (no `wl-paste --watch`): with an image and no text on the clipboard, the 1 s poll tells one image
  from the next by the X selection's `TIMESTAMP` when offered, else by reading the image (≤ 16 MB) again only when
  the offered types change or every 5 s.
- **Older versions** ignore it: their receivers drop a `clipboard` Msg with empty text.
- **Manual sends from a PC**: `POST /api/clipboard`, the tray's *Send clipboard to* and Ctrl+K send the image when the
  clipboard has no text (answer `"message":"Image sent"`).
- **Setting**: PC config `clipImagesOff` (default false = images on), changed with `PUT /api/clips/settings
  {"images":bool}`; `GET /api/clips` adds `"images":bool,"imageMax":10`. Off: images are neither sent, applied nor
  kept in the history, and turning it off forgets the image clips already kept. Phones follow *Clipboard sync*.
- **History (27.1)**: image clips are items with `"kind":"image","text":"","thumb":"data:image/png;base64,…"` (≤ 160 px
  a side, ≤ 64 KB), `"w","h","key"` and `size` = PNG bytes; equal pixel keys are one clip; `q` matches "image",
  "picture", "screenshot" and the device name. The PNG is kept beside the list in `clips/<id>.bin` (next to
  `clips.bin`, sealed with the same `ProtectSecret`; memory only where the list is). At most **10** image clips and
  **40 MB** of them together, pinned ones included: pinning an image past that is `409` "pinned images are limited
  to 10 and 40 MB together: unpin one first"; the oldest unpinned images go first. `POST /api/clips/{id}/copy`
  puts the image back on the clipboard (not synced again), `…/send` sends it as above. Deleting, clearing or turning the
  history off deletes the files.

## 42. Agent hooks, permission approvals and live sessions (v4.9)

AI agents reach Orbit without MCP through their own hooks: `Orbit hook` (the same binary, like `Orbit mcp`) runs as a
Claude Code command hook, a Codex, Gemini CLI, Cursor or GitHub Copilot CLI command hook, from Orbit's opencode
plugin (42.5), or as Codex's older `notify` program. It uses the token of Orbit's MCP connection (section 40:
`mcp.json`, the same Allow, Revoke and guard on `/api/x/v1`) and talks to Orbit over `127.0.0.1` like the MCP server
(with `--remote <pc>`, to that PC over Tailscale with an agent machine's token, section 46),
so it works the same from WSL calling the Windows `Orbit.exe`. Code:
`agent/cmd/orbit/hook.go`, `hook_agents.go`, `hook_install.go`, `hook_opencode.go`, `mcp_session.go`;
`agent/internal/server/agenthook.go`.

### 42.1 `POST /api/x/v1/agent/hook` (Bearer token, section 40)

Body `{event, agent, session, project?, source?: hook|mcp, kind?, text?, silent?, tool?, summary?, detail?,
note?, complete?, cut?, rules?, wait?}` (≤ 64 KB; 120 events a minute). `session` is the agent's own session id (opaque,
≤ 100 characters); Orbit keys it as `orbit-mcp:<session>`. `project` is the agent's working folder; only its
last element is kept. `agent` is the name messages carry (muting goes by it; default "Orbit MCP").

| event | session state | shown |
|---|---|---|
| `start` | `idle` (Ready) | nothing |
| `prompt` (`text`: what the user asked, one line), `working` | `working`; a prompt with text adds a step (42.4) | nothing |
| `tool_done` (`tool`, `summary`) | `working`; adds a step (42.4) | nothing; closes the session's open question about that tool (it ran: answered in the terminal) |
| `permission` | `needs` (detail `<tool>: <summary>`) | a question (42.2) |
| `needs` | `needs` (detail = `text`) | a status "Needs you: …", except `kind: idle` (Claude's 60 s idle reminder: the "finished" status already went out) and `kind: permission` within 10 min of a permission question of the same session (Orbit asked already) |
| `stop` | `done` (detail = the first line of `text`, Markdown marks dropped) | a status "Finished: …", not again when the session was already `done` less than 30 s ago with the same detail (Codex's `notify` and its Stop hook both report a turn); a stop whose detail starts with "Stopped" (an error or abort) always shows |
| `end` | removed | nothing |

`silent: true` updates the list only. Any event but `needs`, `working` and `tool_done` first closes the session's
permission questions that are still open (the agent went on, or asks again: one open question per session).

**Status** (`needs`, `stop`): Orbit decides where, using presence (docs/PRESENCE.md; one answer serves the events
of 30 s while the PC is idle): at this PC an island card for 10 s (`agent-session:<id>`, title `<agent> · <folder>`);
away, a toast here (not during Focus) and an `alert` to every paired device
(`<agent>: <agent> · <folder>`, kind `app`). In quiet hours, a pause, gaming mode or for a muted agent
(docs/NOTES.md 6) nothing is shown; the list still updates.

Answer: `{session: AgentSession | absent after end, shown: island|devices|none, quiet?, until?, message?: AgentMsg}`.
400 for an unknown event, no session, or `permission` without `tool`.

### 42.2 Permission requests

`event: permission` with `tool` (shown name: `Bash`, `github/create_issue`), `summary` (one line: the command, the
file relative to the project; line breaks show as `⏎ +N more lines`, a cut as `… (+K characters)`), `detail` (the
input as plain text, ≤ 3000 characters), `note` (the agent's description), `complete` (summary is the whole input,
exactly), `cut` (characters left out of detail), `rules` (what "Allow for this session" adds, e.g. `Bash(npm run:*)`)
and `wait` (seconds, a cap). Allow applies to the whole input, so nothing may hide in a cut:

- **complete** (a one-line command or a path that fits): Allow, Deny, Terminal on the island card.
- **review** (`review: true`: several lines, cut on the card, an edit's content, a title over 90 characters, which
  then names the tool only): the card has **Review** (opens the full page that shows all of it), Deny, Terminal.
  Allow is on the full page (dashboard, phone's Answer screen) under the whole input.
- **cut** (`cut > 0`, or detail over 12 KB): options are only Deny and Ask in terminal; the body says how much isn't
  shown.

Orbit stores a **question** (docs/NOTES.md 6) from `agent` with `tool`, `session` and `review` set:

- title `Allow <tool>: <summary>?`; body: "<agent> in <folder> wants to use **<tool>**." and `detail` in a fenced
  code block whose fence is longer than any run of backticks in it (agent text never becomes Markdown; names are
  backslash-escaped);
- options `Allow once`, `Deny`, `Allow for this session` (only with `rules`, which the body lists in a code block),
  `Ask in terminal`; no text answer;
- at most 8 permission questions open at once (not counting hushed ones): more answer 409 and the agent asks in its
  terminal;
- at this PC (presence) it shows here only and stays open **90 s**; away it also goes to every device (the inbox
  `alert`, so the phone's notification has Answer) and stays open **10 min**; `wait` lowers that (at least 15 s);
- island card: `<agent> · permission`, the tool and summary, **Allow** (or **Review**), **Deny**, **Terminal**
  (answers `Ask in terminal`); × answers `Ask in terminal` too; the toast shows the full page with every option;
- hushed (quiet time, gaming mode, muted agent): stored with `quiet`, shown nowhere; the hook gives up at once.

**Its hook gone.** Orbit watches the hook's long polls (`GET /api/x/v1/agent/messages/{id}?wait=…` by the caller
that posted it). When no poll is waiting and none came for 10 s (the hook was stopped, killed by the agent's timeout,
or lost Orbit), the question is closed as `expired` like a question the agent took back: card gone, phones quiet, an
answer is refused. The dashboard shows a closed permission request as "In the terminal". Hushed questions aren't
watched (the hook gives up at once).

Phones never ring for a permission request. Answering any device (inbox, island, phone) moves the session back to
`working` (not for `Ask in terminal`).

`POST /api/x/v1/agent/messages/{id}/close` (Bearer token) → AgentMsg: Orbit's MCP connection ends an open question
it posted (`expired`, the island card goes, phones stop ringing). A message posted another way: 404 as for GET.

AgentMsg gains `session` and `tool` (permission requests only).

### 42.3 `Orbit hook` (Claude Code, Codex's notify)

`Orbit hook [--wait S]` reads one Claude Code hook event from stdin (≤ 4 MB) and maps it:
`SessionStart` → start; `UserPromptSubmit` → prompt (`text`: the prompt on one line, ≤ 120 characters);
`PostToolUse`, `PostToolUseFailure` → tool_done (`summary`: the step's line, 42.4);
`PreToolUse`, `SubagentStart`, `SubagentStop` → working (not installed by default); `PermissionRequest` → permission
(`AskUserQuestion` and `ExitPlanMode` → needs: they're answered in the terminal only);
`Notification` → needs (`permission_prompt` → kind permission, `idle_prompt` → idle, `elicitation_dialog`,
`elicitation_url_dialog`, `agent_needs_input` → input; other types are ignored); `Stop` → stop (`working` while
`stop_hook_active`); `StopFailure` → stop "Stopped: <error>"; `SessionEnd` → end. Agent name "Claude Code".

For `PermissionRequest` it posts, long-polls `GET /api/x/v1/agent/messages/{id}?wait=25` until the question is
answered or expires (+3 s), and prints Claude Code's decision on stdout:

```json
{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}
{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedPermissions":[{"type":"addRules","rules":[…],"behavior":"allow","destination":"session"}]}}}
{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"The user denied this in Orbit (on Pixel). …"}}}
```

"Allow for this session" passes on only Claude Code's own `permission_suggestions` of type `addRules` with
behavior `allow`, with `destination` set to `session` (kept in memory until the session ends; Orbit never writes
rules to a settings file and never makes up a rule). **No decision** (nothing on stdout, exit 0, so Claude asks in
its terminal as usual) when: `Ask in terminal`, dismissed, expired, hushed, Orbit not running or too old, not
connected yet, any error, or the hook is stopped (it closes its question first). Orbit never allows by itself.
`--wait` caps the time a request stays open.

The hook always exits 0, also after an internal error (no decision); logs go to stderr. It reads the event field by
field: a field of an unexpected type is logged and left empty. Only `stop` and `needs` may start the connect flow (section 40) when
there is no token yet (they run as async hooks); the others, and permission requests, never wait for an approval.

Run by Cursor (`CURSOR_VERSION` set: Cursor runs `~/.claude/settings.json` hooks too, its "third-party hooks", on
by default), it reads the event as Cursor's (42.5) and names the agent "Cursor"; when Orbit's own Cursor hooks are in
`~/.cursor/hooks.json` it does nothing (they tell Orbit already).

A tool input that isn't the shape its tool has (a Bash `command` that isn't text, input that isn't an object) is
shown whole as `detail`, never as an empty request, and is not `complete`.

`Orbit hook codex <json>`: Codex's `notify` JSON (`type: agent-turn-complete`, `thread-id`, `cwd`,
`last-assistant-message`) → stop for agent "Codex", session = thread id.

**Install.** `Orbit hook install claude` prints the hooks block; `--write` merges it into `~/.claude/settings.json`
(`--settings FILE` for another; `--exe PATH` for the program as the agent runs it, e.g. `/mnt/c/…/Orbit.exe` from
WSL). Events: `SessionStart`, `UserPromptSubmit`, `PostToolUse`, `PostToolUseFailure`, `Notification`, `Stop` (async,
timeout 30), `PermissionRequest` (timeout 660), `SessionEnd` (timeout 5). A settings file that is a symlink is
written through (the link stays). Under WSL (a Linux build in WSL, or `Orbit.exe` started from a WSL folder)
`--write` needs `--settings`: there are two settings files (Claude Code in WSL: `~/.claude/settings.json` there;
on Windows: `%USERPROFILE%\.claude\settings.json`) and the message says how to name each. Command: the program (double-quoted when it has spaces or `\`) + ` hook`.
Orbit's own entries are recognised by the command: it starts with the program (`orbit` or `Orbit.exe`, any folder,
the whole path optionally quoted) followed by `hook`; a command that only mentions it (`echo orbit hook`, `bash -c
'orbit hook'`) is left alone. Already
there = nothing written; a changed path or timeout is updated in place; duplicates of Orbit's entry go; anything
else (other hooks, settings, key order) stays. Before writing, the file is copied to
`settings.json.orbit-backup-<yyyymmdd-hhmmss>` (never over an earlier backup); the file keeps its mode. Just before
it is replaced, the file is read again: when it changed meanwhile (the agent saved its settings), nothing is written
and the message says to run the command again. Invalid
JSON, or `hooks` / an event that isn't the expected type: refused, nothing changed. `Orbit hook uninstall claude
--write` takes Orbit's entries out (and groups and events left empty by that). `Orbit hook install codex --notify`
prints `notify = ['<exe>', 'hook', 'codex']` for `~/.codex/config.toml` (never written); without `--notify` it installs
Codex's hooks (42.5).

### 42.4 Live sessions

Orbit keeps the sessions in memory (not on disk, not synced): at most 40; a `done` or `idle` session goes after 2 h,
any session after 6 h without an event. `Orbit mcp` reports its own session too (`source: mcp`, id
`mcp-<random>`, `silent`): `working` on a tool call (at most every 30 s for the same state), `needs` while `ask`,
`call_me`, `get_answer` or `reach_me` wait, `end` when stdin closes; only once connected, never asking to connect,
and not again after a 404 (older Orbit). An MCP session is left out of the list when a hook session of the same agent
and folder is there.

`GET /api/agent/sessions` (dashboard, devices with `notify`) → `{sessions: [AgentSession]}`, needs first, then
working, ready, done, latest first. `DELETE /api/agent/sessions/{id}` hides one (it comes back with its next event).
Live: event `agentsessions` (data: the whole list) on every change. AgentSession: `{id, agent, project, state:
idle|working|needs|done, detail?, source: hook|mcp, started, updated, steps?}`. The dashboard shows them as **Running
now** at the top of the Agent inbox. Not on the island yet.

**Steps.** The live `agentsessions` event (which reaches paired devices) carries the list without `steps`; only `GET
/api/agent/sessions` has them (the dashboard reads it again after each event). `steps` is what the session did lately, oldest first: `[{at, kind: tool|prompt, tool?, text?}]`. A
`tool_done` adds `{kind: tool, tool, text: summary}`; a `prompt` with `text` adds `{kind: prompt, text}` (shown as
"You: …"). At most 20 per session and 4 KB (the oldest go first); each line ≤ 120 characters, cleaned for display. Before a step is kept, what looks like a secret is
replaced by `***`: the value of `NAME=value` when the name has KEY, TOKEN, SECRET or PASS in it (any case),
Authorization values and `Bearer` / `Basic` tokens, an address's `user:password@`; an address's query and fragment are
dropped. Prompts too.
In memory only, with the session. The hook sends one line per tool: a command's first line (`⏎ +N more lines` when
there are more), a file relative to the project, a search pattern, an address or a query, cut to 48 characters; for
a tool it doesn't know (MCP tools, new tools) the name only. Never file contents, edits or tool output. Steps are
listed, never shown or notified, also for a muted agent or in quiet hours. The dashboard shows the last step under a
working session and all of them as a timeline (newest first) behind "N steps". The phone doesn't show them yet.

### 42.5 Other agents' hooks

`Orbit hook <agent>` reads that agent's own hook event and maps it to the events of 42.1. `Orbit hook install
<agent> [--write] [--exe PATH] [--remote PC] [--settings FILE]` and `Orbit hook uninstall <agent> --write` work as
for Claude Code (42.3): printed without `--write`; a backup first, nothing written when already there, other hooks and
keys kept in their order, a changed path or timeout updated, duplicates dropped; under WSL `--settings` is required
and the message names both files. The command is `<exe> hook <agent>` (`--remote <pc>` appended). Agent names:
"Codex", "Gemini CLI", "Cursor", "Copilot CLI", "opencode" (muting goes by them).

Only Codex's permission requests are answered from Orbit. The others give status only (start, prompt, steps, needs
you, finished): their hooks either can't decide, or run for every tool call rather than when the agent would ask you.

| agent | file | events installed | permission |
|---|---|---|---|
| Codex ([hooks](https://developers.openai.com/codex/hooks)) | `~/.codex/hooks.json` (`$CODEX_HOME`) | `SessionStart`, `UserPromptSubmit`, `PostToolUse`, `Stop` (async, 30 s), `PermissionRequest` (660 s), `SessionEnd` (3 s) | yes, as 42.3 |
| Gemini CLI ([hooks](https://geminicli.com/docs/hooks/reference/)) | `~/.gemini/settings.json` (`hooks`; matcher `*`, `name: orbit`) | `SessionStart`, `BeforeAgent`, `AfterTool`, `SessionEnd` (5000 ms), `Notification`, `AfterAgent` (15000 ms) | status only |
| Cursor ([hooks](https://cursor.com/docs/agent/hooks)) | `~/.cursor/hooks.json` (`version: 1`) | `sessionStart`, `beforeSubmitPrompt`, `postToolUse`, `postToolUseFailure`, `sessionEnd` (10 s), `stop` (20 s) | status only |
| GitHub Copilot CLI ([hooks](https://docs.github.com/en/copilot/reference/hooks-reference)) | `~/.copilot/hooks/orbit.json` (`$COPILOT_HOME`), Orbit's own file | `sessionStart`, `userPromptSubmitted`, `postToolUse`, `postToolUseFailure`, `sessionEnd` (10 s), `notification`, `agentStop`, `errorOccurred` (30 s) | status only |
| opencode ([plugins, 1.x](https://opencode.ai/v1/docs/plugins/)) | `~/.config/opencode/plugins/orbit.js` (`$XDG_CONFIG_HOME`) | a plugin: `session.created`, `session.status`, `session.idle`, `session.error`, `session.deleted`, `permission.asked`/`permission.updated`, `chat.message`, `tool.execute.after` | status only |

**Codex.** Hooks are on by default (`[features] hooks = false` turns them off), but Codex runs a new or changed hook
only after the user trusts it in `/hooks`; install says so. The events have Claude Code's field names (`session_id`,
`cwd`, `hook_event_name`, `tool_name`, `tool_input`, `prompt`, `last_assistant_message`, `stop_hook_active`) and map
as in 42.3. `PermissionRequest` runs only when Codex is about to ask for approval; Orbit answers with the same JSON as
for Claude Code (`hookSpecificOutput.decision.behavior` allow / deny), and no decision (nothing printed) lets Codex's
own prompt continue. "Allow for this session" is never offered: Codex's docs reserve `updatedPermissions` for
later ("fail closed today"), so the hook drops any suggestions and never prints it. `apply_patch` (the patch in `tool_input.command`) shows the files it
touches on the line and the patch as detail (review, never complete). When `~/.codex/config.toml` still runs
`Orbit hook codex` as `notify`, install says to take it out (else each turn is reported twice; 42.1 shows it once).

**Gemini CLI.** `SessionStart` → start; `BeforeAgent` → prompt; `AfterTool` → tool_done; `Notification` with
`notification_type: ToolPermission` → needs, kind permission, text from `details` ("Run <command>", "Edit <file>",
"Use <server>/<tool>"; else `message`); `AfterAgent` → stop with `prompt_response` (working while
`stop_hook_active`); `SessionEnd` → end. Gemini waits for every hook and reads stdout as JSON: the hook always prints
`{}`. `BeforeTool` could deny, but it runs for every tool call and has no "ask the user" answer, so Orbit doesn't
install it.

**Cursor.** Session = `conversation_id` (`session_id` on sessionStart / sessionEnd), folder = `cwd` or the first of
`workspace_roots`. `sessionStart` → start; `beforeSubmitPrompt` → prompt (prints `{"continue":true}`);
`postToolUse`, `postToolUseFailure` → tool_done; `stop` → stop ("Stopped" for `status: aborted`, "Stopped: an error"
for `error`; Cursor's stop carries no last message); `sessionEnd` → end. Event names match without case, so Claude
Code's names (Cursor running Claude hooks, 42.3) work too. Cursor has no hook for "about to ask you":
`beforeShellExecution` and `preToolUse` run for every call, so approvals stay in Cursor.

**GitHub Copilot CLI.** camelCase events carry no event name, so each entry runs the program directly (`"exec":
"<exe>", "args": ["hook", "copilot", ("--remote", "<pc>",) "<event>"]`, no shell). Session = `sessionId`.
`sessionStart` → start; `userPromptSubmitted` → prompt; `postToolUse`, `postToolUseFailure` → tool_done (`toolArgs`
as an object or as JSON in a string); `notification` → needs for `permission_prompt` (kind permission) and
`elicitation_dialog` (kind input), other types ignored; `agentStop` → stop; `errorOccurred` with `recoverable: false`
→ stop "Stopped: <message>"; `sessionEnd` → end. `permissionRequest` could decide, but it runs before Copilot's own
rules and session approvals (Orbit would ask about calls you already allowed) and its input isn't documented, so
Orbit doesn't install it. Uninstall removes the file (a backup first) when nothing else is left in it. With Copilot's session sandbox
on, the hook runs inside it and may not reach Orbit.

**opencode.** opencode has no hook config, only plugins. Install writes a small plugin (marked
`orbit-opencode-plugin`; Orbit never overwrites or removes a file without the mark; uninstall keeps a backup) that starts `<exe> hook opencode`
(`node:child_process`, no shell, fire and forget) with its own JSON on stdin: `{type, sessionID, directory, tool?,
args?, text?, status?, permission?, patterns?, title?}`. `args` keeps only `command`, `description`, `filePath`,
`path`, `pattern`, `url` and `query` (≤ 2000 characters each); `text` is the prompt's text (≤ 300). Mapping:
`session.created` → start; `chat.message` → prompt; `session.status` busy → working; `tool.execute.after` →
tool_done; `permission.asked` / `permission.updated` → needs, kind permission; `session.idle` → stop;
`session.error` → stop "Stopped: an error"; `session.deleted` → end. It uses opencode 1.x's plugin API: opencode 2
runs 2.x plugins only, and 1.x's `permission.ask` plugin hook is never called, so permissions stay in opencode.

## 43. Better file transfers: resume, folders, 8 GB, offline queue (v4.9)

Files still travel as in 10: the sender puts the file on one agent, a `share` Msg names it (`fileId` + `via`), the
receiver fetches `GET /api/files/{fileId}` from `via`. 4.9 makes every step survive a dropped connection, a switch
between Tailscale and the home network, and a restart of Orbit, adds folders and a queue for offline devices, and
raises the limit to **8 GB per file**. Every part falls back to the old behaviour with an older device.

New `share` body fields (all optional; older devices ignore them): `sha256` (the whole file's SHA-256, lowercase
hex, when the sender knows it) and, for a file of a folder send, `folder` (the folder's name), `rel` (the file's
`/`-separated path inside it, name included), `batch` (16 hex, one per folder send), `count` (files in the send)
and `total` (its bytes in all). `FileInfo` gains `sha256`.

**Who may fetch.** `GET /api/files/{id}` and `/sha256` answer (else 404) only the devices a file was shared with,
the device that uploaded it and the user at this PC, recorded in `files/.<id>.acl` `{"owner","to":[…]}`: sends from
this PC record their target; an upload names its recipient (`X-Orbit-To` on `POST /api/files`, `to` in
`POST /api/uploads`; `*` = all); a `share` Msg passing through this PC from the uploader adds its target. An upload
from an app older than 4.9 that names no one stays open to devices with the files permission until such a share.

### 43.1 Resumable uploads (sender → its agent)

Permission `files` (like `POST /api/files`); an upload belongs to the device that opened it (others get 404).
- `POST /api/uploads` `{"name","size","to"?}` → `{"uploadId":"<16 hex>","offset":0,"size"}`. The whole size must fit now
  (19.6 quotas, ≥ 2 GB left free: 429 / 507), ≤ 8 GB (413). At most 16 unfinished uploads per device (429).
- `PUT /api/uploads/{id}?offset=N`, body = the file's bytes from N on (the rest, or a part) → `{"offset","size"}`.
  N must be what the agent has (409 `{"error","offset","size"}` otherwise). What arrives is kept even when the
  connection drops half way (`files/up/<id>.part`); more bytes than the size → 413. One request per upload at a time
  (409), the 19.6 rate rules apply (408 for a stalled body).
- `GET /api/uploads/{id}` → `{"uploadId","offset","size"[,"fileId"]}`: where to go on after a drop.
- `POST /api/uploads/{id}/done` `{"sha256"?}` → `FileInfo` once all bytes are there (409 before). The agent's own
  SHA-256 is compared with the sender's: a mismatch throws the upload away (422, send it again). The file becomes a
  normal upload (`files/<fileId>-<name>`, SHA-256 beside it in `files/.<fileId>.sha256`). Asking again answers the
  same `FileInfo` (a lost answer).
- `DELETE /api/uploads/{id}` throws an unfinished upload away. Uploads nobody wrote to for 24 h are deleted.
- An agent older than 4.9 answers `POST /api/uploads` with 404 / 405: the sender uses `POST /api/files`.
- As built: the dashboard sends 16 MB parts and retries (1, 2, 4 … 15 s, 8 times) from the offset `GET` reports; the
  phone sends the rest in one request, retries 8 times (2 s … 60 s) over whatever route works then (Tailscale or the
  home network) and computes the SHA-256 while sending (after a drop it re-reads the part the PC already has).

### 43.2 Resumable downloads (receiver ← `via`)

- `GET /api/files/{fileId}` answers `Range: bytes=N-` with 206 (any agent: it uses `http.ServeContent`); 4.9 adds
  `X-Orbit-SHA256`. `GET /api/files/{fileId}/sha256` → `{"sha256"}` computes it when not known yet (a file sent by
  reference) and remembers it; 404 from an older agent.
- **Files sent by reference.** A file this PC sends from its own disk (`Orbit send`, Explorer's *Send to*, the
  island, the queue) is announced without a copy: `files/<fileId>.ref` = `{"path","name","size","mod","sha256"?}`.
  `GET` serves the original while its size, modification time and identity (device + inode; on Windows volume serial
  + file index, `"fid"`) are unchanged, else **410** ("the file changed or was removed on the sending PC"). A
  folder's members are checked with `Lstat`: a link is refused, and the file opened must be the one the walk saw. The path never leaves the PC. References go after 24 h like uploads.
- **PC receiver** (`incoming.go`): the bytes go to `files/in/<job>.part` (job = first 16 hex of
  SHA-256(`via` + NUL + `fileId`), so the same share again is the same transfer) with `files/in/<job>.json` beside
  them. After a drop: `Range: bytes=<have>-`; a 200 instead of 206 starts over. Never more than the announced size
  (the rest is refused). Three quick tries (2 s, 10 s apart), then it goes on in the background every 30 s … 10 min
  while `via` is online, for up to 24 h after it started, also after a restart of Orbit. 404, 410, 401/403 and a full
  disk end it at once. When all bytes are there the SHA-256 is checked (from the share, the header, or
  `/sha256`; none known = an older sender, not checked); a mismatch fetches it once more, twice = given up. Then the
  file moves into `Downloads\Orbit` through an `os.Root` on that folder: the name is reserved inside it with
  `O_EXCL`, and after the rename the file must be that entry of the root; across volumes it is copied into the
  reserved handle and the part is deleted only when the copy is whole. Then the Mark of the Web; a drive that can't
  hold it (FAT32, exFAT, some network shares) keeps the file without it (logged). The user hears "File" — or
  "Couldn't receive a file" — once at the end, never about pauses. **Cancel** is final: the running try stops, and
  nothing is retried, paused, written back (`<job>.json`) or placed for it after that. Job, folder and queue files
  are written through a synced temp file. The `files` permission is checked on each try ("ask" asks only the
  first time, once per folder send).
- **Phone receiver**: the same, into the app's private `files/incoming/<hash>.part` (kept 24 h). Up to 8 tries
  (2 s … 60 s apart); then "Couldn't receive" with **Retry**, which goes on from the bytes that arrived. Needs room
  for the rest plus a copy plus 256 MB. The progress notification has **Cancel** (stops it, deletes the part). The
  > 25 MB "Save" rule (FEATURES) is unchanged; Save goes on from a part too. A folder send of more than 50 files or
  200 MB waits for **one** Save for the whole folder (its files wait with it, in `files/incoming/folders.json`, for a
  day), and must fit as a whole (twice its size plus 256 MB free); smaller folders go file by file.

### 43.3 Folders

A folder goes as one `share` `file` Msg per file inside it, each with `folder`, `rel`, `batch`, `count`. An older
receiver saves the files side by side in `Downloads/Orbit`; a 4.9 receiver rebuilds the tree in
`Downloads/Orbit/<folder>` (" (1)" when that folder exists already; one folder per `batch`, remembered 48 h in
`files/in/folders.json`). We chose a manifest of files over a zip: each file resumes on its own, nothing is unpacked,
and there is no zip-slip or zip bomb to guard against.
- **Sender** (PC): links, junctions and special files are left out; at most 10,000 files, 16 GB and 32 levels per
  folder; empty folders don't travel; a backslash in a name (macOS, Linux) is sent as `_`. The dashboard sends what a dropped or picked folder holds (`webkitdirectory`;
  dot-folders like `.git` are skipped). Messages for a phone are paced: they wait while the phone's inbox on this PC
  holds 100 messages (its inbox keeps 200).
- **Receiver** checks every `rel` before writing: no empty, `.` or `..` parts, no `\`, NUL, drive or absolute paths,
  ≤ 32 levels, ≤ 1 KB; each folder name is cleaned like a file name (19.6) and the file name with `.download` rules.
  Each level is created with `Root.Mkdir` inside an `os.Root` on `Downloads/Orbit` and must be a plain folder (a link or
  junction stops the save). A send may bring no more files than its `count` (≤ 10,000) and no more than 16 GB; files
  past that are refused before they are fetched, and an empty file counts as one byte against the 19.6 quota. A file
  whose path is refused is not saved anywhere else (PC and phone alike). One notification when all `count` files
  are there ("Folder · <name> · N files", opens the folder); the phone shows one notification per folder, counting up.

### 43.4 Offline queue (PC sender)

Sending to a paired device that is offline (registry `online` false) queues the send in `files/queue/queue.json`:
files and folders on this PC by their **path** (nothing is copied; references are made when it goes, so later edits
are what is sent), the dashboard's uploads by `fileId` (kept past their 24 h while queued). Every 10 s the agent sends
what waits for devices that are back: agents get the `share` Msgs straight (`POST /api/msg`, a failure keeps them
queued), phones through their inbox. An unreadable `queue.json` is kept as `queue.json.bad` and the user is told.
At most 100 queued sends; a send waits up to 7 days, then "Not sent: <device>
didn't come back within 7 days". Survives restarts. The phone has no queue: a send to an offline PC fails as before.

### 43.5 Progress and cancel (dashboard, local only)

- `GET /api/transfers` → `{"incoming":[{id,dir:"in",from,fromId,name,folder?,size,done,state:"receiving"|"paused",
  error?,next?}],"queue":[{id,to,toName,name,count,size,created,sending}],"outgoing":[{id,to,name,size,done,active}]}`.
  `outgoing` = files other devices are fetching from here now (and for 2 min after).
- `DELETE /api/transfers/{id}`: an incoming job → stopped for good, its part deleted; a queued send → removed (and the
  dashboard uploads no other queued send needs and no device was sent yet); a file id being fetched → the file (or its reference) is removed, so receivers
  stop with 404.
- `POST /api/transfers/send` `{"to","folder"?,"files":[{"fileId","rel"?}]}` → `{"sent":n}` or `{"queued":true}`:
  the dashboard's uploads to a device (`folder` + `rel` = a folder send), now or queued.
- The dashboard's Home shows a **Transfers** card while anything moves or waits (polled every 2 s while busy, 15 s
  otherwise); the phone shows progress in its notification.

## 44. iPhone push through a relay (v4.9, preview, off by default)

iOS suspends the iPhone app, so it can't long-poll `/api/inbox` (PROTOCOL 11) the way Android does. To reach it,
a PC sends an end-to-end encrypted push through **orbit-relay**, a small server that hands it to Apple's push
service (APNs). Decision record and phases: [spikes/IOS-PUSH.md](spikes/IOS-PUSH.md). Code: `agent/cmd/orbit-relay`
(relay), `agent/internal/pushrelay` (format, signatures, client), `agent/internal/server/iospush.go` (PC side).
Nothing here changes Android phones.

### 44.1 Who knows what

| | Relay | PC | iPhone |
|---|---|---|---|
| APNs device / PushKit / Live Activity tokens | yes | **never** | yes |
| Pair address `to` and pair public key | yes | yes | yes |
| Pair signing key (Ed25519 seed) | no | yes (protected like `outToken`) | yes |
| Phone box key (X25519 private) | no | no (public half only) | yes (keychain group shared with the extension) |
| What a push says, which PC sent it, the user's name | no | yes | yes |

### 44.2 Relay API (JSON over HTTPS)

Every request except `/v1/health` is signed (44.3). Errors are `{"error": "..."}`.

- `GET /v1/health` → `{ok, topic, version: 1}`.
- `PUT /v1/devices` `{key, env, token, voipToken?, activityToken?}` signed with `key`'s private half → `{to}`.
  `key`: base64url Ed25519 public key of the pair. `env`: `production` | `sandbox` (debug builds). Tokens: hex.
  Re-registering (a new token, a PushKit token added) replaces the record. One APNs token keeps at most 8 pairs:
  a 9th pushes out the least recently used one (the answer is the same, so nobody learns the phone's other
  pairs). 400 bad fields, 401 bad signature, a replay or a request signed before the relay started, 429 (per
  client address 10 registrations then 1 per 2 min; per APNs token 4 new pairs then 1 per 15 min), 503 the relay
  is full.
- `DELETE /v1/devices/{to}` signed with that pair's key → `{ok}`; 404 unknown.
- `POST /v1/push` `{to, kind, priority?, ciphertext, collapse?, ttl?}` signed with the pair's key →
  `{sent: alert|voip|liveactivity, id}`.
  - `kind`: `alert` (a visible notification, `mutable-content: 1`, placeholder text "Orbit / New message" that the
    Notification Service Extension replaces; `high` priority adds `interruption-level: time-sensitive`), `call`
    (a PushKit VoIP push, topic `<bundle>.voip`, priority 10, expiration 0; the app must report it to CallKit; a
    phone without a PushKit token gets a time-sensitive alert instead, `sent: "alert"`), `update` (a Live
    Activity update, topic `<bundle>.push-type.liveactivity`, `content-state: {"o": ciphertext}`; 409 without an
    activity token).
  - `priority`: `high` (default, APNs 10) | `normal` (APNs 5). `collapse` ≤ 64 bytes (`apns-collapse-id`; Orbit
    uses the agent message id so a later push replaces the shown one). `ttl` seconds APNs keeps trying (default
    30 min, at most 24 h; calls are now-or-never). `ciphertext` ≤ the longest box (3532 characters).
  - The APNs payload is `{"aps": {...}, "o": "<ciphertext>", "t": "<to>"}` (VoIP: `{"o", "t"}`; Live Activity:
    `content-state: {"o", "t"}`), never anything the PC wrote in plain text. `t` is the box's associated data (44.4).
  - When APNs rejects a token (`410`, `Unregistered`, `BadDeviceToken`, `ExpiredToken`) only that token goes: a
    dead PushKit token turns the call into an alert, sent at once; a dead Live Activity token → 409; a dead alert
    token forgets the pair → 410.
  - 410 the pair is unknown; 429 with `Retry-After`: per pair 20 pushes then 1 a minute, calls 3 then 1 per 10
    minutes, per APNs token (all its pairs) 40 then 1 per 30 s; 502 APNs unreachable or 5xx (retryable); 422 APNs
    refused it for another reason (final); 503 busy (retryable).
- Before any signature is checked, each client address gets 120 signed requests then 4 a second (429). Requests
  signed before the relay process started are refused (401): its replay cache lives in memory. Registrations are
  written to disk at most once a second, and on shutdown.

### 44.3 Signatures

Each (PC, iPhone) pair has its own Ed25519 key, made by the phone. `to = base64url-nopad(SHA-256(public key)[:16])`,
so only the key's holder can register, change, remove or push to an address.

```
X-Orbit-Time: <unix seconds>            (within 5 minutes of the relay's clock)
X-Orbit-Nonce: <16 random bytes, base64url-nopad>
X-Orbit-Signature: base64url-nopad(Ed25519(key, msg))
msg = "orbit-relay v1\n" METHOD "\n" PATH "\n" TIME "\n" NONCE "\n" hex(SHA-256(body))
```

The relay remembers the signatures of accepted requests for 10 minutes and refuses one it has seen (401 "replayed
request"); it keeps at most 200 000 (503 beyond).

### 44.4 Box (the encrypted payload)

HPKE (RFC 9180) base mode, suite DHKEM(X25519, HKDF-SHA256) / HKDF-SHA256 / ChaCha20-Poly1305 (ids 0x0020,
0x0001, 0x0003; CryptoKit `HPKE.Ciphersuite.Curve25519_SHA256_ChachaPoly`), `info = "orbit-push v1"`, associated
data = `kind "\n" to` (the push kind `alert` | `call` | `update`, and the pair address the relay delivered it
under, `t` in the payload), one message per HPKE context. A push relabelled or moved to another pair fails to
open.

```
ciphertext = base64url-nopad( 0x01 || enc (32 bytes) || AEAD ciphertext + 16-byte tag )
```

Plaintext at most 2600 bytes, so an alert's whole APNs payload stays under 4096 bytes. It is padded with spaces to
512, 1024 or 2600 bytes, so its length shows only a size class; JSON parsers skip the spaces (the phone may strip
them first).

### 44.5 Message (the plaintext)

JSON with short keys: `{v: 1, k: question|call, id, pc, pn, a, t, b?, cut?, o?, x?, r?, p?, e?, s, n?}` = version,
kind, agent message id, PC device id, PC name, agent, title, body (cut to fit, `cut: true`; the full text is on the
PC), options, allowText, call reason, priority call, expires (unix s), sent (unix s), ring number (calls). The
phone answers with `POST /api/agent/messages/{id}/answer` on PC `pc` over Tailscale, as today (docs/NOTES.md 6).

The phone must check, before showing anything: `pc` is the PC of the pair whose address is `t` (a PC can't speak
for another); `e` hasn't passed and `s` is neither in the future (beyond a few minutes of clock skew) nor older
than a day; and it hasn't shown this (`id`, `k`, `n`) already (APNs or the relay may deliver twice).

The `apns-collapse-id` is `base64url(HMAC-SHA256(pair seed, "orbit-push collapse\n" id)[:12])`: stable per
message, so a later push replaces the shown one, but not linkable to the message id by the relay or Apple.

### 44.6 PC side

- `PUT /api/push` `{relay, key, box}` (a paired phone with the `notify` permission, the one it needs to get agent
  messages; never a PC or this PC) → `{to, on}`. 409 "iPhone push is off" while this PC's switch is off, and
  nothing is kept. `relay`: `https://` (plain `http://` to loopback only with `ORBIT_DEV_PUSH_HTTP=1`, for relay
  development); `key`: the pair's Ed25519 seed; `box`: the phone's X25519 public key; both base64url, 32 bytes. Stored on the paired device as `push {relay, to, key, box, updated}` in config.json,
  the key encrypted like pairing tokens (DPAPI / Keychain / the Linux key file); `GET /api/config` shows the target
  without `key`. `on` is this PC's switch. Unpairing the phone deletes it.
- `DELETE /api/push` (the phone, `notify`) → no more pushes. `GET /api/push` (this PC) → `{on, phones: [{id, name, relay,
  to, last?: {at, kind, ok, error?}}]}`.
- Switch: config `labs.iosPush` (default off), `PUT /api/config {"labs": {"iosPush": true}}`.
- When: an agent **question** that isn't hushed (quiet hours, pause, gaming, muted agent) while this PC has had no
  input for 2 minutes → `alert`; every agent **call** (`agent_call`, also when a question is escalated) → `call`.
  Collapse id as in 44.5; ttl = until the question expires (1 minute to 24 hours). Devices with `os: android`
  are never pushed to.
  With Forge installed (and "Questions from AI agents" on its default) agents ask through Forge, so an iPhone
  gets Orbit's calls (`call_me`, `reach_me` while away) and only the questions that still come to Orbit. A call
  is a priority call unless the agent or the user made it a normal one (40, docs/NOTES.md 6): `p: true` in the
  message, and the relay always sends calls as time-sensitive (or as a PushKit call), so the phone can ring through
  Focus for it.
- At most 8 pushes in flight; more are dropped (and recorded in `GET /api/push`). Shutdown ends them.
- Failures: two more tries 3 s and 15 s apart only when sending again can't deliver twice: the relay answered 429
  (not with a `Retry-After` over a minute) or 5xx, or the connection never opened. A timeout after the request
  went out is final. 410 drops the target until the phone registers again. The message is in the Agent inbox and the
  phone's inbox either way, and the app shows it when it next opens.

### 44.7 The phone (not built yet)

At pairing (right after `POST /api/pair`) and whenever APNs gives it a new token, for each paired PC: make (or
reuse) the pair key, `PUT /v1/devices` on its relay, then `PUT /api/push` on the PC. On unpair: `DELETE
/v1/devices/{to}`. The Notification Service Extension opens the box (Swift sketch in spikes/IOS-PUSH.md) and shows
the title, body and answer buttons; a PushKit push is reported to CallKit at once.

## 45. Your phone's photos on your PCs (v4.9)

<!-- §45 phone-photos: start -->
A paired PC's dashboard shows a paired Android phone's photos and videos: a grid by day, full size, save to the PC,
delete (confirmed on the phone). The phone stays an HTTP client only (1, 29): the PC asks with a message, the phone
posts the answer to that PC. Nothing is sent unless the user at that PC opened the view and the phone shares with it.

### 45.1 PC → phone: Msg `photos_req`
Body `{"req":"<16 hex>","op":"list"|"get"|"delete","before"?,"limit"?,"filter"?,"id"?,"view"?,"ids"?}`, to one phone,
origin `local` (the dashboard session of the asking PC; forwarded by the phone's home agent like any Msg, 10), expires
from the inbox after 2 min (like `ring`). Phones and the dashboard of another PC can't send it: `POST /api/msg` with
type `photos_req` from a phone is 403.
- `list`: `filter` all | camera | screenshots | videos (default all), `limit` 1–100 (default 60), `before` = the
  previous page's `next` ("" or absent = newest).
- `get`: `id`; `view:true` = a copy a browser shows (45.3), else the original.
- `delete`: `ids` (1–100).
- Photo ids: `i<MediaStore id>` (image) or `v<id>` (video), `^[iv][0-9]{1,19}$`. Cursors: `<sort key ms>_<id>`,
  `^[0-9A-Za-z_.:-]{0,64}$` on the PC (the phone accepts only `^[0-9]{1,19}_[0-9]{1,19}$`).

### 45.2 Phone → PC
- `POST /api/phone/photos/{req}` (the phone the request went to; any other phone, an expired or used `req`: 404)
  JSON `{"items":[PhotoItem…],"next":""}` for `list`, `{"deleted":["i1",…]}` for `delete`, or a refusal of any request
  `{"error":"…","status":403|404|409|415|501|503}`. Body ≤ 8 MB.
  `PhotoItem` = `{"id","name","mime"?,"w"?,"h"?,"size"?,"taken":"RFC 3339","video"?,"durMs"?,"album"?,"thumb"?}`:
  `w`/`h` as shown (turned for orientation), `taken` = date taken, else date added, `album` = Camera | Screenshots |
  the folder's name, `thumb` = base64 JPEG (≈ 320 px, ≤ 200 KB; ≤ 6 MiB of base64 a page, a thumbnail that would cross it is left out).
- `POST /api/phone/photos/{req}/file` (a `get` only) — body = the bytes, `Content-Type` = the photo's type,
  `X-Orbit-Name` = its percent-encoded name. Streamed straight through to the dashboard (or into Downloads); the
  PC answers when it has taken them all: 200, 413 too big to show here, 410 nobody waits any more, 408 too slow
  (20 s without bytes, or < 16 KB/s after 20 s, like 29.2's screenshots).

### 45.3 This PC's dashboard (local)
- `GET /api/devices/{id}/photos?filter=&limit=&before=` → `{"items":[…],"next"}` (thumbnail bytes stay on the PC;
  `hasThumb` says one is kept). 400 bad parameters, 404 not a paired phone, 504 the phone didn't answer in 25 s,
  429 more than 8 requests waiting for that phone; a phone's refusal keeps its status (403/404/409/415/501/503,
  anything else 502) and its text.
- `GET /api/devices/{id}/photos/{mid}/thumb` → the thumbnail kept from the last page that had it (404: list again).
- `GET /api/devices/{id}/photos/{mid}[?original=1]` → the photo streamed from the phone, ≤ 256 MB (413 above).
  Without `original` the phone sends a copy a browser shows: JPEG (≤ 2048 px, decoded one at a time) for anything but JPEG / PNG / WebP /
  GIF; videos as they are. Served as its type only for image/jpeg, png, webp, gif, avif, bmp, video/mp4, webm (else
  `application/octet-stream`), `X-Content-Type-Options: nosniff`, `Content-Disposition` inline (`original=1`:
  attachment — what a tile dragged out of the dashboard downloads).
- `POST /api/devices/{id}/photos/{mid}/save` → the original saved into `Downloads\Orbit` under the phone's name
  cleaned like received files (19.6: no folders, reserved names, risky extensions get `.download`), never
  overwriting, marked as downloaded → `{"ok":true,"name","path"}`. Counted against the total file quota (19.6; no
  per-device cap: the user here asked); ≤ 512 MB.
- `POST /api/devices/{id}/photos/delete {"ids"}` → waits up to 3 min for the phone's answer →
  `{"deleted":[…]}` (only ids that were asked); 504 "Not deleted: nobody confirmed it on <phone> in time".
- `POST /api/photos/show {"name"}` → shows a saved photo in Explorer / Finder: only a plain file name of a regular
  file directly in `Downloads\Orbit` (links, folders, `..`: 404).
- The dashboard CSP gains `media-src 'self'` (videos play from the PC's own origin).

### 45.4 Phone side
- Setting **Share photos with** (Settings → PC media): Off (default) or any of the paired PCs; asks for photo access
  (READ_MEDIA_IMAGES + READ_MEDIA_VIDEO on 13+, READ_EXTERNAL_STORAGE below; videos are optional). Unpairing a PC
  drops it from the list; a newly paired PC is never added by itself.
- The phone answers only a `photos_req` from a paired PC, addressed to it, with origin `local` and not relayed
  (`relayedBy` empty or the sender); otherwise, or when the PC isn't listed or access is missing, it posts a refusal:
  403 "Only someone at <PC> can browse <phone>'s photos" / "<phone> doesn't share its photos with <PC>…", 409 "Orbit
  on <phone> needs photo access…". At most 3 requests are read at once.
- Pages: MediaStore's Files collection, `media_type` image or video, sorted by `COALESCE(datetaken, date_added*1000)`
  then `_id`, newest first (a MediaStore that refuses the expression: `date_added` only, from then on); camera =
  `DCIM/Camera…`, screenshots = images in a `Screenshots` folder (`relative_path`, or `_data` before Android 10).
  Thumbnails: `loadThumbnail` (10+) or the MINI_KIND thumbnail.
- Delete (Android 11+; older: 501), never on a locked phone (Android's unlock comes first; cancelled → 409): a full-screen notification "<PC> wants to delete …" opens Android's own
  confirmation (`MediaStore.createTrashRequest`: the photos go to the phone's trash for 30 days). Allowed, declined
  or expired (2 min), the phone posts what is gone, or 409.

### 45.5 As built (v4.9)
- PC: `photos.go`. Requests are bound to the phone and op, single use, and live only while the dashboard request
  waits (25 s list, 30 s until a photo starts, 3 min delete). Thumbnails are kept in memory (48 MB for all phones,
  least recently used dropped) and forgotten when the phone is unpaired. Items are cleaned: invalid or repeated ids
  dropped, names cleaned (19.6), types other than image/* or video/* dropped, a thumbnail that isn't PNG / JPEG / WebP
  by its bytes dropped. Not in demo mode.
- Dashboard: the **Photos** button on a paired phone's device view opens the sheet `photos` (Ctrl+K intents
  `sheet:photos:<id>`): filter chips All / Camera / Screenshots / Videos, days, the next page when the end scrolls
  into view; the lightbox (← / →, Esc) shows a blurred thumbnail until the full photo arrives; Save to PC, Show in
  folder, Delete (asks here, then on the phone). Dragging a tile out uses Chromium's `DownloadURL`.
- Not built: photo backup to a PC folder, browsing the phone's other files.
<!-- §45 phone-photos: end -->

## 46. Agents on other machines (v4.9)

AI agents on a server, cloud VM, second laptop or Raspberry Pi of the same tailnet reach the user through a PC that
runs Orbit. That machine needs only the `orbit` binary (it runs `mcp`, `hook` and `agent-pair` headless, before any
GUI: the Linux build works without a desktop); no Orbit app, no pairing as a device. Code: agent
`internal/server/remoteagents.go` (and `linkAuth` in `agentlink.go`), `internal/config/remoteagents.go`; CLI
`cmd/orbit/remote.go`; dashboard `components/RemoteAgents.svelte`, `lib/remoteagents.ts`.

### 46.1 Who may call

A request to an agent route of `/api/x/v1` (40) that doesn't come from this PC (loopback) is served only when all of
these hold:
- it came over Tailscale (not the home network or Bluetooth transport, 20) and the gate accepted the address (19.1):
  a node of the PC's own Tailscale user, untagged unless every tag is trusted, not shared in;
- its bearer is an **agent token** (`orba_` + 43 base64url characters) whose record is pinned to the WhoIs node it
  came from (a copied token is useless on another node);
- the route is one of: `GET /me`, `POST /notify`, `PUT|DELETE /island/{card}`, `POST /agent/messages`,
  `GET /agent/messages/{id}`, `POST /agent/messages/{id}/call`, `POST /agent/messages/{id}/close`,
  `POST /agent/hook`, `GET /presence`, and the vault routes (`/vault…`) only with the machine's **Notes** switch on.
  Never: `connect`, `agent/config`, `presence/calibrate`, and none of the device or dashboard routes: an agent token
  is not a device token (19.3) and not a session.

Refusals: 403 `forbidden` (gate, wrong transport), 401 (no or wrong token, other node; counted per address like
device tokens: 10 a minute → 429 and a security toast), 403 `not available to agents on other machines` (route),
403 `notes not granted…` (Notes off). An agent token on loopback is refused like any unknown token (401).

What an agent machine's requests do is what Orbit MCP's do (40, 42, docs/NOTES.md 6), with these differences: its
messages carry `ext` = the machine id and `device` = the machine's name; it sees, closes and calls only its own
messages (404 otherwise); its call limits are its own; muting the machine's name mutes it; a call (`call:true` on a
question, or `/call`) needs the machine's **May ring my phone** switch: off → 403 `permission "call" not granted…`.
Each caller is kept apart from Orbit MCP on the PC and from other machines: its own rate limits (40), its own island
cards (`x:<machine id>:<card>`; it can't replace or hide anyone else's), its notifications are from `x:<machine id>`
under the machine's name, and at most 3 of the 8 open permission questions (42) are one machine's. Removing a machine
expires its open questions, hides its cards, and ends its long polls (checked every second).

### 46.2 Pairing

1. Dashboard (local): `POST /api/agents/remote/code {ring, notes}` → `{code, display, command, expiresAt, ring,
   notes}`: an 8-character code (Crockford base32, like 19.2), **10 minutes, one use**; a new code replaces the old
   one; `command` = `orbit agent-pair <host> <XXXX-XXXX>` where host is the PC's MagicDNS name (else its Tailscale
   address), with `:<port>` when it isn't 17800. 503 without Tailscale, 409 with 16 machines. `DELETE
   /api/agents/remote/code` drops it.
2. Agent machine: `orbit agent-pair <host> <code>` first resolves host (MagicDNS) and goes on only with an address in
   100.64.0.0/10 or fd7a:115c:a1e0::/48 (else "not a Tailscale address"), so the code and token travel only inside
   the tailnet's WireGuard; then `POST /api/x/v1/remote/pair {code, name}` to that address (403 from
   loopback, the home network or Bluetooth; 5 a minute per address). Wrong codes count like the device code's (5 per
   address, 20 in total burn it). → `{token, id, name, pc, ring, notes}`. The name is the WhoIs node name (`name` from
   the machine only when WhoIs has none). The same node pairing again replaces its record and token.
3. The PC keeps `remoteAgents: [{id: "ra-<12 hex>", name, nodeId, tokenHash, ring, notes, addedAt, lastUsed, host}]`
   in config.json (never in `GET /api/config`, never synced); `lastUsed` is written at most every 10 minutes. The
   machine keeps `<ConfigDir>/remote-agents.json` (0600, folder 0700): `{pcs: {<host as typed, lower case>: {url,
   token, pc, id, name, paired}}}`; `url` holds the resolved Tailscale address, and `--remote` refuses a stored URL
   that isn't one. On Windows the mode bits mean nothing: the file relies on the user profile's ACL
   (`%APPDATA%\Orbit`, readable by that user and administrators), like `mcp.json`.

### 46.3 Dashboard

`GET /api/agents/remote` → `{agents: [{id, name, host, ring, notes, addedAt, lastUsed}], code, host, max}`;
`PATCH /api/agents/remote/{id} {ring?, notes?, name?}`; `DELETE /api/agents/remote/{id}` (revoke: the token stops
working at the next request). All local only. Settings → Notes → For AI agents → *Agents on other machines*.

### 46.4 CLI

`orbit mcp --remote <host>` and `orbit hook [codex] --remote <host>` use the stored URL and token instead of
`endpoint.json` and `mcp.json`; they never start the connect flow (40). 401 → "Orbit on <pc> doesn't accept this
machine… pair it again"; a dial error → "Can't reach Orbit on <pc> over Tailscale…". The MCP instructions add that
Orbit runs on that PC ("this computer" in the tools means the PC; `files_put` reads files of the agent machine).
`orbit hook install claude|codex --remote <host>` writes the hook command with `--remote <host>`. `orbit agent-pair
--list` / `--forget <host>` show and delete stored PCs (forget doesn't revoke on the PC).

## 47. Reply to phone notifications and press their buttons from a PC (v4.9)

A PC's notification centre and its Windows toasts can reply to a phone notification (WhatsApp, Telegram, Signal,
Google Messages…) and press its buttons (Mark as read, Archive, Like…). The phone that posted it does the work and
decides. Phone: `notify/OrbitNotificationListener.kt`, `notify/NotifReplies.kt`, `shared/NotifActions.kt`; agent:
`internal/server/notif_actions.go`; dashboard: `components/Notifications.svelte`.

### 47.1 Buttons in `notification`

`notification` (10) gains `actions?: [{index, title, reply?, hint?}]`: `index` = the button's place in the
notification's `Notification.actions` on the phone, `title` its label (≤ 40 characters, no control characters),
`reply` = it takes typed text (a `RemoteInput` that allows free-form input), `hint` = the app's meaning from
`Action.getSemanticAction()`: `reply`, `mark_read`, `mark_unread`, `delete`, `archive`, `mute`, `unmute`,
`thumbs_up`, `thumbs_down`, `call` (a text-taking button without one is `reply`). At most 6.

The phone lists a button only when all of these hold:
- the phone's **Replies from PCs** is on (Settings → Modules → Notifications; default **on**, like *Share calls &
  SMS*, which lets paired PCs send SMS: both are gated the same way, 41.3), and the notification is sent at all (12:
  not an excluded app, not ongoing, not a group summary, not secret on the lock screen);
- the app isn't a banking, payment, wallet, crypto, authenticator or password app (`shared/ProtectedApps.kt`, also used
  by `notification_dismiss`, 19.6): a curated list of common packages (PhonePe, Google Pay, Paytm, Chase, Revolut,
  Monzo, Amex, PayPal, Indian / US / UK banks, Google Authenticator, Authy, Bitwarden…, Google Play services' sign-in
  prompts) and package prefixes, then any package or app name with a word like bank, pay, wallet, auth, secure; plus
  system apps. An "Approve sign-in" button never reaches a PC;
- no one-time code was hidden from the notification (*Forward one-time codes* off and a code found in its title and
  text, or in a button label: a lone 4–8 digit number such as "Copy 482913", or a code the check finds when the labels
  are read with the text, such as "Copy code" under a bare number): a code's notification keeps its buttons on the phone;
- the button has an intent and a label, was not added by the system (`isContextual`), doesn't ask for the phone to be
  unlocked (`isAuthenticationRequired`, Android 12+), doesn't open a screen (`PendingIntent.isActivity`, Android 12+:
  a screen opening on a phone in your pocket helps nobody, and Android blocks it from the background), and takes no
  input other than text (choice-only or data inputs). Before Android 12, where Orbit can't tell whether a button opens a
  screen, only reply buttons and buttons the app gave a meaning (a `hint`, Android 9+) are listed; before Android 9,
  only reply buttons.

The phone keeps each listed notification's `Notification.Action`s by key: refreshed on every post (also unchanged
repeats, so the handles are always the app's latest), dropped when the notification goes, at most 200 notifications,
24 h each. A notification that is reposted but no longer sent (now excluded, secret, empty, or *Send my notifications*
off) loses its buttons at once. A change of the buttons' labels sends the notification again.

The agent keeps the buttons on the feed item (`GET /api/notifications` items and the `notify` event gain
`actions`), capped the same way (6, labels cleaned to 40 characters, unknown hints dropped, each index once, 0..31).
An extension's notification (`x:` sender) never has any.

### 47.2 Messages

| type | body | direction | receiver does |
|---|---|---|---|
| `notification_action` | `{requestId, key, index, title, text?}` | PC → the phone that owns `key` | phone: checks and presses (41.3), then answers `notification_action_result` to `from` |
| `notification_action_result` | `{requestId, key, ok, error?}` | phone → the PC that asked | agent: ends the waiting request (41.4); a failure nobody waits for any more shows as a quiet toast "<phone>: Not sent" |

`title` is the label the PC saw: a different label at that index now ("The notification changed. Try again") is never
pressed. `text` (≤ 4000 characters, trimmed) only for a `reply` button; a plain button ignores it. Errors are short and
user-facing: *Replies from PCs are off on this phone*, *That notification is gone from the phone*, *That button is
gone*, *Type a reply first*, *That reply is too long*, *That button doesn't work any more* (the app cancelled its
intent), *Declined on the phone*, *The request expired*, *The phone couldn't do that*.

Agents keep `notification_action` in a phone's inbox for 2 min (like `ring`), and the phone answers "The request
expired" to one sent more than 3 min ago (or without a readable `time`), so a phone that comes back later never sends
an old reply.
Permission on `POST /api/msg` (19.5): `notification_action` needs `telephony` (a reply goes out as the phone's user,
like `sms_send`); `notification_action_result` needs `notify` and is handled only from a paired phone, addressed to
this agent.

### 47.3 The phone decides

Like `sms_send` (19.6): from a **paired PC** with origin `local` (typed at that PC's own dashboard or toast) and not
relayed (`relayedBy`) → pressed at once; from a paired PC otherwise → the full-screen confirm "<PC> wants to reply from
this phone" (with the text) or "<PC> wants to press “Mark as read” on a notification", Allow / Deny, 2 min, Allow needs
an unlock on a locked phone (`Msgs.unlockToAllow`). The first case doesn't ask for an unlock: exactly like a trusted
`sms_send` (`TelConsent.smsSend` sends at once), a reply the user typed at their own paired PC is theirs, and the
unlock rule guards only the confirm, where someone else may be asking. From anyone else (another phone, over the phone link or relayed) →
dropped, no answer. With *Replies from PCs* off, or *Send my notifications* off, a paired PC's request is answered
with an error. Pressing: a reply fills every free-form `RemoteInput` of the button with the text
(`RemoteInput.addResultsToIntent`, source `SOURCE_FREE_FORM_INPUT` on Android 9+) and sends its `PendingIntent` with
that fill-in; a plain button sends its `PendingIntent` as is.

### 47.4 Agent, toasts, dashboard

`POST /api/notifications/{id}/action` (local, module notifications) `{"index", "text"?}` → sends
`notification_action` (origin of the request: `local` for the dashboard session) to the phone that posted feed item
`id`, then waits up to 15 s for its `notification_action_result`: `200 {"ok":true}` done; `202
{"ok":true,"pending":true}` no answer yet (asleep, offline, or asking its user); `409 {"error"}` the phone refused or
failed (its message), or this PC isn't paired with that phone; `404` the item or the button is gone; `400` no index,
an empty reply for a reply button, or a reply over 4000 bytes. The same request (phone, notification key, button,
text) while an earlier one is unanswered — up to 2 min, its inbox time — isn't sent again: `202 pending` (a toast's
Send likewise), so a retry after "no answer yet" can't send a reply twice; an answer closes it.

**Windows toasts**: a mirrored notification with a reply button gets a text box ("Reply") and **Send** before its other
buttons (`<input id="reply" type="text"/>` + an action with `hint-inputId="reply"`), arguments
`orbit:notif:reply:<feed id>:<index>`. The COM activator copies the typed text out of
`NOTIFICATION_USER_INPUT_DATA` (≤ 8 entries, ≤ 8 KiB each). Windows passes the box with every activation of that toast
(Dismiss and a body click too), so only arguments starting `orbit:notif:reply:` go with the text to the agent
(`platform.OnToastReply`); the rest are plain clicks. The agent which checks the item, the button and the text as the endpoint does and sends with origin
`local` (the user typed it at this PC). It doesn't wait: a failure shows as a quiet toast "Not sent". The arguments
name the feed item and the button only, like Copy code; a process that activates the toast server needs a feed id
(random, 64 bits) and runs as the same user, who could open a dashboard session anyway (19.4).
**macOS / Linux**: their notifications get no reply box; a click opens the dashboard's notification centre, where the
item has its buttons and reply box.

**Dashboard**: an item shows the phone's plain buttons and, for its reply button, a button that opens an inline reply
box (focused; Enter sends, Esc closes the box and keeps the drawer open). The box and its feedback belong to the
phone + notification key, not the feed id, so typed text survives the notification being updated. Feedback is inline
under the item ("Reply sent", "<button>: done", "Sent to the phone, no answer yet", or the phone's error); after
"no answer yet" the box stays locked with its text for 2 min. An SMS item that already
offers the SMS conversation's own Reply (14) doesn't show its text-taking buttons again.

## 48. Privacy mode and pausing Orbit (v4.9.1)

### 48.1 Privacy mode

Keeps personal content off this PC's screen and out of its event stream. While it's on:

- phone notifications don't pop up as system notifications (`notify` drops everything but security notes);
- a mirrored notification still lands in the feed but isn't published as the `notify` event (V3-API 1), so the
  dashboard and other subscribers don't get it until they reload the feed;
- one-time-code cards (27.2) and order cards (38) stay off the island.

It's on when the user turns it on (`config.privacy.on`), and by itself while this screen is shared (unless
`config.privacy.autoOff`): a paired device holds a streaming screen session here (15), or another app shares the
screen. Windows looks at the visible top-level windows every 3 s for the small windows meeting apps and browsers
show while sharing ("meet.google.com is sharing your screen.", Teams' "Sharing control bar", Zoom's share toolbar,
Firefox's "Sharing Indicator"); other systems only see Orbit's own sessions. Turning privacy mode off by hand while
the screen is shared also sets `autoOff`, so it stays off.

### 48.2 Pausing Orbit

`config.privacy.pausedUntil` (at most 24 h ahead) turns Orbit off until then. While paused:

- every request from a paired device (phones, other PCs; `dev` / `devSoft` routes) gets
  `503 {"error":"Orbit is paused on <PC> until 6:40 PM.","paused":true,"until":"<RFC 3339>"}` with `Retry-After`;
- no message is delivered, forwarded or handled (10), so nothing syncs, rings or is sent out;
- nothing pops up and no island card shows (except this PC's own screenshot cards), and Home Assistant actions (30)
  are refused.

The dashboard on this PC keeps working, so the user can resume. A pause ends by itself at `pausedUntil`.

### 48.3 API (local dashboard only)

- `GET /api/privacy` → `{"on":bool,"manual":bool,"auto":bool,"sharing":bool,"sharingWith":"Zoom"|"<device> through
  Orbit"|"","paused":bool,"pausedUntil":"<RFC 3339>"|null}` — `on` is privacy mode now, `manual` turned on by hand,
  `auto` turns on by itself while shared.
- `PUT /api/privacy {"on"?:bool,"auto"?:bool}` → the same view.
- `PUT /api/pause {"hours":1–24}` (or `"minutes"`) → the view; `DELETE /api/pause` resumes.
- Event `privacy` (local session only) carries the view whenever it changes.
- Home and island shortcut id `privacy` toggles privacy mode (SYNC 2b).

### 48.4 Admin mode for screen sharing (Windows)

Normally Orbit captures the screen and injects input as you, at medium integrity: windows running as administrator
ignore remote input (UIPI) and UAC prompts on the secure desktop don't show up at all. **Admin mode** routes a control
session's capture and input through Orbit's elevated screen helper, so a phone or PC that may control this screen
also sees and answers admin windows and UAC prompts. Off by default; macOS, Linux and the Store build report
`supported:false`.

- **One-time setup, only on this PC.** Turning admin mode on the first time (dashboard → Settings → Screen sharing)
  shows Windows' UAC prompt for `Orbit.exe screen-admin install`. It copies Orbit.exe to
  `%ProgramFiles%\Orbit Screen Helper\OrbitScreenHelper.exe` (a folder only administrators can change, so the task
  never runs a file your own programs could swap) and registers the scheduled task **"Orbit screen helper"**: no
  trigger, runs `OrbitScreenHelper.exe screen-admin serve` as SYSTEM, and its security descriptor lets your account
  (besides administrators) read and start it. No more prompts afterwards. After an Orbit update the helper keeps its
  own version until admin mode is set up again (the wire protocol is versioned; a mismatch falls back, below).
- **On demand.** A control session in admin mode makes Orbit run the task (`schtasks /run`). As SYSTEM in session 0 it
  starts a copy of itself in the console session with its own token moved there (`WTSGetActiveConsoleSessionId`,
  `DuplicateTokenEx`, `SetTokenInformation(TokenSessionId)`, `CreateProcessAsUser` on `winsta0\default`), inside a job
  that ends it with the task. That copy follows the input desktop (`OpenInputDesktop` / `SetThreadDesktop`), so
  capture and `SendInput` reach elevated windows, the UAC prompt and the sign-in screen. It exits after 2 minutes
  without a connection.
- **The channel.** `\\.\pipe\orbit-screen-admin-<session>`, created by the helper as the first instance, owned by
  SYSTEM, open to SYSTEM and the signed-in user only (read and write, not create instances), local clients only. The
  helper accepts only a process of that user in that session whose image is the Orbit.exe recorded at setup; Orbit
  checks the pipe is owned by SYSTEM or Administrators before it sends anything. Requests are small binary frames:
  hello (version), open a monitor, grab (changed 16-row stripes only), hide cursor, input.
- **Sessions.** A control session (`POST /api/screen/session` with `control:true`, from a device allowed screen
  control) starts in admin mode when admin mode is on and set up; its reply carries `"admin":bool` and
  `GET /api/screen/info` carries `"admin":bool` (available). Admin sessions stream tiles / MJPEG, not H.264 (a video
  stream for one answers 409 and the viewer uses the basic stream). Each admin session start is logged, and the
  "Can see and control this screen" notice says "as administrator". If the helper can't start or stops, capture and
  input fall back to the normal way (logged); the dashboard's view shows the last error.

API:

- `GET /api/screen/admin` (local dashboard only) → `{"supported":bool,"installed":bool,"on":bool,"error"?:string}`.
- `PUT /api/screen/admin {"on":bool}` (local only) → the same view. `on:true` when the helper isn't set up shows the
  UAC prompt on this PC and answers when it was answered (at most ~60 s; a later "Yes" still turns it on). Declined →
  `on:false`, `error:"Windows didn't allow it: the permission prompt was declined"`. `on:false` turns admin mode off
  (running sessions switch back at once) and keeps the helper set up.
- `DELETE /api/screen/admin` (local only) → the view: admin mode off and the helper removed (one more UAC prompt).
  `Orbit.exe uninstall` removes it too.
- `POST /api/screen/admin/session?session=… {"on":bool}` (paired device, `screen_control` not denied, a control
  session) → `{"admin":bool}`: admin mode on or off for that session. 409 `Turn on Admin mode once in Orbit on <PC>
  (Settings → Screen sharing)` while it isn't on and set up. A running stream is handed over (the session stays) so
  the viewer's next stream captures the other way; input switches at once.
