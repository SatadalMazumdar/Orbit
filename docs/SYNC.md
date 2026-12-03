# Media island + cross-device sync (v3.1 spec)

Decisions 2026-11-04 (user): media playing on **any** device shows on top of the PC like the call island, can be
snoozed (from the island and from Settings), is movable to any position on any monitor and remembers where.
Two optional sync flags: **media sync** (start playing anywhere → everything else pauses) and **Do Not Disturb
sync** (turn DND on/off on any device → all devices follow). Phones show other devices' media as a media-style
notification (no overlay window: SYSTEM_ALERT_WINDOW stays removed for Play Protect / transparency).

## 1. Config (PC: `GET/PUT /api/config`, published in the `config` event)

```json
{"island": {"media": true, "thisPc": true, "snoozeUntil": "RFC3339|null", "snoozedDevices": ["<deviceId>"],
            "pos": {"monitor": "\\\\.\\DISPLAY2", "x": 0.5, "y": 0.02}},
 "sync":   {"media": false, "dnd": false}}
```

- `island.media`: show the media island at all (Settings switch). `thisPc`: also for this PC's own media.
- `snoozeUntil`: island hidden until then (snooze 1 h / until tomorrow 07:00 / until I turn it back on = far
  future). `snoozedDevices`: never show for these devices (island menu "Don't show for <device>").
- `pos`: last drop position — monitor device name + position of the pill centre as a fraction of that monitor's
  work area. Missing monitor → primary monitor, top-centre. Stored on drag end.
- `sync.media` / `sync.dnd`: default **false**. Changing a flag on any device broadcasts `sync_settings` (§3) so
  every device shows the same switch state.

As built (agent): `sync` also carries `"at"` (RFC 3339, omitted until the first change) — when the flags last
changed, here or by a received `sync_settings`, so newest-wins works across restarts. `PUT /api/config` takes partial
`island` / `sync` objects (absent members unchanged; `"snoozeUntil": null` un-snoozes, `"pos": null` resets);
`snoozeUntil` "until I turn it back on" = `9999-01-01T00:00:00Z`. Validation: `pos.x`/`pos.y` within 0..1, `monitor`
≤ 64 bytes, `snoozedDevices` ≤ 64 ids (deduplicated). Only a PUT that changes `sync.media`/`sync.dnd` stamps `at` and
broadcasts. Go: `cfg.Get().Island` / `.Sync`; `Store.SnoozeIsland(t)`, `Store.SetIslandPos(*IslandPos)`,
`Store.HideIslandFor(id, bool)` (all go through `Store.Update`, so the `config` event follows);
`Island.Snoozed(now)`, `Island.HiddenFor(id)`. The `config` event and `hello.config` carry `island` and `sync`.

Phone settings mirror the two sync flags and have their own "Show other devices' media" switch + snooze
(notification action) — phone-local, stored in OrbitSettings.

## 2. Media island (PC, native window, same pill engine as the call island)

- Source: now-playing of every device in the registry (`Device.media`, PCs + phones + phone-link phones), plus
  this PC (if `thisPc`). Shows the device whose media most recently changed to `playing`.
- States: hidden → **expanded** (art, title · artist, "on <device>", prev / play-pause / next, progress; 6 s after
  a new track or a play-start) → **compact** pill (art, title, play-pause) → hidden 30 s after everything is
  paused/stopped. Hover expands, mouse leave compacts after 2 s. Click title = open that device in the dashboard.
- Controls route through the existing media actions (local, other PC, phone via `media_control`, phone-link direct).
- Windows: drag anywhere with the mouse (any monitor, DPI-aware per monitor), snap to the top/bottom edges and
  centre of a monitor within 24 px, position saved to `island.pos` on drop. The Mac Island can't be dragged: it
  lives at the top centre of every display and ignores `island.pos` without changing it (2a, "The Mac Island").
  Right-click / ⋯ menu: Snooze 1 h · Snooze until tomorrow · Don't show for <device> · Island settings… · Hide.
- The call island has priority: while a call is shown, a media island in its way hides (it never moves down out of
  the way: the island stays on its edge), and comes back at its spot after the call. On the Mac the call takes the media card's place in the same
  card instead.
- Never takes focus, hidden from screen capture (like the call island), honours Windows "Show animations" off,
  keyboard reachable via the tray (no global hotkey added).

## 2a. Quiet island (3.3): the bar, edge reveal, auto-hide, settings inside the island

Decisions 2026-11-04 (user): "no noise on my screen, but easy to reach". Like Wispr Flow's bar: the island lives as
a small bar and comes out when the mouse goes to the screen edge; media pops up for a few seconds and tucks itself
away; it can be closed with × or swiped away; calls stay up (or fold after 10 s); everything is configurable from the
island itself.

Config (`island`, PUT partial like the rest; defaults in brackets):

| key | meaning |
|---|---|
| `hideAfter` [10] | seconds a new song / play-start shows the card before it tucks into the bar. `0` = keep showing: the card for 6 s, then the compact pill while something plays (the 3.1 behaviour). Allowed `0` or `3..60`; the island offers 5 / 10 / 15 / 30 / Never |
| `callHideAfter` [0] | seconds the call island stays open before it folds into a bar; `0` = open until the call ends. Allowed `0` or `5..60`; offered: Keep showing / 10 s |
| `bar` [true; Windows: false] | show the small bar where the island lives while it is tucked away. Windows only: the Mac has no bar and ignores it. Off by default on Windows since 4.9 (2e) |
| `reveal` [true] | rest the mouse against that screen edge (above / below the bar) to open the island. On the Mac: point at the notch or the invisible pill |
| `popUp` [true; Windows: false] | open by itself on a new song / play-start; off = only when you go to it. Songs only: cards (2c) always peek (since 4.9). Off by default on Windows since 4.9 (2e) |
| `shortcuts` [true] | Home's shortcuts as a row on the open island (2b) |
| `opening` ["swell"] | the Mac Island's opening style: `classic` (a slower, softer spring), `swell`, `bouncy` (a springier open that passes its size by about 12 %) or `snappy` (quick, with no overshoot). It sets only how the card grows open and folds closed (the open spring, the stretch lag and the close); first contact, the rest, the stay and the wings are the same in every style (`docs/wayfinder/island-smoothness/SPEC.md` addendum). Any other value is refused; a missing or unknown stored value is `swell`, including the retired `glow` and `instant`. Windows ignores it |
| `layout` ["minimal"] | how the Windows island looks (2e): `minimal` (a slim, wide bar with the battery ring; the open island wider and lower, the shortcuts floating beside it), `compact` (the bar is just the battery ring) or `classic` (the thin bar and the taller card, as before 4.8). Any other value is refused; a missing or unknown stored value is `minimal`. Dashboard → Settings → Island → *Layout*, or the island's own settings. The Mac ignores it |
| `batteryRing` [true] | the battery ring (2e); `false` turns it off wherever `batteryRingAt` points |
| `batteryRingAt` ["taskbar"] | where the battery ring shows (2e, Windows): `taskbar` (Orbit's notification-area icon becomes the ring; the default since 4.9) or `island` (the island's right in the minimal and compact layouts). Any other value is refused; a missing or unknown stored value is `taskbar`. Dashboard → Settings → Island → *Battery ring*: In the taskbar / On the island / Off (= `batteryRing` false, the place kept). The Mac and Linux ignore it |
| `floatShortcuts` [true] | in the minimal and compact layouts, Home's shortcuts float in their own pill beside the open island; off = a row inside it |
| `timerPill` [true] | the timer pill (2d): a small pill with the time left stays on the island while a timer runs or is paused, or focus is on. Dashboard → Settings → Island → *Timer pill* |
| `side` ["center"] | where on the top edge the Mac Island sits: `center` (the notch, or the invisible pill at the top centre), `left` or `right` (always the invisible pill, flush with the top at 22 % / 78 % of the display's width, 8 points clear of a notch; whatever opens grows out of it and stays on the display). The menu bar stays usable (the hover area takes no clicks). Set from the island's own settings (Position) or the dashboard (Position on the top edge). Any other value is refused; a missing or unknown stored value is `center`. Windows ignores it (its island uses `pos`) |

States of the media island (`platform/mediaisland.go`, `mediaMachine`, tested on every OS):

- **off**: `island.media` off or snoozed — no window, no mouse polling.
- **bar** (Windows): a 48 × 6 px rounded bar (dimmed) at the island's spot. Without `bar` the window stays hidden,
  but with `reveal` the spot still answers the mouse. On the Mac the island tucks away into the notch or the
  invisible pill instead.
- **peek**: the card, on a play-start / new track with `popUp`, for `hideAfter` s. The mouse on it pauses the timer;
  1 s after it leaves, back to the bar.
- **open**: the mouse on the bar, or resting ~0.2 s against the screen edge within the card's width of the spot (a
  3 px band at the work area's edge). Shows the current or last media — or "Nothing playing" — and stays while the
  mouse is on it; 0.7 s after the mouse leaves, back to the bar (or the compact pill). The Mac rests 0.1 s on its
  hover area and stays 0.55 s.
- **settings**: ⚙ on the card or right-click → *Island settings*: chips for Hide after, Calls, Pop up on new songs,
  Shortcuts, Show bar, Snooze 1 h / Until tomorrow / Turn off, and *All settings…* (dashboard). The Mac has no Show
  bar chip and adds Open from the screen edge and Opening. Changes apply at once. Done, or 1.5 s after the mouse
  leaves, closes it.
- **width / screen shares** (dashboard only): `island.width` (`normal` 420, `wide` 500, `wider` 580 logical px or
  points) sets the open card's and the settings card's width on both platforms. `island.inShare` (default off) lets
  both islands — media and call — show in screen shares, recordings and screenshots; off keeps them out
  (`WDA_EXCLUDEFROMCAPTURE` on Windows, `NSWindowSharingNone` on the Mac). A card's buttons shrink to fit the row
  (the widest first, their labels cut with …), so an agent's long answers never run off the island.
- **× / swipe**: × on the card, or dragging it ≥ 24 px towards the edge it lives on and letting go, tucks it into the
  bar (it follows the mouse and fades while swiping). It doesn't peek again for that track; the mouse must leave
  before hovering reopens it. On the Mac only a swipe up of 24 points or more tucks it away; a drag in any other
  direction does nothing.

Placement (Windows): the island lives at the top or bottom edge of any display — a drag snaps to the nearer of the
two (and to the centre); default primary display, top-centre. The bar and the card share that spot; the card grows out of
the bar. While a full-screen app, game or presentation runs (`SHQueryUserNotificationState` busy / D3D full screen /
presentation mode; on the Mac: another app's window covers the display, from `CGWindowListCopyWindowInfo` frames only) there is no peek, no bar and no reveal. On the Mac this counts per display ("The Mac Island" below).

Calls (Windows): the call island shows as before. With `callHideAfter`, it folds into a green, softly pulsing bar
at its spot that many seconds after the calls last changed state (a new call, ringing → active, …); the mouse on the
bar or against the top edge unfolds it while the mouse stays. The ended card still shows for 2 s. The media island
stays out of its way (as before). On the Mac calls show in the card ("The Mac Island" below).

Quick use: a click on the art or title opens that device in the dashboard; a middle-click anywhere on the island
plays / pauses; the mouse wheel does nothing. Every button answers within at least 32 px.

Look: the card is tinted with the album art's dominant colour (computed once per cover; dark or light with the
system theme, so text stays readable; grey covers stay neutral), with a hairline edge, a soft shadow on Windows, and
the progress line, the playing bar and selected chips in that colour.

Look on the Mac: a solid black card with square top corners and rounded bottom ones, flush with the top of the
display. The progress line keeps the art's colour.

Animation: the card grows out of the bar with a spring (≈ 0.4 s, slight overshoot) and its content fades in once
the shape has nearly arrived; closing is quicker (no overshoot). The Mac's motion is in "The Mac Island" below.
"Show animations" off (Windows) / Reduce motion (macOS): no animation.

Mouse position: on Windows, only while the island is a bar (or hidden) with `reveal` on, the island's own window
reads the pointer position about 20 times a second (`GetCursorPos`) to see whether it rests at that edge. The Mac
doesn't read it on a timer: each display's hover area is a small window with a tracking area, which macOS tells
when the pointer enters or leaves. The Mac reads `NSEvent.mouseLocation` once when a hover area appears or moves,
and once when the rest ends, to check the pointer is still there. Nothing is stored or sent; no hooks or event taps
are installed (docs/TRANSPARENCY.md).

### The Mac Island (notch design)

Since the island-smoothness work (`docs/wayfinder/island-smoothness/SPEC.md`). Mac only; the Windows island
above is unchanged. Logic in `platform/islandmac.go` and `platform/mediaisland.go` (tested on every OS), drawing
in `mediaisland_darwin.go`, `callisland_darwin.go` and `pill_darwin.go`.

- **Every display.** Each display has the island at its top centre: the notch on a display with one, an invisible
  pill on every other display. Tucked away, the notch is a black shape just inside the real notch, so nothing
  shows; the invisible pill rests as a see-through 120 × 1 point shape. There is no bar and no dragging, and
  `island.bar` and `island.pos` are ignored (`island.pos` stays as it is for Windows).
- **Hover area.** The real notch (from `NSScreen` `auxiliaryTopLeftArea`, `auxiliaryTopRightArea` and
  `safeAreaInsets`), or on a display without one a 180-point-wide area the menu bar's height at the top centre.
  While wings show, they are part of it. It counts in every state: tucked away it starts the rest, peeking it
  holds the peek, open it keeps the card.
- **Opening.** On first contact the notch swells 16 × 4 points and brightens (nothing shows on the invisible
  pill). After a 0.1 s rest the card opens on the display the pointer is on, as a black card that grows out of
  the notch on a spring (Core Animation, at the display's frame rate). Leaving before the rest ends cancels it.
  The card stays 0.55 s after the pointer leaves both the card and the hover area, then folds back in 0.23 s.
  Pointing at the hover area while it folds reopens it at once. While the shape changes size, the content stays
  at its top and each part moves with the side it sits on: the art and the title with the left edge, the controls,
  × and a card's countdown with the right edge, the progress bar and the hairline stretch, and the grab handle
  stays centred. The wings do the same (the art with the left wing, the indicator with the right). `island.opening`
  picks how the card grows and folds: Classic, Swell (the default), Bouncy or Snappy. The settings card keeps its
  1.5 s.
- **One card at a time.** Opening the card on another display closes the first one at once, without the stay.
  Peeks, the compact pill and a waiting card appear on the display the pointer is on.
- **Wings.** Small shapes widen the notch sideways at its own height instead of hanging below the menu bar: the
  compact pill (about 300 points: the art and a playing indicator), a folded call (about 250 points: a pulsing
  green dot and the call time) and a waiting card (about 250 points: the card's icon and a short word such as
  "Code"). On a display without a notch they are a black pill the menu bar's height. Clicks on the wings go
  through to the menu bar.
- **Calls in the card.** There is no separate call window. Ringing, answering, active, ended, the
  dial prompt and several calls show in the same 420-point black card, in place of the media card. A ringing call
  shows on every display at once; once answered, declined or folded, it stays on the display it was handled on
  (or the pointer's). `callHideAfter` folds it into wings.
- **Controls.** ⏯ sends `play` or `pause` (what the button shows) and flips the icon on the click; ⏮ and ⏭ dim the
  title and hold the progress line at 0 until the new track arrives. A pending press beats stale readings of the
  same track. If the command fails the island snaps back and shows the error; if nothing confirms it within 2 s
  (this Mac's players) or 6 s (a phone or another PC) it quietly shows the real state. There is no spinner. Presses
  to a phone expire from its inbox after 10 s (PROTOCOL 22.2).
- **Playback changes.** Music's and Spotify's playback notifications update the island at once, and the position
  and artwork are read in-process. The 3 s device poll stays as the safety net for seeks, which post nothing; the
  position is also read once each time the card appears.
- **Progress line.** One Core Animation animation, so it moves every frame. A correction under 1 s glides; a larger
  one jumps. Pause freezes it.
- **Full screen, per display.** On a display covered by a full-screen app, its hover area, peeks and wings are off
  (and a peek due while the pointer is there doesn't show anywhere); calls still show. Other displays carry on. The
  check runs when the active app, the Space or the screens change, with the window list read off the main thread.
- **Clicks.** The window only takes clicks while the pointer is on the open card's shape; everywhere else,
  including the tucked-away notch and the wings, clicks go to the app underneath.
- Needs macOS 14 or later.

## 2b. Shortcuts on the island

Home's shortcut row (the dashboard hands it over: `PUT /api/app/shortcuts`, `homeShortcuts`, at most 12) shows as a
row of round icon buttons under the open card — also on the "Nothing playing" card, so the island is a quick
launcher without music. Up to 6 buttons; with more, the 6th is ⋯ and lists the rest in a menu. Hovering a button
names it and its device next to the row. A click runs the shortcut on this PC's agent (`RunHomeShortcut`: the same
built-ins, scenes and device actions as Home; opening a screen or an app goes through the dashboard window): a
spinner while it runs, then a green ✓ for a moment, or a red ✕ with the error for a few seconds. Shortcuts that
Home asks to hold (destructive: sleep, shut down …) arm on the first click (red, "Click again to run") and run on a
second click within 3 s; any other click, or the mouse leaving the island, disarms them. Picking one from the ⋯
menu runs it at once (the menu is the confirmation). `island.shortcuts` (the *Shortcuts* chip in the island's
settings, or right-click → *Hide shortcuts* / *Show shortcuts*) hides the row; without shortcuts there is no row.
The Mac island has the same row with SF Symbols.

## 2c. Cards on the island

Features put short cards on this PC's island (`platform.IslandCard`, server `ShowCard(card, onButton)` /
`HideCard(id)`): a one-time code (`otp`, `Secret`: the code shows only with the mouse on the card), a meeting about
to start (`meeting`), a timer (`timer`, `Ends`: counts down), an alert (`alert`: low battery, left behind), a
finished job (`job`), or anything else (`info`). A new card opens the island like a new song (whatever `popUp` says, since 4.9) and
folds back after `hideAfter` (`Sticky`: after 20 s) and waits there; `Until` removes it by itself. Up to 3 buttons; × dismisses (the
feature hears `""`). The first card shows above the media card; more wait behind it ("+2"). Urgent kinds (otp,
meeting, alert) go first. At most 8.

As built (3.8, Windows + Mac; logic in `platform/mediaisland.go`, tested on every OS): a card is "new" when the first
card's ID, kind or title changes (a Pomodoro going to its break, a timer that is done re-open the island; its
countdown, text or buttons changing don't). It peeks for `hideAfter` (6 s with "keep showing"); a `Sticky` one for 20 s
(`islandStickyPeek`; `hideAfter` when that is longer). After its peek every card waits tucked away (Windows tints
the bar, the Mac shows its wings) until × on the island, a swipe, or the card going; hovering a card ends its peek
like a song's, a Sticky one too. No peek over a full-screen app: a card that came then has its peek when that app is
gone. Layout, from the top of the open card: a round icon tinted with the card's accent (`live` green,
`warn` amber, `bad` red, else the island's accent), the title, the text (`Secret`: "••••••" in the title font until
the mouse is on the island), the countdown to `Ends` at the right ("4:59", "1:02:03"; redrawn every second, gone once
`Ends` passed), × with "+N" under it, the buttons under the text (pills ≥ 64 px wide, 30 px high answering within
36 px; `Primary` filled with the accent); a hairline, then the media part — or, with nothing playing, the card alone
(no "Nothing playing"), with the shortcut row under either. While a card waits and nothing plays, the tucked-away
bar takes the card's accent (Windows). On the Mac a waiting card shows as wings beside the notch: its icon in its
colour and a short word ("Code", "Event", "Timer"). Clicks go to `host.Card(cardID, buttonID)` on their own goroutine; the agent updates
the cards. The render test draws card frames 23–30 (`mediaisland_render_windows_test.go`).

## 2d. The timer pill

While a timer runs or is paused, a Pomodoro runs, or focus is on (PROTOCOL 25), the tucked-away island stays a small
pill instead of the bar (Windows: 112 × 30 px at the island's spot) or the notch (the Mac: wings beside it, the icon
left and the time right), on top of everything, until the timer or focus ends. It shows a round icon in the accent
colour and the time left ("12:34", "1:02:03"), ticking every second on the island itself: the running timer that
ends first; else a paused one (⏸ and its time left); else "Focus". A Pomodoro's focus phase and focus are green
(`live`). The mouse on it opens the island as usual (the timer's card with Pause / +5 min / Stop); × on that card
doesn't hide the pill. It goes before the compact pill and a waiting card, except on the Mac, where a waiting
sign-in code, meeting or alert shows its wings first. None over a full-screen app. Agent: `server/timer_pill.go`
(`platform.SetIslandMini`); phase `phaseMini` in `platform/mediaisland.go`; `island.timerPill` (nil = on) turns it off.
The render test draws it in frames 36–40.

## 2e. Layouts and the battery ring (4.8, Windows)

`island.layout` picks how the Windows island looks; behaviour (peeks, cards, calls, the edge, drag and drop, the
timer pill) is the same in all three. Sizes in logical px:

| | tucked away | open | compact pill / timer pill |
|---|---|---|---|
| `minimal` | a 216 × 26 slim bar 8 px from its edge: what plays (round art and title), else a waiting card's icon and title, else a battery running low or the idle title; the battery ring at its right | island.width + 100 wide (520 / 600 / 680), the media part 64 high: art, title / sub / a thin progress line, ⏮ ⏯ ⏭, the ring, ⚙; a card is one 54-high row with its buttons inline at the right when they fit (else a row under it); cards with progress keep their own section | 280 × 32 / 104 × 26 |
| `compact` | a 40 × 26 pill with only the ring (the thin bar when there is no battery to show) | like minimal, at island.width | as minimal |
| `classic` | the 48 × 6 bar | the 84-high card with the shortcut row inside (2, 2b) | 248 × 40 / 112 × 30 |

**Battery ring.** One ring, an arc per device that reports a battery, outer to inner: online phones, this PC (a
laptop), other PCs, then accessories (earbuds, a watch); at most 4, hidden devices left out (agent:
`server/island_idle.go` `islandBatteries`, `platform.SetIslandBatteries`). Each arc is the level on a faint track:
the text colour normally, amber at 30 % or less, red at 15 % or less, green while charging. On the open island the
mouse on the ring names them in the text column (a column per device: name, level, a bolt while charging); the
window title (screen readers) lists them too. `island.batteryRing` off hides it.

**In the taskbar.** With `island.batteryRingAt` `taskbar` the island doesn't draw the ring (nor its "battery running
low" line in the minimal bar); Orbit's tray icon becomes it instead, whether or not the media island is on: the same
arcs, order and tones on a faint track around a small Orbit dot, the dot and normal arcs in the taskbar's text colour
(white on a dark taskbar, near-black on a light one, from `SystemUsesLightTheme`). The tooltip's first line names the
levels ("Pixel 8 64% · Buds 40% · This PC 81% charging"; names shortened, then left out, to fit the 127-character
tooltip), then Orbit's usual status when both fit. No device with a battery: the normal Orbit icon. The icon is drawn
in pure Go (`platform/trayring.go`, anti-aliased) at 16, 20, 24, 32, 40, 48 and 64 px into one `.ico` with PNG
entries — the tray library loads the icon at the large-icon size and the shell halves it, so both sets are native —
and only when what it shows changes: each level to the nearest 5 %, its tone, the taskbar's theme (checked on the
island's refresh, no timer of its own). The tray library writes each icon to `%TEMP%\systray_temp_icon_<md5>`; Orbit
deletes the previous ring's file when it changes. Agent: `server/media_island.go` → `platform.SetTrayBatteries` →
`tray.SetRing`. `ORBIT_TRAY_PREVIEW=<dir> go test -run TrayRingPreview ./internal/platform` writes previews.

While the dashboard window is open its taskbar button and title bar show the same ring (`WM_SETICON`, small and big
at the window's DPI, drawn by the same code), and Orbit's own icon again when there is no ring. The ring follows the
island's refresh: at once on start, on every `devices` event while the media island is on, else within 2 s (a phone
that reports later included).

**Quiet by default (4.9, Windows).** The ring is in the taskbar, so the island keeps nothing on screen: `bar` and
`popUp` are off by default. A config written before 4.9 (no `batteryRingAt`) is moved once at start
(`config.migrateRingTaskbar`): `batteryRingAt` `taskbar`, and on Windows `bar` and `popUp` off; storing
`batteryRingAt` keeps it from running again, so turning them back on sticks. The island still comes out for what
happens: every card peeks whatever `popUp` says (an agent's question, a meeting, a delivery, a code), the timer pill
stays (2d), calls show as before, and the screen edge still opens it (`reveal`). Settings → Island has *Show the bar
while tucked away* next to the ring's choice, and *Pop up on new songs*; with the ring in the taskbar and the bar on,
the ring's row offers *Hide the bar* (never switched by itself). The Mac keeps `bar` and `popUp` on.

**Floating shortcuts.** With `island.floatShortcuts` on, the row (2b) leaves the card and floats as its own pill
10 px to the left of the open island, level with its first row (on the right when the screen's edge is too near).
It is drawn into the island's own layered window, so the mouse moving between the two keeps the island open, and
its buttons are hit-tested like the rest. A shortcut's name, "Click again to run" and how a run went show in the
island's text column while it is there. Code: `platform/mediaisland_slim_windows.go`; the render test draws every
frame in each layout (`<layout>-<theme>-<dpi>-<frame>.png`), frames 41–46 for the slim layouts.

## 3. Sync messages (PROTOCOL `Msg`, `to: "*"`, relayed PC ↔ phones, and directly over the phone link)

| type | body | sent when | receivers do |
|---|---|---|---|
| `sync_settings` | `{media:bool, dnd:bool, at}` | a sync flag changed by the user | store flags (newest `at` wins), update UI |
| `media_sync` | `{device, app?, title?, at}` | **local, user-initiated** play-start on `device` while `sync.media` is on | pause own local media if it is playing and started before `at` |
| `dnd_sync` | `{on:bool, device, at}` | **local, user-initiated** DND change while `sync.dnd` is on | set own DND to `on` if different |

Rules (both sides must implement them identically):
- **Echo suppression**: a change that a device makes *because of* a sync message is remembered for 5 s
  (`appliedFromSync`) and never re-broadcast. Only play-*starts* trigger `media_sync`; pauses never do.
- **Ordering**: newest `at` wins (clock skew tolerance 2 s; PCs clamp `at` like other msgs). A device ignores
  `media_sync` whose `at` is older than its own latest play-start.
- **Orbit's own sounds are not media**: ring tones and find tones never trigger sync.
- **Calls**: while a call is active, media sync pauses but never auto-resumes anything.
- Permissions: `media_sync` → media; `dnd_sync` / `sync_settings` → notify-free "control" level (map to the media
  permission in `msgPerm`) so "control" trust devices participate. **Turning DND sync on** (a `sync_settings` with
  `dnd:true` while it is off here) and a `dnd_set` with `on:true` also need the notify permission ("full" trust)
  of the sender — and of the PC that relayed it (`relayedBy`, PROTOCOL 19.3): they quiet this PC's toasts. Without
  it the rest of the message applies and DND sync stays off.
- Security toasts (blocked failed attempts, a new pairing, screen sharing started) always show, whatever DND sync,
  following another device's DND or a focus session would quiet.
- Dedupe: the same message may arrive via PC relay and phone link — dedupe by message id (existing `seen` set).

As built (agent, `server/sync.go`):
- Bodies are `model.SyncSettingsBody`, `MediaSyncBody`, `DNDSyncBody`; `at` missing = the message `time`. Received
  `at` is clamped to ±5 min like every message and to **at most now + 2 s** (the skew tolerance).
- `sync_settings` applies when its `at` is strictly newer than the stored `sync.at`; it is relayed (phones' inboxes,
  other PCs) but never re-sent by the receiver.
- `media_sync` with `device` = this PC is ignored; otherwise the PC pauses its Windows media if playing and its own
  latest play-start is not newer than `at` (a play-start from before Orbit looked counts as oldest). It also drops a
  call's pending "resume media after the call". `media_sync` waits in a phone's inbox for 2 min only (like `ring`).
- Play-start detection: while `sync.media` is on the PC reads its media session every second (through the 2 s
  cache); a paused/stopped/none → playing transition is a play-start. The first reading after switching on is a
  baseline. Not sent: within 5 s of a media command Orbit issued on this PC (`POST /api/media`, the play/pause /
  next / previous / pause_media actions, a call pausing or resuming media) or of a pause it applied from
  `media_sync`, and while a call is in progress (answered/placed, not ringing).
- PCs never send `media_sync` for a phone: a phone's report going to `playing` is only shown. Phones send their own.
- DND: read every 3 s; the first reading is a baseline; a change within 5 s of one Orbit applied from `dnd_sync` is
  not sent. `dnd_sync` older than the newest DND change this PC has seen (local or received) is ignored.

Extra message (dashboard DND switch for one device): `dnd_set` `{on:bool}`, `to` = that device id, permission media.
Sent by `POST /api/devices/{id}/dnd {"on":bool}` (local session) to a paired phone whose `dndSettable` is true;
`409` for this PC when Windows can't switch it. The phone switches its DND (with access) — a user's request, so with
`sync.dnd` on it then sends `dnd_sync` as for any local change.

## 4. Do Not Disturb per platform

- **Android**: `NotificationManager.setInterruptionFilter(PRIORITY / ALL)` — needs DND access (already requested
  by the phone-link control switch); listen with `ACTION_INTERRUPTION_FILTER_CHANGED`. Without access: show
  "Allow Do Not Disturb access to sync" in settings, never fail silently.
- **Windows**: read the state with documented APIs where possible (`SHQueryUserNotificationState` → QUNS_QUIET_TIME,
  or the Focus/DND state the shell exposes); set it with the most transparent available method — document the
  exact mechanism (registry value / API) in docs/TRANSPARENCY.md. If Windows offers no safe way to *set* DND on a
  given build, the PC still *sends* its DND changes and, on receive, only suppresses Orbit's own toasts + shows
  "Phone is in Do Not Disturb" — say so in the settings row instead of pretending.
- Dashboard + phone show each device's DND state (`dnd` on the Device, V3-API).

As built: flat fields on `Status`, phone `Report` (also phone-link phones, same `POST /api/report`) and `Device`:
`"dnd": bool` (absent = unknown), `"dndSettable"?: true`, `"dndFollowing"?: "<device name>"`. `dndSettable` = Orbit
can switch it there → `caps` gets `"dnd"` (phones: send it while DND access is granted; Android currently sends only
`dnd`, so phones show their state without a dashboard switch). `dndFollowing` (PCs only): this PC can't switch
Windows' DND and keeps Orbit's own toasts quiet because that device is in DND (`dnd` is then true). Times (`at`,
`time`) may carry fractions of a second (RFC 3339 with milliseconds, as Android sends).

**Windows, as built** (`platform/dnd_windows.go`): Microsoft documents no API for the Do not disturb toggle. Orbit
uses the shell's own out-of-process `QuietHoursSettings` COM server (CLSID `f53321fa-34f8-4b7f-b9a3-361877cb94cf`,
interface `IQuietHoursSettings` `6bff4732-81ec-4ffb-ae67-b6c1bc29631f`, undocumented) — what Settings and the
notification centre's bell call. Read: `UserSelectedProfile` other than `Microsoft.QuietHoursProfile.Unrestricted`,
or `SHQueryUserNotificationState` = `QUNS_QUIET_TIME` (documented; automatic rules). Set: `UserSelectedProfile` =
`.PriorityOnly` (on) / `.Unrestricted` (off), read back to confirm. Publishing the WNF state
`WNF_SHEL_QUIETHOURS_ACTIVE_PROFILE_CHANGED` is ignored by Windows 11's shell (tested on 26300) and the CloudStore
blob doesn't apply live, so neither is used. `settable` = the server answered (a failure is retried after a minute,
since Orbit may start before the shell). Where it is missing: no `"dnd"` cap; on a received `dnd_sync` the PC
follows by silencing Orbit's own toasts and shows "Do Not Disturb · following <device>"; the Settings row says
"Windows can't switch Do Not Disturb automatically on this PC".
