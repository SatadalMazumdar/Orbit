// SPDX-License-Identifier: GPL-3.0-or-later
// Orbit ring math.
import { expect, test } from 'vitest';
import { arcEnd, dash, orbitPos, ringEvent, ringOf } from '../src/lib/ring';

test('ringOf: battery arc colored by level, lit while online', () => {
  expect(ringOf({ online: true, battery: { level: 64, charging: true } })).toMatchObject({ fill: 0.64, tone: 'live', charging: true, thin: false, online: true });
  expect(ringOf({ online: true, battery: { level: 25 } }).tone).toBe('warn');
  expect(ringOf({ online: true, battery: { level: 30 } }).tone).toBe('warn');
  expect(ringOf({ online: true, battery: { level: 14 } }).tone).toBe('bad');
  expect(ringOf({ online: true, battery: { level: 80 } }).tone).toBe('live');
  expect(ringOf({ online: false, battery: { level: 80, charging: true } })).toMatchObject({ tone: 'off', charging: false, online: false });
  expect(ringOf({ online: true })).toMatchObject({ fill: 1, thin: true, tone: 'live', level: null }); // AC: a full thin ring
  expect(ringOf({ online: true, connected: false, parentId: 'p', battery: { level: 50 } }).online).toBe(false);
  expect(ringOf({ online: true, battery: { level: 64, charging: true } }).label).toBe('online, battery 64% charging');
});

test('dash: pathLength 100 arcs, a sliver for tiny levels', () => {
  expect(dash(0.64)).toBe('64 36.001');
  expect(dash(0)).toBe('0 100.001');
  expect(dash(0.005)).toBe('1.5 98.501');
  expect(dash(2)).toBe('100 0.001');
  expect(dash(NaN)).toBe('0 100.001');
});

test('orbitPos / arcEnd start at 12 o\'clock and go clockwise', () => {
  expect(orbitPos(0, 4000, 40)).toEqual({ x: 50, y: 10 });
  expect(orbitPos(1000, 4000, 40)).toEqual({ x: 90, y: 50 });
  expect(orbitPos(5000, 4000, 40)).toEqual({ x: 90, y: 50 });
  expect(arcEnd(0.5, 40)).toEqual({ x: 50, y: 90 });
});

test('ringEvent: ignite on wake, drain on shut down, nothing on first render', () => {
  expect(ringEvent(undefined, true)).toBe('');
  expect(ringEvent(false, true)).toBe('ignite');
  expect(ringEvent(true, false)).toBe('drain');
  expect(ringEvent(true, true)).toBe('');
});
