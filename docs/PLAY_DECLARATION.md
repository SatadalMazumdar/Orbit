# Google Play permissions declaration (draft)

> **DRAFT for the maintainer to review before submitting.** Written from the code on this branch
> (`android/app/src/main/AndroidManifest.xml`, `android/app/src/play/AndroidManifest.xml`,
> `android/app/src/main/java/dev/orbit/app/ui/Disclosure.kt`). Check every answer against the current Play Console
> forms and policies before pasting it in; Google changes the wording and the exception lists. Nothing here has been
> submitted or approved.

This covers the `play` flavor (`./build.sh android-play`, `:app:bundlePlayRelease`), application id `dev.orbit`.
The app never installs other APKs or updates itself: it doesn't declare `REQUEST_INSTALL_PACKAGES`, and the Play
build's `android/app/src/play/AndroidManifest.xml` removes it in case a library ever adds it. It never declares
`READ_LOGS`, `SYSTEM_ALERT_WINDOW`, `QUERY_ALL_PACKAGES`, `BLUETOOTH_SCAN` or an accessibility service.

## App description for reviewers

Orbit is a companion app for the user's own computers. The user installs the Orbit desktop app on their Windows,
macOS or Linux PCs and pairs this phone with each PC (QR code or one-time code). The phone and the PCs then talk
directly to each other over the user's own Tailscale network or home Wi-Fi; there is no Orbit server, and no data is
sent to the developer or any third party. On the PC the user sees the phone's battery, notifications, texts and
calls, and can reply to texts, answer or decline calls, send files and links, and ring the phone. From the phone the
user can lock, sleep, wake and control their PCs.

Every sensitive permission is optional, off until the user turns on the feature that needs it, and asked for only
after an in-app prominent disclosure ("Before you allow": what Orbit accesses, where it goes, why, and how to turn it
off), followed by Android's own prompt.

Test instructions for review: the features need a paired PC. Provide a review build of the desktop agent and a test
Tailscale account, or a demo video (see "Open items").

## SMS and Call Log permissions

**Permissions:** `READ_SMS`, `RECEIVE_SMS`, `SEND_SMS`, `READ_CALL_LOG`.
(Related, not restricted by this policy: `READ_PHONE_STATE`, `CALL_PHONE`, `ANSWER_PHONE_CALLS`, `READ_CONTACTS`.)

**Core functionality / permitted exception (select):**
- *Cross-device synchronization or transfer of SMS or calls*: the user reads, is notified about and replies to their
  texts, and sees, answers, declines and places their phone calls, on their own paired computers.
- *Connected device companion app*: Orbit is the phone-side companion of the Orbit desktop app on the user's own
  PCs; pairing is per device and confirmed on both sides.

**Declaration text (draft):**

> Orbit syncs the user's SMS and calls with the user's own computers, which run the Orbit desktop app and are paired
> with this phone. With the optional "Calls & SMS" feature on:
>
> - READ_SMS: shows the user's SMS conversations on their paired PCs so they can read and reply there. One-time
>   codes are hidden unless the user allows them.
> - RECEIVE_SMS: shows a new text on the user's PCs when it arrives.
> - SEND_SMS: sends the reply the user typed on their own PC. A text requested from anywhere other than that PC's
>   own screen is confirmed on the phone first.
> - READ_CALL_LOG: Android provides the ringing caller's number only with this permission; Orbit uses it to show who
>   is calling on the user's PCs, and lists recent calls there when the user opens Calls on a PC.
>
> The data goes only to the user's own paired devices, directly over the user's Tailscale network or home network
> (encrypted). Orbit has no servers; nothing is sent to the developer or third parties, and nothing is used for ads.
> The feature is off by default; it is turned on in Settings → Calls & SMS after an in-app disclosure, and turned
> off there ("Share calls & SMS with my devices") or in Android's settings.

In-app disclosure shown before the prompt (`Disclosure.kt`, SMS and CALLS):

- SMS: "Your text messages: Orbit reads your SMS conversations, is told when a new SMS arrives, and sends the texts
  you write on your PCs (a text asked for from anywhere but that PC's own screen is confirmed here first)." Why:
  "Lets you read, get notified about and reply to your texts from your PCs: cross-device SMS sync."
- Calls: "Your phone's call state (ringing, in a call), the caller's number from the call log, recent calls, your
  contacts' names and numbers, and the ability to answer, decline, end and place calls." Why: "Shows who's calling on
  your PCs with the caller's name, lets you answer, decline or hang up from a PC, place a call from a PC ("call
  mom"), and lists recent calls there."
- Both: "Where it goes: Only to your own paired devices (your PCs and phones), directly over Tailscale or your home
  network. Orbit has no servers: nothing is sent to the developer or to any third party, and it isn't used for ads."

**Video:** record pairing a PC, turning on Calls & SMS (disclosure → Android prompt), an incoming text and call
showing on the PC, a reply sent from the PC, and the off switch.

## Location (including background location)

**Permissions:** `ACCESS_COARSE_LOCATION`, `ACCESS_FINE_LOCATION`, `ACCESS_BACKGROUND_LOCATION` (asked separately,
after foreground location).

**Declaration text (draft):**

> Foreground location: shows the name of the Wi-Fi network the phone is on (Android treats it as location) on the
> user's own PCs, and puts the phone's last known position on the Find page of the user's PCs (and, only if the
> user turns on sharing, on their other phones).
>
> Background location: left-behind alerts and Find. When the user's earbuds, watch or Bluetooth tag disconnect while
> Orbit is closed, Orbit records where, so the user can see where they last had it, and warns them if they walk
> away without it. This happens when the accessory disconnects, with the app in the background, so it needs "Allow
> all the time". The position is shown only on the user's own paired devices; there is no server.

In-app disclosure (`BACKGROUND_LOCATION`): "Orbit collects location data to enable left-behind alerts and Find
(where this phone and your accessories were last seen) even when the app is closed or not in use: when an accessory
disconnects, Orbit notes where, and warns you if you walk away without it."

**Video:** the disclosure, the foreground prompt, the separate "Allow all the time" step, then a left-behind alert
after an accessory disconnects.

## Foreground service types

| Service | Type | Permission | Declaration text (draft) |
|---|---|---|---|
| `service.OrbitService` | `specialUse` | `FOREGROUND_SERVICE_SPECIAL_USE` | Keeps one connection to the user's own PC (over Tailscale or the home network) while "Run in background" is on, so find-my-phone rings, and links, files and clipboard the user sends from their other devices, arrive while the app is closed; with the Calls module on, reports call state to the user's PCs. No other type fits a persistent connection to the user's own computer. The ongoing notification says what it does; the user can turn it off in Settings. |
| `medialink.MicLinkService` | `microphone` | `FOREGROUND_SERVICE_MICROPHONE`, `RECORD_AUDIO` | "Use as PC microphone": streams the phone's microphone to one paired PC while the user has started it; a notification with Stop shows the whole time. |
| `medialink.ListenLinkService` | `mediaPlayback` | `FOREGROUND_SERVICE_MEDIA_PLAYBACK` | "Play on this phone": plays a paired PC's audio on the phone (and its earphones) until the user stops it. |
| `medialink.SpeakersLinkService` | `mediaProjection` | `FOREGROUND_SERVICE_MEDIA_PROJECTION` | "Play on <PC> speakers": with Android's screen-capture consent, captures the audio this phone plays (AudioPlaybackCapture) and plays it on a paired PC. Only audio; the screen is not shared. |
| `medialink.CameraLinkService` | `camera` | `FOREGROUND_SERVICE_CAMERA`, `CAMERA` | Shows the phone's camera in a paired PC's dashboard, only after the user allows that PC's request on the phone; notification with Stop. |

**Video:** one per type: start the feature, show the notification, stop it.

The manifest's `PROPERTY_SPECIAL_USE_FGS_SUBTYPE` text for `OrbitService` still describes phone-to-phone control
(sound mode, Do Not Disturb, flashlight from another phone), which was removed. Update that text before
submitting (see "Open items").

## Notification access (NotificationListenerService)

No separate Play declaration form, but it falls under the User Data policy and needs the prominent disclosure.

> Shows this phone's notifications on the user's own PCs and lets the user dismiss them there; shows and controls
> what's playing in media apps; pauses media during calls. Only apps the user hasn't excluded are sent; ongoing,
> system and Tailscale notifications are skipped. Turned on by the user in Android's Notification access page after
> the in-app disclosure; off in Settings → Modules → Notifications.

In-app disclosure: "The notifications that appear on this phone (app name, title and text) and what's playing in
media apps."

## Full-screen intent (`USE_FULL_SCREEN_INTENT`)

Android 14+ grants it by default only to calling and alarm apps; Play asks for a declaration.

> Used for (1) a call ringing on the user's other phone, shown with Notification.CallStyle so it can be answered or
> declined; (2) find-my-phone ringing; (3) a full-screen confirmation when one of the user's PCs asks this phone to
> place a call or send an SMS. All are time-sensitive and started by the user from their own devices.

Maintainer: confirm Orbit qualifies; otherwise the app must fall back to heads-up notifications when the
permission is denied (check `NotificationManager.canUseFullScreenIntent()` handling).

## Other permissions worth a note

| Permission | Use | Note |
|---|---|---|
| `READ_CONTACTS` | Caller names on the PC, and "call mom" from the PC's search | Part of Calls & SMS; same disclosure |
| `READ_PHONE_STATE`, `CALL_PHONE`, `ANSWER_PHONE_CALLS` | Show, answer, decline, hang up and place calls from the user's PCs; a call placed from anywhere but that PC's own screen asks on the phone first | Same disclosure |
| `READ_CALENDAR` | Opt-in "Show my calendar on my PCs": the next 24 h of events | Asked only when that switch is turned on; declare in Data safety |
| `READ_MEDIA_IMAGES` | Opt-in "Send new screenshots to <PC>" and "Share photos with <PC>" (both off by default) | Data safety: photos (screenshots; with "Share photos with", the photos the user browses from their own paired PC) |
| `READ_MEDIA_VIDEO` (Android 13+) | Opt-in "Share photos with <PC>" (off by default): the user's own paired PC shows the phone's videos next to its photos, plays or saves one when the user asks there. Core to the feature (a gallery of the phone on the user's PC); the photo picker can't serve it, since the user browses from the PC, not the phone | Data safety: videos (sent only to the user's own paired PCs over their Tailscale network, never to a server) |
| `RECORD_AUDIO`, `CAMERA` | Microphone and camera links above | Data safety: audio, camera, not stored |
| `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` | Settings → "Unrestricted battery", so find-my-phone and sends arrive while the phone sleeps | Restricted by Play policy: confirm the use case is acceptable or open the system battery settings page instead of the direct request |
| `ACCESS_NOTIFICATION_POLICY` | Do Not Disturb set from the user's own PC (PC-only since phone-to-phone control was removed) and the focus timer | Normal permission; the user allows it in Android's Do Not Disturb access page |
| `REQUEST_COMPANION_RUN_IN_BACKGROUND`, `REQUEST_OBSERVE_COMPANION_DEVICE_PRESENCE` | Bluetooth tags picked in the system's Companion Device dialog (left-behind, last seen); Orbit never scans | |
| `BLUETOOTH_CONNECT` | Battery of connected earbuds, ringing a tag, a "within Bluetooth range" check for a paired PC | No data transport over Bluetooth |
| `RECEIVE_BOOT_COMPLETED`, `WAKE_LOCK`, `VIBRATE`, `POST_NOTIFICATIONS` | Restart the background connection; ring with the screen off (≤ 30 s); notifications | Normal |

## Data safety form (notes for the maintainer)

- Data types handled: SMS, call log, contacts, approximate and precise location, notification content (app
  activity / messages), audio, camera, photos and videos (screenshots, and "Share photos with <PC>"; both opt-in), calendar (opt-in), device identifiers needed
  for pairing.
- All of it is sent only to the user's own paired devices, end-to-end over Tailscale (WireGuard) or the home network
  (TLS 1.3, key pinned at pairing). There is no server, analytics, ads SDK or crash reporting service.
- Play counts data "collected" when it leaves the device, even to the user's own devices; decide with Google's
  current guidance whether a direct device-to-device transfer counts. Mark: encrypted in transit; not shared with
  third parties; user can request deletion (unpair / uninstall removes it).
- A privacy policy URL is required. It should say the above.

## Open items for the maintainer

1. Update the `OrbitService` specialUse subtype text and the `ACCESS_NOTIFICATION_POLICY` comment in
   `AndroidManifest.xml`: they still mention phone-to-phone control (sound mode, Do Not Disturb, flashlight,
   location requests from another phone), removed in "Android: no phone-to-phone control".
2. Reviewers need a way to test without a PC: a demo video for each declaration, or a review build of the
   desktop agent plus a test Tailscale account.
3. Privacy policy URL.
4. Decide `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` and `USE_FULL_SCREEN_INTENT` against current policy.
5. Photo and video permissions policy (`READ_MEDIA_IMAGES` / `READ_MEDIA_VIDEO`): Play allows them only for apps whose
   core use needs broad access, and asks for a declaration form. "Share photos with <PC>" (browse the phone's
   gallery from the user's own PC, PROTOCOL 45) is the argument; if Play refuses, the Play build can leave the
   feature (and `READ_MEDIA_VIDEO`) out and keep screenshots only, which the GitHub build still has.
