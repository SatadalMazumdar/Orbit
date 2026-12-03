// SPDX-License-Identifier: GPL-3.0-or-later
// Media island + cross-device sync settings (docs/SYNC.md 1, 3, 4): normalising the config the agent sends,
// snooze times and texts, and the per-device notes Settings shows. Pure functions — tested in test/sync.test.ts.
import type { Config, Device, Island, IslandLayout, IslandWidth, Opening, RingPlace, Side, SyncFlags } from './types';

const isObj = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);

// FOREVER is "until I turn it back on" (config.IslandForever on the agent).
export const FOREVER = '9999-01-01T00:00:00Z';

// islandOf: the island settings with defaults (island on, this PC included, quiet island 2a: tuck away after 10 s,
// calls stay open, bar + edge reveal + pop-up on) for an agent that predates them.
export function islandOf(cfg: Config): Island {
  const i = isObj(cfg.island) ? cfg.island : {};
  const pos = isObj(i.pos) && typeof i.pos.x === 'number' && typeof i.pos.y === 'number'
    ? { monitor: String(i.pos.monitor || ''), x: i.pos.x, y: i.pos.y } : null;
  return {
    media: i.media !== false,
    thisPc: i.thisPc !== false,
    snoozeUntil: typeof i.snoozeUntil === 'string' && !Number.isNaN(Date.parse(i.snoozeUntil)) ? i.snoozeUntil : null,
    snoozedDevices: Array.isArray(i.snoozedDevices) ? i.snoozedDevices.filter((d: unknown) => typeof d === 'string') : [],
    pos,
    hideAfter: secs(i.hideAfter, 3, 10),
    callHideAfter: secs(i.callHideAfter, 5, 0),
    bar: i.bar !== false,
    reveal: i.reveal !== false,
    popUp: i.popUp !== false,
    shortcuts: i.shortcuts !== false,
    opening: openingOf(i.opening),
    side: sideOf(i.side),
    width: widthOf(i.width),
    inShare: i.inShare === true,
    timerPill: i.timerPill !== false,
    layout: layoutOf(i.layout),
    batteryRing: i.batteryRing !== false,
    batteryRingAt: i.batteryRingAt === 'island' ? 'island' : 'taskbar', // the taskbar by default (4.9)
    floatShortcuts: i.floatShortcuts !== false,
  };
}

// OPENINGS are the Mac Island's opening styles (island.opening, config.Openings on the agent); Swell is the default.
export const OPENINGS: readonly Opening[] = ['classic', 'swell', 'bouncy', 'snappy'];
const openingOf = (v: unknown): Opening => (OPENINGS.includes(v as Opening) ? (v as Opening) : 'swell');

// SIDES are where on the top edge the Mac Island can sit (island.side, config.Sides on the agent); the centre is the
// default (the notch, where there is one).
export const SIDES: readonly Side[] = ['center', 'left', 'right'];
export const SIDE_TITLES: Record<Side, string> = { center: 'Centre', left: 'Left', right: 'Right' };
const sideOf = (v: unknown): Side => (SIDES.includes(v as Side) ? (v as Side) : 'center');

// WIDTHS are how wide the open island can be (island.width, config.Widths on the agent); Normal is the default.
export const WIDTHS: readonly IslandWidth[] = ['normal', 'wide', 'wider'];
const widthOf = (v: unknown): IslandWidth => (WIDTHS.includes(v as IslandWidth) ? (v as IslandWidth) : 'normal');

// LAYOUTS are how the Windows island can look (island.layout, config.Layouts on the agent); Minimal is the default.
export const LAYOUTS: readonly IslandLayout[] = ['minimal', 'compact', 'classic'];
export const LAYOUT_NOTES: Record<IslandLayout, string> = {
  minimal: 'A slim, wide bar with your batteries; shortcuts float beside the open island.',
  compact: 'Only a small battery ring until you open it.',
  classic: 'The thin bar and the taller card from before, shortcuts inside it.',
};
// The battery ring's three choices (SYNC 2e): island.batteryRing turns it off, island.batteryRingAt says where it
// shows while on — so "Off" keeps the place, and an older dashboard's on/off switch brings it back there.
export type RingChoice = RingPlace | 'off';
export const RING_CHOICES: readonly (readonly [RingChoice, string])[] = [['taskbar', 'In the taskbar'], ['island', 'On the island'], ['off', 'Off']];
export const ringChoice = (i: Pick<Island, 'batteryRing' | 'batteryRingAt'>): RingChoice => (i.batteryRing ? i.batteryRingAt : 'off');
export const ringPatch = (c: RingChoice): Partial<Island> => (c === 'off' ? { batteryRing: false } : { batteryRing: true, batteryRingAt: c });
export const RING_SAID: Record<RingChoice, string> = { island: 'Battery ring on the island', taskbar: 'Battery ring in the taskbar', off: 'Battery ring off' };

const layoutOf = (v: unknown): IslandLayout => (LAYOUTS.includes(v as IslandLayout) ? (v as IslandLayout) : 'minimal');

// secs: an island timeout — 0 or min..60 s, anything else the default.
const secs = (v: unknown, min: number, def: number) =>
  typeof v === 'number' && (v === 0 || (Number.isInteger(v) && v >= min && v <= 60)) ? v : def;

// syncOf: both sync switches, off unless the agent says on.
export function syncOf(cfg: Config): SyncFlags {
  const s = isObj(cfg.sync) ? cfg.sync : {};
  return { media: s.media === true, dnd: s.dnd === true };
}

export type SnoozeKind = '1h' | 'tomorrow' | 'forever';

// snoozeUntil: the end of a snooze started at now — 1 h, tomorrow 07:00 local time, or until turned back on.
export function snoozeUntil(kind: SnoozeKind, now = new Date()): string {
  if (kind === 'forever') return FOREVER;
  if (kind === '1h') return new Date(now.getTime() + 3600_000).toISOString();
  const t = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 7, 0, 0, 0);
  return t.toISOString();
}

const hm = (d: Date) => `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
const sameDay = (a: Date, b: Date) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();

// snoozeText: "Snoozed until 14:30" / "until tomorrow 07:00" / "until Fri 07:00" / "until you turn it back on";
// '' when not snoozed (no snooze, or it has run out).
export function snoozeText(until: string | null | undefined, now = new Date()): string {
  const t = until ? Date.parse(until) : NaN;
  if (Number.isNaN(t) || t <= now.getTime()) return '';
  const d = new Date(t);
  if (d.getUTCFullYear() >= 9000) return 'Snoozed until you turn it back on';
  if (sameDay(d, now)) return `Snoozed until ${hm(d)}`;
  const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  if (sameDay(d, tomorrow)) return `Snoozed until tomorrow ${hm(d)}`;
  const day = d.toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' });
  return `Snoozed until ${day} ${hm(d)}`;
}

// dndOn: the device reports Do Not Disturb on.
export const dndOn = (d: Device) => d.dnd === true;

// dndLine: what a device view shows about Do Not Disturb ('' = nothing known).
export function dndLine(d: Device): string {
  if (typeof d.dnd !== 'boolean') return '';
  if (d.dnd && typeof d.dndFollowing === 'string' && d.dndFollowing) return `Do Not Disturb · following ${d.dndFollowing} (Orbit stays quiet here)`;
  return d.dnd ? 'Do Not Disturb is on' : 'Do Not Disturb is off';
}

// dndNote: per-device capability note under the "Sync Do Not Disturb" switch.
// A Mac (os "darwin") can't read or switch Focus, so it only follows: Orbit silences its own notifications there.
export function dndNote(d: Device, self: boolean, name: string): string {
  const pc = !!d.agent || self;
  if (pc && d.os === 'darwin') return self
    ? 'macOS doesn’t let Orbit read or switch Focus (Do Not Disturb) on this Mac — Orbit only silences its own notifications here'
    : 'macOS doesn’t let Orbit switch Focus there — Orbit only silences its own notifications';
  if (typeof d.dnd !== 'boolean') return pc ? `${name} needs a newer Orbit` : `${name} needs a newer Orbit, or it’s offline`;
  if (d.dndSettable === true) return 'Switches automatically';
  if (pc) return self
    ? 'Windows can’t switch Do Not Disturb automatically on this PC — Orbit only silences its own notifications here, and still tells your other devices when you switch it'
    : 'Windows can’t switch it automatically there — Orbit only silences its own notifications';
  return `Allow Do Not Disturb access in Orbit on ${name} to sync it`;
}

// mediaNote: per-device note under the "Sync media" switch.
export function mediaNote(d: Device, self: boolean): string {
  if (d.os === 'darwin' && (self || d.agent)) return self ? 'Pauses Music or Spotify on this Mac when another device starts playing' : 'Pauses its Music or Spotify';
  if (self) return 'Pauses Windows media when another device starts playing';
  if (d.agent) return 'Pauses its Windows media';
  return 'Pauses its media — needs Orbit for Android with media sync';
}

// syncDevices: the devices the notes are about — this PC, paired PCs and phones (no accessories, no plain
// Tailscale or manual entries).
export function syncDevices(devs: Device[], selfId: string): Device[] {
  return devs.filter((d) => d && (d.id === selfId || d.source === 'self' || d.source === 'agent' || d.source === 'report') && !d.hidden && d.note !== 'not paired');
}
