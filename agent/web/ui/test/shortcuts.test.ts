// SPDX-License-Identifier: GPL-3.0-or-later
// Device shortcuts on Home: id encoding and parsing, normalisation, labels, gone devices, suggestions.
import { describe, expect, test } from 'vitest';
import { HOLD_PIN, describePin, pinActs, pinOptions, pinSuggestions } from '../src/lib/devices';
import { MAX_SHORTCUTS, actShortcut, appShortcut, decApp, encApp, normShortcuts, parseShortcut, screenShortcut } from '../src/lib/prefs';
import { rememberedWindow, winList } from '../src/screen/stream';
import type { Device } from '../src/lib/types';

const SELF = 'self';
const PC_ACTS = ['shutdown', 'restart', 'sleep', 'lock', 'screen_off', 'play_pause', 'volume_set', 'ring', 'screen', 'wake', 'keep_awake_on', 'logoff', 'custom:backup'];
const desk: Device = { id: SELF, name: 'Desk', kind: 'pc', source: 'self', agent: true, online: true, actions: PC_ACTS.filter((a) => a !== 'wake') };
const z: Device = { id: 'z1', name: 'Z', kind: 'pc', source: 'agent', agent: true, online: true, actions: PC_ACTS, customActions: [{ id: 'backup', label: 'Back up' }] };
const lap: Device = { id: 'lap', name: 'Laptop', kind: 'laptop', source: 'agent', agent: true, online: false, actions: PC_ACTS };
const phone: Device = { id: 'px', name: 'Pixel', kind: 'phone', source: 'report', online: true, actions: ['ring', 'ring_stop', 'sms', 'call'] };
const buds: Device = { id: 'acc:bt:AA:BB', name: 'Buds', kind: 'earbuds', source: 'accessory', parentId: 'px', online: true, connected: true, actions: ['ring'] };
const tag: Device = { id: 'acc:fh:1', name: 'Keys', kind: 'tag', source: 'accessory', parentId: 'px', caps: ['findhub'], actions: [] };
const gone: Device = { id: 'old', name: 'Old', kind: 'pc', agent: true, online: false, note: 'not paired', actions: ['lock'] };
const ALL = [desk, z, lap, phone, buds, tag, gone];
const ON = { screen: true, loaded: true };

describe('ids', () => {
  test('app names round-trip through base64url, any script, no padding or unsafe characters', () => {
    for (const n of ['T3 Code', 'Google Chrome', 'é', 'Блокнот', '微信', '🎵 Music', 'a/b+c=d', 'x'.repeat(100)]) {
      const e = encApp(n);
      expect(e).toMatch(/^[A-Za-z0-9_-]+$/);
      expect(decApp(e)).toBe(n);
    }
    expect(decApp('')).toBeNull();
    expect(decApp('a')).toBeNull(); // impossible length
    expect(decApp('ab=c')).toBeNull();
    expect(decApp('_w')).toBeNull(); // invalid UTF-8
    expect(encApp('T3')).toBe('VDM');
    expect(decApp('VDN')).toBeNull(); // non-canonical spelling of the same bytes
    expect(parseShortcut(`app:z1:${encApp('T3\u0000')}`)).toBeNull(); // control characters
  });

  test('build and parse act / screen / app; device ids and custom actions keep their colons', () => {
    expect(actShortcut('lap', 'lock')).toBe('act:lap:lock');
    expect(parseShortcut(actShortcut('acc:bt:AA:BB', 'ring'))).toEqual({ t: 'act', dev: 'acc:bt:AA:BB', act: 'ring' });
    expect(parseShortcut(actShortcut('z1', 'custom:backup'))).toEqual({ t: 'act', dev: 'z1', act: 'custom:backup' });
    expect(screenShortcut('z1')).toBe('screen:z1');
    expect(parseShortcut('screen:z1')).toEqual({ t: 'screen', dev: 'z1' });
    expect(parseShortcut(appShortcut('z1', '  T3 Code '))).toEqual({ t: 'app', dev: 'z1', app: 'T3 Code' });
    expect(parseShortcut('find')).toEqual({ t: 'builtin', id: 'find' });
    expect(parseShortcut('scene:s1')).toEqual({ t: 'scene', id: 's1' });
  });

  test('malformed or unknown ids are rejected', () => {
    for (const bad of ['act:z1:volume_set', 'act:z1:send_file', 'act:z1:screen', 'act:z1', 'act::lock', 'act:z1:lock:x', 'act:a:b:lock', 'screen:', 'screen:a:b',
      'act:%E0%A4%A:lock', 'act:a%3ab:lock', 'app:z1:', 'app:z1:!!', `app:z1:${encApp(' x')}`, `app:z1:${encApp('x'.repeat(101))}`, 'act:z1:custom:', 'act:z1:constructor',
      'app', 'saver', '', `screen:${'x'.repeat(500)}`, null, 3, {}]) expect(parseShortcut(bad)).toBeNull();
  });

  test('normShortcuts keeps device ids, drops duplicates and junk, caps at MAX_SHORTCUTS', () => {
    const app = appShortcut('z1', 'T3 Code');
    expect(normShortcuts(['find', 'screen:z1', app, 'act:lap:lock', 'screen:z1', 'act:lap:nope', app])).toEqual(['find', 'screen:z1', app, 'act:lap:lock']);
    expect(MAX_SHORTCUTS).toBe(12);
    expect(normShortcuts(Array.from({ length: 15 }, (_, i) => actShortcut(`d${i}`, 'lock')))).toHaveLength(12);
  });
});

describe('pinnable actions', () => {
  test('per device, online or not; this PC has no ring / clipboard; custom actions too', () => {
    expect(pinActs(z, SELF)).toEqual(['wake', 'lock', 'sleep', 'screen_off', 'shutdown', 'restart', 'logoff', 'play_pause', 'previous', 'next', 'keep_awake', 'ring', 'send_clip', 'custom:backup']);
    expect(pinActs(lap, SELF)).toContain('wake'); // offline: still pinnable
    expect(pinActs(desk, SELF)).not.toContain('ring');
    expect(pinActs(desk, SELF)).not.toContain('send_clip');
    expect(pinActs(phone, SELF)).toEqual(['ring', 'send_clip']);
    expect(pinActs(buds, SELF)).toEqual(['ring']);
    expect(pinActs(tag, SELF)).toEqual(['find']);
    expect(pinActs(gone, SELF)).toEqual([]);
  });
  test('options add "Open screen" for PCs that share it', () => {
    expect(pinOptions(z, SELF).at(-1)).toEqual({ id: 'screen:z1', label: 'Open screen', icon: 'monitor' });
    expect(pinOptions(desk, SELF).some((o) => o.id.startsWith('screen:'))).toBe(false);
    expect(pinOptions(z, SELF).find((o) => o.id === 'act:z1:custom%3Abackup')?.label).toBe('Back up');
  });
});

describe('describePin', () => {
  const view = (id: string, devs = ALL, o = ON) => describePin(parseShortcut(id) as any, devs, SELF, o);
  test('labels: action · device, Screen · device, app on device', () => {
    expect(view('act:lap:lock')).toMatchObject({ label: 'Lock · Laptop', short: 'Lock', sub: 'Laptop · offline', icon: 'lock', hold: false, offline: true, disabled: '' });
    expect(view('screen:z1')).toMatchObject({ label: 'Screen · Z', short: 'Screen', sub: 'Z', icon: 'monitor', offline: false, disabled: '' });
    expect(view(appShortcut('z1', 'T3 Code'))).toMatchObject({ label: 'T3 Code on Z', short: 'T3 Code', icon: 'app_window', disabled: '' });
    expect(view('act:z1:keep_awake').short).toBe('Keep awake');
    expect(view('act:z1:keep_awake', [{ ...z, keepAwake: true }]).short).toBe('Allow sleep');
    expect(describePin({ t: 'act', dev: 'px', act: 'ring' }, ALL, SELF, { ...ON, ringing: { px: 1 } })).toMatchObject({ short: 'Stop ringing', icon: 'stop' });
    expect(view('act:acc%3Afh%3A1:find')).toMatchObject({ label: 'Find · Keys', icon: 'radar' });
  });
  test('destructive actions hold; lock and wake are one tap', () => {
    for (const a of ['shutdown', 'restart', 'sleep', 'logoff']) expect(view(`act:z1:${a}`).hold).toBe(true);
    for (const a of ['lock', 'wake', 'ring']) expect(view(`act:z1:${a}`).hold).toBe(false);
    expect(HOLD_PIN.has('hibernate')).toBe(true);
  });
  test('gone, unpaired, no longer capable, screen off: disabled with a hint, never a throw', () => {
    const g = view('act:nope:lock');
    expect(g).toMatchObject({ label: 'Lock · removed device', sub: 'Device removed', dev: undefined, offline: false });
    expect(g.disabled).toMatch(/gone/);
    expect(view('act:nope:lock', ALL, { screen: true, loaded: false })).toMatchObject({ sub: 'Loading…' });
    expect(view('act:old:lock').disabled).toMatch(/isn’t paired/);
    expect(view('act:old:lock').sub).toBe('Old · not paired');
    expect(view('act:px:lock').disabled).toMatch(/can’t do/);
    expect(view('screen:self').disabled).toMatch(/can’t share/);
    expect(view('screen:z1', ALL, { screen: false, loaded: true }).disabled).toMatch(/Screen sharing/);
    expect(view(appShortcut('gone', 'Mail'))).toMatchObject({ label: 'Mail on removed device' });
    expect(view('act:self:lock').offline).toBe(false); // this PC is never "offline"
  });
});

describe('suggestions', () => {
  test('screens first, then find phone, lock all, wake, clipboard; pinned ones left out', () => {
    const s = pinSuggestions(ALL, SELF, [], true);
    expect(s.map((x) => x.id)).toEqual(['screen:z1', 'screen:lap', 'find', 'lockall', 'act:lap:wake']);
    expect(s[0].label).toBe('Open Z’s screen');
    expect(pinSuggestions(ALL, SELF, ['screen:z1', 'find'], true).map((x) => x.id)).toEqual(['screen:lap', 'lockall', 'act:lap:wake', 'clip']);
    expect(pinSuggestions(ALL, SELF, [], false).some((x) => x.id.startsWith('screen:'))).toBe(false);
    expect(pinSuggestions([desk], SELF, [], true).map((x) => x.id)).toEqual(['lockall']);
    expect(pinSuggestions([], SELF, [], true)).toEqual([]);
    expect(pinSuggestions([{ ...z, hidden: true }, gone], SELF, [], true)).toEqual([]);
  });
});

test('viewer re-pick: a typed app name matches any case, then part of the name', () => {
  const list = winList({ windows: [{ id: '1a', title: 'Inbox', app: 'Mail' }, { id: '2b', title: 'x — Google Chrome', app: 'Google Chrome' }, { id: '3c', title: 'orbit', app: 'T3 Code' }] });
  expect(rememberedWindow(list, { app: 't3 code' })?.id).toBe('3c');
  expect(rememberedWindow(list, { app: 'chrome' })?.id).toBe('2b');
  expect(rememberedWindow(list, { app: 'Slack' })).toBeNull();
  expect(rememberedWindow(list, { app: '  ' })).toBeNull();
});
