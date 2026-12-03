# Orbit

Orbit lets you see and control your own PCs and phones from each other. This glossary covers the words used for its parts.

## The Island

**Island**:
The media island: a native pill near the top of the screen that shows what is playing on any of your devices, with its controls.
_Avoid_: Widget, popup

**Call island**:
A second pill, like the Island, that shows a phone call and takes priority over the Island.

**Tucked away**:
The Island's resting state while the card is closed: the notch on a display that has one, else the invisible pill.

**Notch**:
The black camera housing at the top centre of most Mac laptop displays. On a display with one, the tucked-away Island is the notch itself, and the card grows out of it in solid black.
_Avoid_: Notch style (on a display without one, say invisible pill)

**Invisible pill**:
The tucked-away Island on a display without a notch: nothing is drawn, and pointing at a notch-sized area at the top centre opens it into the same black card as the notch. Every display has either a notch or an invisible pill; the card opens on the one you point at.
_Avoid_: Hidden bar, ghost

**Bar**:
The old tucked-away Island, a thin visible strip under the menu bar. Replaced by the notch and the invisible pill.
_Avoid_: Handle, tab

**Card**:
The Island fully open: art, title, controls, progress bar and shortcuts.
_Avoid_: Expanded view, panel

**Peek**:
The card showing on its own, without being pointed at, when a track changes, then tucking away after a few seconds. It appears on the display the pointer is on.
_Avoid_: Pop-up, toast

**Wings**:
The notch widened sideways at its own height, with something on either side of it: the compact pill, a folded call or a waiting card.
_Avoid_: Ears, side indicators

**Compact pill**:
The small Island shown while something plays when the card is set to never hide: wings with the album art and a playing indicator.

**Progress bar**:
The line on the card showing how far into the track playback is.
_Avoid_: Music bar, seek bar, scrubber

**Opening**:
The Island changing from tucked away to the card, after the mouse rests on the notch, the invisible pill or the bar.
_Avoid_: Reveal, expand

**Pending press**:
A press of ⏮, ⏯ or ⏭ that the Island already shows but the device hasn't confirmed yet.
_Avoid_: Optimistic state, in-flight command, busy

## Devices

**PC**:
A computer running the Orbit agent, Windows or macOS.
_Avoid_: Agent host, desktop, computer (when the agent is meant)

**Phone**:
A handheld device running the Orbit phone app, Android or iPhone; the two differ only in their caps.
_Avoid_: Mobile, client, iOS device (as a separate kind)

**Accessory**:
A Bluetooth device paired with a phone or a PC, listed under the device it is connected to.
_Avoid_: Peripheral, gadget

**Caps**:
The list of things a device can do, which decides which actions others offer for it.
_Avoid_: Features, capabilities flags

## AI agents

**Orbit MCP**:
Orbit's own MCP server (`Orbit mcp`), which AI agents on the PC start. The user allows it once and can revoke it in Settings → Notes → For AI agents. It is the only program that uses Orbit's agent API.
_Avoid_: Extension, plugin, AI agents (MCP)

**Forge**:
A separate developer app of the same user. When it is installed, agents ask their questions through Forge's `ask`; Orbit keeps notifications, reports, notes and calls.
_Avoid_: Forge extension

**Priority call**:
An agent's call that rings the phones through Silent and Do Not Disturb. Every agent call is one unless the user switches "Calls break through" off.
_Avoid_: Emergency call, alarm (alarm mode is the separate re-ring setting)
