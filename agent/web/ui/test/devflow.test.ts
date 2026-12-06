// SPDX-License-Identifier: GPL-3.0-or-later
// Developer flow (PROTOCOL 28): command output parsing, ANSI colours, ports, the code: shortcut.
import { describe, expect, test } from 'vitest';
import { ansiSegments, codeText, keepTail, parsePorts, splitFinal } from '../src/lib/devflow.svelte';
import { describePin, trustOf, trustPerms } from '../src/lib/devices';
import { appShortcut, codeShortcut, normShortcuts, parseShortcut } from '../src/lib/prefs';
import type { Device } from '../src/lib/types';

describe('command output', () => {
  test('splitFinal separates the last line', () => {
    expect(splitFinal('a\nb\n{"exit":3}\n')).toEqual({ out: 'a\nb\n', end: { exit: 3 } });
    expect(splitFinal('{"exit":0}\n')).toEqual({ out: '', end: { exit: 0 } });
    expect(splitFinal('Started X\n{"started":true}\n').end).toEqual({ started: true });
    expect(splitFinal('still running\npartial')).toEqual({ out: 'still running\npartial', end: null });
    expect(splitFinal('x\n{"exit":').end).toBeNull();
  });
  test('keepTail keeps the end, from a line start', () => {
    expect(keepTail('abc', 10)).toBe('abc');
    expect(keepTail('line1\nline2\nline3', 8)).toBe('line3');
  });
  test('ansiSegments: basic SGR colours, everything else dropped', () => {
    expect(ansiSegments('\x1b[31merror\x1b[0m ok')).toEqual([{ t: 'error', c: 'red' }, { t: ' ok' }]);
    expect(ansiSegments('\x1b[1;92mPASS\x1b[22m done\x1b[39m')).toEqual([{ t: 'PASS', c: 'bright-green', b: true }, { t: ' done', c: 'bright-green' }]);
    expect(ansiSegments('\x1b[2K\x1b[1Gprogress\x1b]0;title\x07 end')).toEqual([{ t: 'progress end' }]);
    expect(ansiSegments('plain')).toEqual([{ t: 'plain' }]);
  });
  test('parsePorts', () => {
    expect(parsePorts('3000, 5173 3000')).toEqual([3000, 5173]);
    expect(parsePorts('0')).toBeNull();
    expect(parsePorts('70000')).toBeNull();
    expect(parsePorts('abc')).toBeNull();
    expect(parsePorts('')).toEqual([]);
  });
  test('codeText', () => {
    expect(codeText({ step: 'wait', sec: 12 })).toBe('Waiting for it · 12 s');
    expect(codeText({ step: 'launch', command: 'T3 Code' })).toBe('Starting T3 Code…');
    expect(codeText({ ok: true })).toBe('');
  });
});

describe('code: shortcut (wake to coding)', () => {
  const desk: Device = { id: 'desk', name: 'Desk', agent: true, online: false, caps: [], wake: { mac: 'AA:BB:CC:DD:EE:FF' } } as Device;
  test('id round trip, same form as app:', () => {
    const id = codeShortcut('desk:1', 'T3 Code');
    expect(id).toBe(appShortcut('desk:1', 'T3 Code').replace(/^app:/, 'code:'));
    expect(parseShortcut(id)).toEqual({ t: 'code', dev: 'desk:1', app: 'T3 Code' });
    expect(normShortcuts([id, id, 'code:desk', 'code:desk:!!'])).toEqual([id]);
  });
  test('an offline PC still runs it (it wakes it)', () => {
    const v = describePin({ t: 'code', dev: 'desk', app: 'T3 Code' }, [desk], 'self', { screen: true, loaded: true });
    expect(v.disabled).toBe('');
    expect(v.label).toBe('Wake Desk and open T3 Code');
    expect(v.icon).toBe('wake');
    expect(v.sub).toBe('Desk · wakes it first');
    expect(describePin({ t: 'code', dev: 'desk', app: 'X' }, [desk], 'self', { screen: false, loaded: true }).disabled).toMatch(/Screen sharing/);
    const phone = { id: 'p', name: 'Pixel', kind: 'phone', source: 'report', online: true } as Device;
    expect(describePin({ t: 'code', dev: 'p', app: 'X' }, [phone], 'self', { screen: true, loaded: true }).disabled).toMatch(/isn’t a PC/);
  });
});

test('commands and bridge ask at every level but ask', () => {
  const names = ['power', 'files', 'screen_view', 'commands', 'bridge'];
  expect(trustPerms('full', names).commands).toBe('ask');
  expect(trustPerms('control', names).bridge).toBe('ask');
  expect(trustOf({ perms: { ...trustPerms('full', names), bridge: 'allow' } })).toBe('full');
});
