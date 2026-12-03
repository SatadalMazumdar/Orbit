// SPDX-License-Identifier: GPL-3.0-or-later
// Timers & Pomodoro, focus and the calendar (PROTOCOL 25): normalising, roll-forward, countdowns, titles, the
// palette's "timer 25 tea" and its commands, meeting settings, "Next up".
import { describe, expect, test, vi } from 'vitest';
import { palItems, type PalCtx } from '../src/lib/palette';
import { BUILTIN } from '../src/lib/prefs';
import {
  activeTimer, filterApps, fmtLeft, focusPrefsOf, meetingOf, normFocusApps, msLeft, nextUp, normCalendar, normFocus, normTimer, normTimers, parseTimerCmd, phaseMs, phaseName, rollForward, timerTitle,
} from '../src/lib/timers';
import type { Timer } from '../src/lib/types';

const T0 = Date.parse('2026-11-05T10:00:00Z'), MIN = 60_000;
const iso = (ms: number) => new Date(ms).toISOString();
const timer = (o: Partial<Timer> = {}): Timer => ({
  id: 'a1', label: '', minutes: 25, pomodoro: false, state: 'running', phase: 0, ends: iso(T0 + 25 * MIN), left: 0, by: 'pc', at: iso(T0), focus: false, ...o,
});

describe('normalising', () => {
  test('timers: well-formed only, running ones need ends', () => {
    expect(normTimers([timer(), { id: 'x', state: 'nope', minutes: 5 }, { id: 'y', state: 'running', minutes: 5 }, null, 'z', { state: 'paused', minutes: 5 }])).toHaveLength(1);
    expect(normTimer({ id: 'p', state: 'paused', minutes: 4, left: 1000, label: 'x'.repeat(60) })).toMatchObject({ phase: 0, left: 1000, label: 'x'.repeat(48), focus: false });
    expect(normTimer({ ...timer({ pomodoro: true }), phase: 99 })?.phase).toBe(7);
    expect(normTimer({ ...timer(), phase: 3 })?.phase).toBe(0); // a plain timer has phase 0 only
  });
  test('focus and calendar', () => {
    expect(normFocus(null)).toEqual({ on: false });
    expect(normFocus({ on: true, device: 'd', since: 's', timer: 't', x: 1 })).toEqual({ on: true, device: 'd', since: 's', timer: 't' });
    const c = normCalendar({ events: [{ id: '1', title: '', start: iso(T0), end: iso(T0 + MIN), url: 'http://x' }, { id: '2', start: 'nope', end: 'x' }], next: null });
    expect(c.events).toEqual([{ id: '1', title: 'Busy', start: iso(T0), end: iso(T0 + MIN) }]);
    expect(normCalendar(undefined)).toEqual({ events: [], next: null });
  });
});

describe('roll forward (25.2)', () => {
  test('a plain timer is done at its end, ends kept', () => {
    const t = timer({ minutes: 4, ends: iso(T0 + 4 * MIN) });
    expect(rollForward(t, T0 + 3 * MIN)).toBe(t);
    expect(rollForward(t, T0 + 4 * MIN)).toMatchObject({ state: 'done', ends: iso(T0 + 4 * MIN) });
    expect(msLeft(t, T0 + 3 * MIN + 30_000)).toBe(30_000);
    expect(msLeft(t, T0 + 9 * MIN)).toBe(0);
  });
  test('a Pomodoro walks its 8 phases from the old ends', () => {
    const p = timer({ pomodoro: true }); // focus 1 ends at +25
    expect(phaseMs(p, 0)).toBe(25 * MIN);
    expect(phaseMs(p, 1)).toBe(5 * MIN);
    expect(phaseMs(p, 7)).toBe(15 * MIN);
    expect(rollForward(p, T0 + 25 * MIN)).toMatchObject({ phase: 1, ends: iso(T0 + 30 * MIN), state: 'running' });
    expect(rollForward(p, T0 + 31 * MIN)).toMatchObject({ phase: 2, ends: iso(T0 + 55 * MIN) });
    // 4 × 25 focus + 3 × 5 break = 115 → long break until 130
    expect(rollForward(p, T0 + 120 * MIN)).toMatchObject({ phase: 7, ends: iso(T0 + 130 * MIN), state: 'running' });
    expect(rollForward(p, T0 + 130 * MIN)).toMatchObject({ phase: 7, ends: iso(T0 + 130 * MIN), state: 'done' });
    expect(rollForward(p, T0 + 9999 * MIN).state).toBe('done');
  });
  test('paused and done timers stay as they are', () => {
    const p = timer({ state: 'paused', ends: undefined, left: 90_000 });
    expect(rollForward(p, T0 + 999 * MIN)).toBe(p);
    expect(msLeft(p, T0 + 999 * MIN)).toBe(90_000);
    expect(msLeft(timer({ state: 'done' }), T0)).toBe(0);
  });
  test('activeTimer: the first running or paused one, and how many more', () => {
    const done = timer({ id: 'd', minutes: 1, ends: iso(T0 + MIN) });
    const a = timer({ id: 'a' }), b = timer({ id: 'b', state: 'paused', ends: undefined, left: 5000 });
    expect(activeTimer([done, a, b], T0 + 2 * MIN)).toMatchObject({ t: { id: 'a' }, more: 1 });
    expect(activeTimer([done], T0 + 2 * MIN)).toEqual({ t: null, more: 0 });
  });
});

describe('texts', () => {
  test('fmtLeft: mm:ss, h:mm:ss, rounded up', () => {
    expect(fmtLeft(0)).toBe('00:00');
    expect(fmtLeft(1)).toBe('00:01');
    expect(fmtLeft(245_000)).toBe('04:05');
    expect(fmtLeft(750_000)).toBe('12:30');
    expect(fmtLeft(3_723_000)).toBe('1:02:03');
    expect(fmtLeft(-5)).toBe('00:00');
  });
  test('Pomodoro phase names and titles', () => {
    const p = (phase: number, label = '') => timer({ pomodoro: true, phase, label });
    expect([0, 1, 2, 3, 4, 5, 6, 7].map((i) => phaseName(p(i)))).toEqual(['Focus 1/4', 'Break 1/4', 'Focus 2/4', 'Break 2/4', 'Focus 3/4', 'Break 3/4', 'Focus 4/4', 'Long break']);
    expect(timerTitle(p(2, 'Write report'))).toBe('Focus 2/4 · Write report');
    expect(timerTitle(p(3, 'Write report'))).toBe('Break 2/4');
    expect(timerTitle(p(0, 'Pomodoro'))).toBe('Focus 1/4');
    expect(timerTitle(timer({ label: 'Tea' }))).toBe('Tea');
    expect(timerTitle(timer())).toBe('Timer');
    expect(phaseName(timer())).toBe('');
  });
});

describe('palette', () => {
  test('parseTimerCmd: minutes, hours, a label', () => {
    expect(parseTimerCmd('timer 25')).toEqual({ minutes: 25, label: '' });
    expect(parseTimerCmd('timer 10 tea')).toEqual({ minutes: 10, label: 'tea' });
    expect(parseTimerCmd('  Timer 10 min  green tea ')).toEqual({ minutes: 10, label: 'green tea' });
    expect(parseTimerCmd('timer 1h bread')).toEqual({ minutes: 60, label: 'bread' });
    expect(parseTimerCmd('timer 1.5 hours')).toEqual({ minutes: 90, label: '' });
    expect(parseTimerCmd('countdown 600')).toEqual({ minutes: 600, label: '' });
    expect(parseTimerCmd('timer 10 hot dogs')?.label).toBe('hot dogs'); // "h" only as a unit right after the number
    for (const bad of ['timer', 'timer tea', 'timer 0', 'timer 601', 'timer 11h', 'lock laptop', 'timers 5', '', null]) expect(parseTimerCmd(bad)).toBeNull();
    expect(parseTimerCmd(`timer 5 ${'x'.repeat(80)}`)?.label).toHaveLength(48);
  });
  const ctx = (time: PalCtx['time']): PalCtx => ({
    devices: [], selfId: 'self', scenes: [], ringing: {}, phone: null, contacts: null, settings: [],
    act: vi.fn(), openDevice: vi.fn(), runScene: vi.fn(), dial: vi.fn(), time,
  });
  test('"timer 10 tea", "pomodoro", "focus", "stop timer"', () => {
    const time = { focus: false, active: [{ id: 't1', title: 'Tea' }], start: vi.fn(), focusToggle: vi.fn(), stop: vi.fn() };
    const a = palItems('timer 10 tea', ctx(time));
    expect(a[0]).toMatchObject({ label: 'Start a 10 min timer · tea', icon: 'timer' });
    a[0].run();
    expect(time.start).toHaveBeenCalledWith(10, 'tea', false);
    const p = palItems('pomodoro', ctx(time));
    expect(p[0].label).toBe('Start a Pomodoro');
    p[0].run();
    expect(time.start).toHaveBeenCalledWith(25, '', true);
    const f = palItems('focus', ctx(time));
    expect(f[0].label).toBe('Focus');
    f[0].run();
    expect(time.focusToggle).toHaveBeenCalled();
    expect(palItems('focus', ctx({ ...time, focus: true }))[0].label).toBe('End focus');
    const s = palItems('stop timer', ctx(time));
    expect(s[0].label).toBe('Stop Tea');
    s[0].run();
    expect(time.stop).toHaveBeenCalledWith('t1');
  });
  test('nothing about timers on an agent without them', () => {
    expect(palItems('timer 10', ctx(null)).some((i) => i.id.startsWith('t|'))).toBe(false);
    expect(palItems('pomodoro', ctx(undefined))).toEqual([]);
  });
  test('focus is a built-in Home shortcut', () => {
    expect(BUILTIN).toContain('focus');
  });
});

describe('meetings (25.1)', () => {
  test('meetingOf: on with 5 min unless set', () => {
    expect(meetingOf({})).toEqual({ meetings: true, lead: 5 });
    expect(meetingOf({ island: { meetings: false, meetingLead: 10 } as never })).toEqual({ meetings: false, lead: 10 });
    for (const bad of [0, 16, 2.5, '5', null]) expect(meetingOf({ island: { meetingLead: bad } as never }).lead).toBe(5);
  });
  test('nextUp: the soonest event that starts within 12 h', () => {
    const ev = (id: string, startMin: number) => ({ id, title: id, start: iso(T0 + startMin * MIN), end: iso(T0 + (startMin + 15) * MIN) });
    const cal = { events: [ev('now', -5), ev('b', 90), ev('a', 30), ev('far', 13 * 60)], next: ev('now', -5) };
    expect(nextUp(cal, T0)?.id).toBe('a');
    expect(nextUp({ events: [ev('far', 13 * 60)], next: null }, T0)).toBeNull();
    expect(nextUp({ events: [], next: ev('n', 10) }, T0)?.id).toBe('n');
  });
});

describe('allowed during focus (25.3)', () => {
  test('focusPrefsOf: defaults for an older agent, cleaned lists', () => {
    expect(focusPrefsOf({})).toEqual({ allowApps: [], calls: 'starred', repeatCallers: true });
    expect(focusPrefsOf({ focus: { allowApps: ['a', 'a', '', 3, 'b'], calls: 'none', repeatCallers: false } })).toEqual({ allowApps: ['a', 'b'], calls: 'none', repeatCallers: false });
    expect(focusPrefsOf({ focus: { calls: 'loud' } }).calls).toBe('starred');
    expect(focusPrefsOf({ focus: { allowApps: Array.from({ length: 80 }, (_, i) => `p${i}`) } }).allowApps).toHaveLength(64);
  });
  test('normFocusApps: pkg required, name falls back to it, deduped', () => {
    expect(normFocusApps([{ pkg: 'com.Slack', app: 'Slack' }, { pkg: 'x.y' }, { pkg: 'com.Slack', app: 'Dup' }, { app: 'no pkg' }, null])).toEqual([{ pkg: 'com.Slack', app: 'Slack' }, { pkg: 'x.y', app: 'x.y' }]);
    expect(normFocusApps(undefined)).toEqual([]);
  });
  test('filterApps: every word in name or package, allowed first, unknown allowed ones kept', () => {
    const apps = [{ pkg: 'com.whatsapp', app: 'WhatsApp' }, { pkg: 'com.Slack', app: 'Slack' }, { pkg: 'com.google.android.gm', app: 'Gmail' }];
    expect(filterApps(apps, '').map((a) => a.app)).toEqual(['Gmail', 'Slack', 'WhatsApp']);
    expect(filterApps(apps, '', ['com.whatsapp']).map((a) => a.app)).toEqual(['WhatsApp', 'Gmail', 'Slack']);
    expect(filterApps(apps, 'GOOGLE gm').map((a) => a.app)).toEqual(['Gmail']);
    expect(filterApps(apps, 'slack x')).toEqual([]);
    expect(filterApps(apps, 'old', ['org.old.app'])).toEqual([{ pkg: 'org.old.app', app: 'org.old.app' }]);
  });
});
