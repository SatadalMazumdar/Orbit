// SPDX-License-Identifier: GPL-3.0-or-later
// Media island + sync settings (docs/SYNC.md 1, 3, 4).
import { describe, expect, test } from 'vitest';
import { applyEvent, emptyLive } from '../src/lib/events';
import { FOREVER, dndLine, dndNote, dndOn, islandOf, mediaNote, ringChoice, ringPatch, snoozeText, snoozeUntil, syncDevices, syncOf } from '../src/lib/sync';

describe('config', () => {
  test('defaults for an agent that predates the island and sync', () => {
    expect(islandOf({})).toEqual({ media: true, thisPc: true, snoozeUntil: null, snoozedDevices: [], pos: null, hideAfter: 10, callHideAfter: 0, bar: true, reveal: true, popUp: true, shortcuts: true, opening: 'swell', side: 'center', width: 'normal', inShare: false, timerPill: true, layout: 'minimal', batteryRing: true, batteryRingAt: 'taskbar', floatShortcuts: true });
    expect(syncOf({})).toEqual({ media: false, dnd: false });
  });
  test('normalises what the agent sends', () => {
    const i = islandOf({ island: { media: false, thisPc: false, snoozeUntil: 'nope', snoozedDevices: ['a', 3 as any], pos: { monitor: '\\\\.\\DISPLAY2', x: 0.5, y: 0.02 } } });
    expect(i).toEqual({ media: false, thisPc: false, snoozeUntil: null, snoozedDevices: ['a'], pos: { monitor: '\\\\.\\DISPLAY2', x: 0.5, y: 0.02 }, hideAfter: 10, callHideAfter: 0, bar: true, reveal: true, popUp: true, shortcuts: true, opening: 'swell', side: 'center', width: 'normal', inShare: false, timerPill: true, layout: 'minimal', batteryRing: true, batteryRingAt: 'taskbar', floatShortcuts: true });
    expect(islandOf({ island: { pos: { x: '1' } as any } }).pos).toBeNull();
    expect(syncOf({ sync: { media: true, dnd: 'yes' as any } })).toEqual({ media: true, dnd: false });
  });
  test('island layout (SYNC 2a, 2e): minimal by default, unknown values fall back, switches default on', () => {
    for (const l of ['minimal', 'compact', 'classic'] as const) expect(islandOf({ island: { layout: l } }).layout).toBe(l);
    expect(islandOf({ island: { layout: 'tall' as any } }).layout).toBe('minimal');
    const off = islandOf({ island: { batteryRing: false, floatShortcuts: false } });
    expect([off.batteryRing, off.floatShortcuts]).toEqual([false, false]);
    expect(islandOf({ island: { batteryRing: 'no' as any } }).batteryRing).toBe(true);
  });
  test('battery ring place (SYNC 2e): the taskbar by default (4.9), island kept, off keeps the place', () => {
    expect(islandOf({ island: { batteryRingAt: 'island' } }).batteryRingAt).toBe('island');
    expect(islandOf({ island: { batteryRingAt: 'tray' as any } }).batteryRingAt).toBe('taskbar');
    expect(ringChoice(islandOf({}))).toBe('taskbar');
    expect(ringChoice(islandOf({ island: { batteryRingAt: 'island' } }))).toBe('island');
    expect(ringChoice(islandOf({ island: { batteryRing: false, batteryRingAt: 'island' } }))).toBe('off');
    expect(ringPatch('off')).toEqual({ batteryRing: false });
    expect(ringPatch('taskbar')).toEqual({ batteryRing: true, batteryRingAt: 'taskbar' });
    expect(ringPatch('island')).toEqual({ batteryRing: true, batteryRingAt: 'island' });
  });
  test('quiet island: valid values kept, invalid ones fall back to the defaults', () => {
    const q = (island: Record<string, unknown>) => {
      const { hideAfter, callHideAfter, bar, reveal, popUp } = islandOf({ island });
      return { hideAfter, callHideAfter, bar, reveal, popUp };
    };
    expect(q({ hideAfter: 0, callHideAfter: 10, bar: false, reveal: false, popUp: false })).toEqual({ hideAfter: 0, callHideAfter: 10, bar: false, reveal: false, popUp: false });
    expect(q({ hideAfter: 3, callHideAfter: 5 })).toMatchObject({ hideAfter: 3, callHideAfter: 5 });
    expect(q({ hideAfter: 60, callHideAfter: 60 })).toMatchObject({ hideAfter: 60, callHideAfter: 60 });
    for (const bad of [2, 61, -5, 7.5, '15', null, NaN]) expect(q({ hideAfter: bad }).hideAfter).toBe(10);
    for (const bad of [4, 61, -1, 10.5, '10', true]) expect(q({ callHideAfter: bad }).callHideAfter).toBe(0);
    expect(q({ bar: 'no', reveal: 0, popUp: null })).toMatchObject({ bar: true, reveal: true, popUp: true }); // only false turns them off
  });
  test('the Mac opening style: one of the four, anything else Swell', () => {
    for (const o of ['classic', 'swell', 'bouncy', 'snappy']) expect(islandOf({ island: { opening: o } as any }).opening).toBe(o);
    for (const bad of ['', 'glow', 'instant', 'Bouncy', 3, null]) expect(islandOf({ island: { opening: bad } as any }).opening).toBe('swell');
  });
  test('the Mac position on the top edge: centre, left or right, anything else centre', () => {
    for (const s of ['center', 'left', 'right']) expect(islandOf({ island: { side: s } as any }).side).toBe(s);
    for (const bad of ['', 'centre', 'top', 'Left', 1, null, undefined]) expect(islandOf({ island: { side: bad } as any }).side).toBe('center');
  });
  test('the config event merges island and sync (local patches and the stream)', () => {
    const s = emptyLive();
    applyEvent(s, 'config', { labs: {}, modules: {}, island: { media: true, thisPc: true, snoozeUntil: null, snoozedDevices: [], pos: null }, sync: { media: false, dnd: false } });
    applyEvent(s, 'config', { island: { snoozeUntil: '2026-11-04T09:00:00Z' } });
    applyEvent(s, 'config', { sync: { dnd: true } });
    expect(islandOf(s.config)).toMatchObject({ media: true, thisPc: true, snoozeUntil: '2026-11-04T09:00:00Z' });
    expect(syncOf(s.config)).toEqual({ media: false, dnd: true });
  });
});

describe('snooze', () => {
  const now = new Date(2026, 10, 4, 13, 30); // local time
  test('1 hour, until tomorrow 07:00, until turned back on', () => {
    expect(Date.parse(snoozeUntil('1h', now)) - now.getTime()).toBe(3600_000);
    const t = new Date(snoozeUntil('tomorrow', now));
    expect([t.getDate(), t.getHours(), t.getMinutes()]).toEqual([5, 7, 0]);
    expect(snoozeUntil('forever', now)).toBe(FOREVER);
  });
  test('texts', () => {
    expect(snoozeText(new Date(2026, 10, 4, 14, 30).toISOString(), now)).toBe('Snoozed until 14:30');
    expect(snoozeText(snoozeUntil('tomorrow', now), now)).toBe('Snoozed until tomorrow 07:00');
    expect(snoozeText(new Date(2026, 10, 7, 7, 0).toISOString(), now)).toMatch(/^Snoozed until Sat 7 Nov 07:00$/);
    expect(snoozeText(FOREVER, now)).toBe('Snoozed until you turn it back on');
    expect(snoozeText(new Date(2026, 10, 4, 13, 0).toISOString(), now)).toBe(''); // ran out
    expect(snoozeText(null, now)).toBe('');
    expect(snoozeText('garbage', now)).toBe('');
  });
});

describe('Do Not Disturb', () => {
  test('lines', () => {
    expect(dndLine({ id: 'p' })).toBe('');
    expect(dndLine({ id: 'p', dnd: true, dndSettable: true })).toBe('Do Not Disturb is on');
    expect(dndLine({ id: 'p', dnd: false })).toBe('Do Not Disturb is off');
    expect(dndLine({ id: 's', dnd: true, dndFollowing: 'Pixel' })).toMatch(/following Pixel/);
    expect(dndLine({ id: 'p', dnd: { on: true } as any })).toBe('');
    expect(dndOn({ id: 'p', dnd: true })).toBe(true);
    expect(dndOn({ id: 'p', dnd: 'x' as any })).toBe(false);
  });
  test('per-device notes say honestly what each device can do', () => {
    expect(dndNote({ id: 's', agent: true, dnd: false }, true, 'Desk')).toMatch(/^Windows can’t switch Do Not Disturb automatically on this PC/);
    expect(dndNote({ id: 'l', agent: true, dnd: false }, false, 'Laptop')).toMatch(/^Windows can’t switch it/);
    expect(dndNote({ id: 'p', source: 'report', dnd: false, dndSettable: true }, false, 'Pixel')).toBe('Switches automatically');
    expect(dndNote({ id: 'p', source: 'report', dnd: true }, false, 'Pixel')).toBe('Allow Do Not Disturb access in Orbit on Pixel to sync it');
    expect(dndNote({ id: 'p', source: 'report' }, false, 'Pixel')).toMatch(/newer Orbit/);
    expect(mediaNote({ id: 's' }, true)).toMatch(/Windows media/);
  });
  test('Macs (os "darwin") only follow Do Not Disturb and pause Music or Spotify', () => {
    const mac = { id: 'm', agent: true, os: 'darwin' };
    expect(dndNote({ ...mac, source: 'self' }, true, 'MacBook')).toBe('macOS doesn’t let Orbit read or switch Focus (Do Not Disturb) on this Mac — Orbit only silences its own notifications here');
    expect(dndNote({ ...mac, dnd: true, dndFollowing: 'Pixel' }, true, 'MacBook')).toMatch(/on this Mac/); // following, still not settable
    expect(dndNote(mac, false, 'MacBook')).toMatch(/^macOS doesn’t let Orbit switch Focus there/); // not "needs a newer Orbit"
    expect(dndNote({ id: 'p', source: 'report', os: 'darwin' }, false, 'iPad')).toMatch(/newer Orbit/); // not an agent
    expect(mediaNote(mac, true)).toBe('Pauses Music or Spotify on this Mac when another device starts playing');
    expect(mediaNote(mac, false)).toBe('Pauses its Music or Spotify');
    expect(mediaNote({ id: 'w', agent: true, os: 'windows' }, false)).toBe('Pauses its Windows media');
  });
  test('notes cover this PC, PCs and phones only', () => {
    const devs = [{ id: 's', source: 'self' }, { id: 'a', source: 'agent' }, { id: 'u', source: 'agent', note: 'not paired' },
      { id: 'p', source: 'report' }, { id: 'acc:bt:1', source: 'accessory' }, { id: 't', source: 'tailscale' }, { id: 'h', source: 'report', hidden: true }];
    expect(syncDevices(devs, 's').map((d) => d.id)).toEqual(['s', 'a', 'p']);
  });
});
