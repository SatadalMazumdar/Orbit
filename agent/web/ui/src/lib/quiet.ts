// SPDX-License-Identifier: GPL-3.0-or-later
// Quiet hours and pause (components/QuietRows.svelte): the pure parts. One Quiet value says when a kind of
// notification is not shown: AI agents (docs/NOTES.md 6) and phone notification pop-ups (PROTOCOL 33). The agent
// decides what is quiet; this only reads and builds the value.
import type { Quiet } from './types';

export const QUIET_FROM = '22:00', QUIET_TO = '07:00';
export const MAX_PAUSE_MS = 7 * 24 * 3600 * 1000; // the agent refuses a longer pause

// validTime: "HH:MM", 24-hour, as <input type="time"> gives it.
export const validTime = (s: unknown): s is string => typeof s === 'string' && /^([01]\d|2[0-3]):[0-5]\d$/.test(s);

// normQuiet: a Quiet as the agent sends it (or nothing) → one with both times, and a pause only when it is a date.
export function normQuiet(v: unknown): Required<Omit<Quiet, 'until'>> & { until?: string } {
  const q = (v && typeof v === 'object' ? v : {}) as Record<string, unknown>;
  const out = { hours: q.hours === true, from: validTime(q.from) ? q.from : QUIET_FROM, to: validTime(q.to) ? q.to : QUIET_TO };
  return typeof q.until === 'string' && !isNaN(Date.parse(q.until)) ? { ...out, until: q.until } : out;
}

// hoursError: what is wrong with the two times ('' = fine).
export function hoursError(from: string, to: string): string {
  if (!validTime(from) || !validTime(to)) return 'Pick both times';
  return from === to ? 'From and to must differ' : '';
}

// paused: the pause is still running.
export const paused = (q: Quiet, now: number) => !!q.until && Date.parse(q.until) > now;

// pauseHour: an hour from now.
export const pauseHour = (now: number) => new Date(now + 3600 * 1000).toISOString();

// pauseMorning: the next 08:00 on this computer's clock (later today before 08:00, else tomorrow).
export function pauseMorning(now: number): string {
  const d = new Date(now);
  d.setHours(8, 0, 0, 0);
  if (d.getTime() <= now) d.setDate(d.getDate() + 1);
  return d.toISOString();
}
// morningLabel: the button for pauseMorning says which day it means.
export const morningLabel = (now: number) => (sameDay(Date.parse(pauseMorning(now)), now) ? 'Until 8:00' : 'Until tomorrow 8:00');

const sameDay = (a: number, b: number) => new Date(a).toDateString() === new Date(b).toDateString();
const hhmm = (t: number) => { const d = new Date(t); return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`; };

// untilLabel: when a pause ends, in local time: "14:30" today, "Sun 15 Nov, 08:00" on another day.
export function untilLabel(until: string | undefined, now: number): string {
  const t = until ? Date.parse(until) : NaN;
  if (isNaN(t)) return '';
  if (sameDay(t, now)) return hhmm(t);
  const d = new Date(t), part = (o: Intl.DateTimeFormatOptions) => d.toLocaleDateString('en', o); // day before month, whatever the locale's order
  return `${part({ weekday: 'short' })} ${d.getDate()} ${part({ month: 'short' })}, ${hhmm(t)}`;
}

// quietPut: the value to save. A pause that is over is left out, so saving the hours never brings it back.
export function quietPut(q: Quiet, now: number): Quiet {
  const n = normQuiet(q);
  return paused(n, now) ? n : { hours: n.hours, from: n.from, to: n.to };
}

// ---- muted agents (Settings → Notes → For AI agents) ----

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();
export const isMuted = (muted: string[], name: string) => muted.some((m) => same(m, name));

// muteList: the names the settings list: the agents that wrote (newest first), then muted ones that never did, so
// they can be unmuted. Each name once, whatever its case.
export function muteList(known: string[], muted: string[]): string[] {
  const out: string[] = [];
  for (const n of [...known, ...muted]) if (n.trim() && !out.some((o) => same(o, n))) out.push(n);
  return out;
}

// toggleMute: muted with name added or taken out.
export const toggleMute = (muted: string[], name: string) => (isMuted(muted, name) ? muted.filter((m) => !same(m, name)) : [...muted, name]);
