// SPDX-License-Identifier: GPL-3.0-or-later
// Privacy mode and Pause Orbit: the view from GET /api/privacy and the "privacy" event, and its words (lib/privacy.ts).
import { describe, expect, test } from 'vitest';
import { clock, hoursLabel, normPrivacy, pausedText, privacyLine } from '../src/lib/privacy';

const base = { on: false, manual: false, auto: true, sharing: false, sharingWith: '', paused: false, pausedUntil: null };

describe('normPrivacy', () => {
  test('a view, and nothing for what isn’t one', () => {
    expect(normPrivacy(base)).toEqual(base);
    expect(normPrivacy(null)).toBeNull();
    expect(normPrivacy({ error: 'nope' })).toBeNull();
    expect(normPrivacy([])).toBeNull();
  });
  test('auto defaults on; pausedUntil only while paused and when it parses', () => {
    expect(normPrivacy({ on: true })).toMatchObject({ on: true, auto: true, paused: false, pausedUntil: null, sharingWith: '' });
    expect(normPrivacy({ on: false, paused: true, pausedUntil: 'soon' })?.pausedUntil).toBeNull();
    expect(normPrivacy({ on: false, paused: false, pausedUntil: '2026-12-07T18:40:00Z' })?.pausedUntil).toBeNull();
    expect(normPrivacy({ on: false, paused: true, pausedUntil: '2026-12-07T18:40:00Z' })?.pausedUntil).toBe('2026-12-07T18:40:00Z');
  });
});

describe('words', () => {
  test('the status line', () => {
    expect(privacyLine(null)).toBe('');
    expect(privacyLine(base)).toBe('Off · turns on when you share your screen');
    expect(privacyLine({ ...base, auto: false })).toBe('Off');
    expect(privacyLine({ ...base, on: true, manual: true })).toBe('On');
    expect(privacyLine({ ...base, on: true, sharing: true, sharingWith: 'Zoom' })).toBe('On · sharing with Zoom');
    expect(privacyLine({ ...base, on: true, sharing: true })).toBe('On · you’re sharing your screen');
  });
  test('paused until a time today, or another day', () => {
    const now = new Date(2026, 11, 7, 12, 0).getTime();
    const today = new Date(2026, 11, 7, 18, 40).toISOString(), later = new Date(2026, 11, 8, 2, 0).toISOString();
    expect(clock(today, now)).toMatch(/6:40/);
    expect(clock(later, now)).not.toBe(clock(later, new Date(2026, 11, 8, 1, 0).getTime()));
    expect(pausedText({ ...base, paused: true, pausedUntil: today }, now)).toMatch(/^Paused until .*6:40/);
    expect(pausedText({ ...base, paused: true }, now)).toBe('Paused');
    expect(pausedText(base, now)).toBe('');
    expect(clock(null)).toBe('');
  });
  test('hours', () => {
    expect(hoursLabel(1)).toBe('1 hour');
    expect(hoursLabel(8)).toBe('8 hours');
  });
});
