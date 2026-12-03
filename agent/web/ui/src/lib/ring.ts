// SPDX-License-Identifier: GPL-3.0-or-later
// Orbit ring math (docs/REDESIGN.md 4.1): what the ring around a device glyph shows. Pure; drawn by OrbitRing.svelte.
import { batteryState } from './core';
import type { Device } from './types';

export const LOW_WARN = 30; // design/tokens.json ring.lowWarn
export const LOW_BAD = 15; // ring.lowBad

export type RingTone = 'live' | 'warn' | 'bad' | 'off';
export interface RingModel {
  fill: number; // 0..1 arc length (battery level; 1 for AC devices)
  tone: RingTone;
  thin: boolean; // AC device: a full thin ring instead of a battery arc
  charging: boolean; // the orbiting dot
  online: boolean;
  level: number | null;
  label: string; // for screen readers
}

// ringOf: battery arc colored by level, lit while online (accent "live"), dimmed offline. Accessories count as
// online only while connected.
export function ringOf(d: Pick<Device, 'battery' | 'online' | 'connected' | 'parentId' | 'source'>): RingModel {
  const online = d.online === true && d.connected !== false;
  const st = batteryState(d.battery);
  if (!st) return { fill: 1, tone: online ? 'live' : 'off', thin: true, charging: false, online, level: null, label: online ? 'online' : 'offline' };
  const charging = online && st.s === 'charging';
  const tone: RingTone = !online ? 'off' : charging || st.s === 'full' || st.s === 'plugged' ? 'live'
    : st.lv < LOW_BAD ? 'bad' : st.lv <= LOW_WARN ? 'warn' : 'live';
  const word = charging ? 'charging' : st.s === 'full' ? 'full' : tone === 'bad' ? 'very low' : tone === 'warn' ? 'low' : '';
  return {
    fill: Math.max(0, Math.min(1, st.lv / 100)), tone, thin: false, charging, online, level: st.lv,
    label: `${online ? 'online' : 'offline'}, battery ${st.lv}%${word ? ` ${word}` : ''}${online ? '' : ' (last known)'}`,
  };
}

// dash: stroke-dasharray for an arc of fraction f on a circle with pathLength 100. A non-empty battery always shows
// at least a sliver so 1% doesn't look like "no battery".
export function dash(f: number): string {
  const v = !Number.isFinite(f) || f <= 0 ? 0 : Math.max(1.5, Math.min(100, f * 100));
  return `${+v.toFixed(2)} ${+(100 - v + 0.001).toFixed(3)}`;
}

// orbitPos: where the charging dot sits at time t (ms) for a ring of radius r around (c, c); period in ms. Used
// for the static (reduced motion) dot at the arc's end and by tests; the live dot spins with CSS.
export function orbitPos(t: number, period: number, r: number, c = 50): { x: number; y: number } {
  const a = ((t % period) / period) * Math.PI * 2 - Math.PI / 2;
  return { x: +(c + r * Math.cos(a)).toFixed(3), y: +(c + r * Math.sin(a)).toFixed(3) };
}

// arcEnd: the point at the end of an arc of fraction f (starting at 12 o'clock, clockwise).
export const arcEnd = (f: number, r: number, c = 50) => orbitPos(Math.max(0, Math.min(1, f)) * 1000, 1000, r, c);

// ringEvent: which one-shot animation a state change plays: ignite when a device comes online (wake), drain when
// it goes offline (shut down), '' otherwise. The first render never animates.
export function ringEvent(prev: boolean | undefined, next: boolean): 'ignite' | 'drain' | '' {
  if (prev === undefined || prev === next) return '';
  return next ? 'ignite' : 'drain';
}
