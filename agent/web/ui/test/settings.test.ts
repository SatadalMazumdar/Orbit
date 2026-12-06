// SPDX-License-Identifier: GPL-3.0-or-later
// Settings categories, deep links and search (lib/settings.ts).
import { describe, expect, test } from 'vitest';
import { CATS, GROUPS, catOf, searchSettings, settingsItems, trustedWith } from '../src/lib/settings';

const win = settingsItems({ mac: false, Here: 'This PC', login: 'Start with Windows', hello: 'Windows Hello' });
const mac = settingsItems({ mac: true, Here: 'This Mac', login: 'Open at Login', hello: 'Touch ID' });
const found = (q: string, items = win) => searchSettings(q, items).map((h) => [h.cat.id, h.items.map((i) => i.label)]);

describe('categories', () => {
  test('every category sits in a known group, every item in a known category', () => {
    const groups = new Set(GROUPS.map((g) => g.id)), cats = new Set(CATS.map((c) => c.id));
    expect(CATS.every((c) => groups.has(c.group))).toBe(true);
    expect(win.every((i) => cats.has(i.cat))).toBe(true);
    expect(cats.size).toBe(CATS.length);
  });
});

describe('deep links', () => {
  test('the links other screens use still open the right category', () => {
    // QuickSteps, Home, the palette, the island menu ("settings:island"), the launcher ("settings:pair")
    for (const [to, cat] of [['pair', 'pair'], ['paired', 'paired'], ['perms', 'perms'], ['modules', 'modules'], ['lock', 'lock'],
      ['labs', 'labs'], ['island', 'island'], ['ha', 'integrations'], ['dev', 'integrations'],
      ['pc', 'general'], ['quick', 'general'], ['look', 'look'], ['sync', 'sync'], ['focus', 'focus'], ['clips', 'clips'],
      ['shots', 'clips'], ['pcshots', 'clips'], ['conn', 'conn'], ['about', 'about'], ['notes', 'notes'], ['leave', 'leave'],
      ['popups', 'modules'], ['popups-inorbit', 'modules'], ['popups-quiet', 'modules'], ['i-media', 'island'], ['i-meet', 'island'],
      ['labs-iospush', 'labs'], ['m-calls', 'modules']]) expect(catOf(to, win), to).toBe(cat);
  });
  test('rows that moved still open where they live now', () => {
    for (const [to, cat] of [['i-share', 'privacy'], ['n-dir', 'notes'], ['n-sync', 'notes'], ['n-ai', 'ai'], ['n-link', 'ai'], ['n-remote', 'ai'],
      ['n-questions', 'ai'], ['n-gaming', 'ai'], ['n-muted', 'ai'], ['n-quiet', 'ai'], ['screen-view', 'screen']]) expect(catOf(to, win), to).toBe(cat);
  });
  test('the new rows', () => {
    for (const [to, cat] of [['privacy', 'privacy'], ['privacy-mode', 'privacy'], ['privacy-auto', 'privacy'], ['pause', 'privacy'],
      ['screen', 'screen'], ['screen-admin', 'screen'], ['ai', 'ai']]) expect(catOf(to, win), to).toBe(cat);
  });
  test('every row anchor is unique to one category', () => {
    const by = new Map<string, string>();
    for (const i of win) if (i.anchor) { expect(by.get(i.anchor) ?? i.cat, i.anchor).toBe(i.cat); by.set(i.anchor, i.cat); }
  });
  test('nothing for an unknown or empty link', () => {
    expect(catOf('', win)).toBe('');
    expect(catOf('nope', win)).toBe('');
  });
});

describe('search', () => {
  test('finds a setting by its keywords and names its category', () => {
    expect(found('dark')).toEqual([['look', ['Theme']]]);
    expect(found('pin')).toEqual([['lock', ['Lock Orbit']]]);
    expect(found('mqtt')).toEqual([['integrations', ['Home Assistant']]]);
    expect(found('zoom')).toEqual([['privacy', ['Turn on while I share my screen']]]);
    expect(found('admin')).toEqual([['screen', ['Admin mode']]]);
  });
  test('Privacy mode, Pause Orbit and the island in screen shares', () => {
    const anchors = (q: string) => searchSettings(q, win).flatMap((h) => h.items.map((i) => i.anchor));
    expect(anchors('privacy mode')).toEqual(expect.arrayContaining(['privacy-mode']));
    expect(anchors('pause orbit')).toEqual(['pause']);
    expect(anchors('island screen share')).toEqual(['i-share']);
  });
  test('every word has to match the start of a word', () => {
    expect(found('scr rec')).toEqual([['perms', ['Permissions']]]);
    expect(found('ark')).toEqual([]);
  });
  test('a category name lists what is in it', () => {
    expect(found('appearance')).toEqual([['look', ['Theme', 'Colour']]]);
  });
  test('words follow the host', () => {
    expect(found('touch')).toEqual([]);
    expect(found('touch', mac)).toEqual([['lock', ['Lock Orbit']]]);
    expect(found('open at login', mac)).toEqual([['general', ['Open at Login']]]);
  });
  test('case, apostrophes and blanks', () => {
    expect(found('  ')).toEqual([]);
    expect(found('WHATS NEW')).toEqual([['about', ['Tour and what’s new']]]);
  });
});

describe('notifications from other devices (PROTOCOL 33)', () => {
  const anchors = (q: string) => searchSettings(q, win).flatMap((h) => h.items.map((i) => i.anchor));
  test('In Orbit only and its allowlist are found by the words people use', () => {
    expect(anchors('in orbit only')).toEqual(['popups-inorbit']);
    expect(anchors('notifications other devices')).toEqual(['popups-inorbit']);
    expect(anchors('allow pop')).toEqual(['popups-apps']);
    expect(anchors('approved')).toEqual(['popups-apps']);
    expect(found('keep inside')).toEqual([['modules', ['Notifications from other devices']]]);
  });
});

describe('trusted home networks', () => {
  test('"Trust this network" adds it once and drops pre-4.9 adapter names', () => {
    const home = 'Home · gw 3c:84:6a:12:34:56 · 192.168.1.0/24';
    expect(trustedWith(['en0', 'Office', 'wlan0'], home, ['en0', 'wlan0'])).toEqual(['Office', home]);
    expect(trustedWith([home], home, undefined)).toEqual([home]);
    expect(trustedWith(undefined, 'Home', [])).toEqual(['Home']);
  });
});
