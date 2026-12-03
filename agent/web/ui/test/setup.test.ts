// SPDX-License-Identifier: GPL-3.0-or-later
// First-run setup (docs/ONBOARDING.md): the slides' pure helpers.
import { describe, expect, test } from 'vitest';
import {
  SLIDES, checksFor, desktopSetup, mergeChecks, newPhone, normChecks, normPhones, normResults, offerError, shouldPoll, slideComplete,
  slideGroup, summary, testRow, type Check,
} from '../src/lib/setup';

const c = (id: string, group: Check['group'], state: Check['state'], extra: Partial<Check> = {}): Check => ({ id, group, title: id, detail: '', state, ...extra });
const ALL: Check[] = [
  c('autostart', 'permissions', 'bad', { fix: { id: 'autostart.on', label: 'Turn on' } }),
  c('tailscale.address', 'tailscale', 'ok'),
  c('tailscale.installed', 'tailscale', 'ok'),
  c('lan', 'network', 'warn', { optional: true }),
  c('firewall', 'network', 'bad', { fix: { id: 'firewall.allow', label: 'Allow' } }),
  c('listen.tailscale', 'network', 'warn'),
  c('os.screen', 'permissions', 'ok'),
  c('tailscale.running', 'tailscale', 'ok'),
  c('tailscale.login', 'tailscale', 'ok'),
  c('phone.paired', 'phone', 'unknown'),
];

describe('setup', () => {
  test('seven slides in the spec order', () => {
    expect(SLIDES).toEqual(['welcome', 'tailscale', 'network', 'permissions', 'phone', 'test', 'done']);
    expect(slideGroup('network')).toBe('network');
    expect(slideGroup('welcome')).toBeNull();
    expect(slideGroup('test')).toBeNull();
  });
  test('only Windows and macOS get the slideshow', () => {
    expect(desktopSetup('windows')).toBe(true);
    expect(desktopSetup('darwin')).toBe(true);
    expect(desktopSetup('linux')).toBe(false);
    expect(desktopSetup(undefined)).toBe(false);
  });
  test('normChecks drops junk and duplicates, defaults state and fix label', () => {
    const n = normChecks([
      { id: 'firewall', group: 'network', title: 'Firewall', detail: 'x', state: 'bad', fix: { id: 'firewall.allow' } },
      { id: 'firewall', group: 'network', state: 'ok' },
      { id: 'x', group: 'nope', state: 'ok' },
      { group: 'network', state: 'ok' },
      null, 'str',
      { id: 'lan', group: 'network', state: 'weird', optional: 1, fix: { label: 'no id' } },
    ]);
    expect(n).toEqual([
      { id: 'firewall', group: 'network', title: 'Firewall', detail: 'x', state: 'bad', fix: { id: 'firewall.allow', label: 'Fix' } },
      { id: 'lan', group: 'network', title: 'lan', detail: '', state: 'unknown', optional: true },
    ]);
    expect(normChecks(null)).toEqual([]);
  });
  test('checksFor groups rows per slide in the spec order', () => {
    expect(checksFor(ALL, 'tailscale').map((x) => x.id)).toEqual(['tailscale.installed', 'tailscale.running', 'tailscale.login', 'tailscale.address']);
    expect(checksFor(ALL, 'network').map((x) => x.id)).toEqual(['firewall', 'listen.tailscale', 'lan']);
    expect(checksFor(ALL, 'permissions').map((x) => x.id)).toEqual(['os.screen', 'autostart']);
    expect(checksFor(ALL, 'phone').map((x) => x.id)).toEqual(['phone.paired']);
    expect(checksFor(ALL, 'welcome')).toEqual([]);
    expect(checksFor(null, 'tailscale')).toEqual([]);
    expect(checksFor(ALL, 'done')).toHaveLength(ALL.length);
  });
  test('a slide is complete when every required row is ok; optional rows never block', () => {
    expect(slideComplete('tailscale', ALL)).toBe(true);
    expect(slideComplete('network', ALL)).toBe(false);
    const fixed = mergeChecks(ALL, [c('firewall', 'network', 'ok'), c('listen.tailscale', 'network', 'ok')]);
    expect(slideComplete('network', fixed)).toBe(true); // lan is optional and still warn
    expect(slideComplete('permissions', ALL)).toBe(false);
    expect(slideComplete('tailscale', null)).toBe(false);
    expect(slideComplete('welcome', null)).toBe(true);
    expect(slideComplete('done', null)).toBe(true);
    expect(slideComplete('test', ALL, null)).toBe(false);
    expect(slideComplete('test', ALL, [])).toBe(false);
    expect(slideComplete('test', ALL, normResults([{ name: 'P', ip: '1', ok: true }]))).toBe(true);
    expect(slideComplete('test', ALL, normResults([{ name: 'P', ip: '1', ok: true }, { name: 'Q', ip: '2', ok: false }]))).toBe(false);
  });
  test('polls while a slide has work, never on welcome / test', () => {
    expect(shouldPoll('network', ALL)).toBe(true);
    expect(shouldPoll('tailscale', ALL)).toBe(false);
    expect(shouldPoll('tailscale', null)).toBe(true);
    expect(shouldPoll('welcome', null)).toBe(false);
    expect(shouldPoll('test', ALL)).toBe(false);
    expect(shouldPoll('done', ALL)).toBe(true);
  });
  test('mergeChecks replaces by id, keeps the rest, appends new rows', () => {
    const m = mergeChecks(ALL, [c('firewall', 'network', 'ok'), c('os.mic', 'permissions', 'bad')]);
    expect(m.find((x) => x.id === 'firewall')!.state).toBe('ok');
    expect(m).toHaveLength(ALL.length + 1);
    expect(m.slice(0, 3).map((x) => x.id)).toEqual(ALL.slice(0, 3).map((x) => x.id));
    expect(mergeChecks(null, [c('a', 'network', 'ok')])).toHaveLength(1);
  });
  test('summary: n of m required rows ready, the rest red first', () => {
    const s = summary(ALL);
    expect(s.total).toBe(9); // lan is optional
    expect(s.ready).toBe(5);
    expect(s.remaining.map((x) => x.id)).toEqual(['firewall', 'autostart', 'listen.tailscale', 'phone.paired']);
    expect(summary(null)).toEqual({ ready: 0, total: 0, remaining: [] });
  });
  test('testRow words a result', () => {
    expect(testRow({ name: 'Pixel 9', ip: '100.1.1.1', kind: 'phone', paired: true, ok: true, ms: 12.4, via: 'direct' }))
      .toEqual({ title: 'Pixel 9', detail: 'direct · 12 ms', state: 'ok' });
    expect(testRow({ name: 'Laptop', ip: '100.1.1.2', kind: 'pc', paired: true, ok: true, ms: 84, via: 'relay' }))
      .toEqual({ title: 'Laptop', detail: 'via relay · 84 ms', state: 'warn' });
    expect(testRow({ name: 'Q', ip: '100.1.1.3', kind: 'phone', paired: true, ok: false, error: 'timeout' }))
      .toEqual({ title: 'Q', detail: 'not reachable · timeout', state: 'bad' });
    expect(testRow({ name: '', ip: '100.1.1.4', kind: 'phone', paired: false, ok: false }).detail).toBe('not reachable');
    expect(testRow({ name: 'X', ip: '1', kind: 'phone', paired: false, ok: true, via: 'lan' }).detail).toBe('home network');
  });
  test('normResults / normPhones keep valid entries only', () => {
    expect(normResults([{ name: 'P', ip: '1', kind: 'pc', ok: 1, ms: 3, via: 'bogus' }, {}, null])).toEqual([
      { name: 'P', ip: '1', kind: 'pc', paired: false, ok: true, ms: 3 },
    ]);
    expect(normPhones([{ host: 'pixel', ip: '100.2.2.2', os: 'android', online: true }, { name: 'no ip' }])).toEqual([
      { name: 'pixel', host: 'pixel', ip: '100.2.2.2', os: 'android', online: true, paired: false },
    ]);
  });
  test('newPhone finds a phone that just paired', () => {
    const list = [{ id: 'a', kind: 'phone' }, { id: 'b', kind: 'laptop' }, { id: 'c', kind: 'phone', name: 'S24' }];
    expect(newPhone(['a'], list)?.id).toBe('c');
    expect(newPhone(['a', 'c'], list)).toBeNull();
    expect(newPhone([], null)).toBeNull();
  });
  test('offer errors read as sentences', () => {
    expect(offerError({ status: 409, message: 'busy' })).toMatch(/another request/);
    expect(offerError({ status: 502, message: 'Orbit isn’t open on that phone' })).toBe('Orbit isn’t open on that phone');
    expect(offerError({ status: 429 })).toMatch(/minute/);
  });
});
