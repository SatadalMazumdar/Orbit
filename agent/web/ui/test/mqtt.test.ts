// SPDX-License-Identifier: GPL-3.0-or-later
// Home Assistant (MQTT) settings (PROTOCOL 30): broker address checks, the write-only password, the status line.
import { describe, expect, test } from 'vitest';
import { brokerError, plainWithPassword, formError, formOf, isTls, looksLikePem, patchOf, statusLine, type MqttSettings } from '../src/lib/mqtt';

const saved: MqttSettings = { enabled: false, url: 'mqtt://ha.local', username: 'orbit', set: true, ca: '', powerActions: false };
const PEM = '-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----';

describe('broker address', () => {
  test('accepts mqtt:// and mqtts:// with an optional port', () => {
    for (const u of ['mqtt://ha.local', 'mqtts://ha.local:8883', 'MQTT://10.0.0.2:1884/', ' mqtt://[fd00::1]:1883 ', 'mqtt://homeassistant']) {
      expect(brokerError(u), u).toBe('');
    }
  });
  test('refuses the rest, with a reason', () => {
    expect(brokerError('')).toMatch(/Enter the broker/);
    expect(brokerError('ha.local:1883')).toMatch(/mqtt:\/\//);
    expect(brokerError('http://ha.local')).toMatch(/mqtt:\/\//);
    expect(brokerError('mqtt://user:pw@ha.local')).toMatch(/own fields/);
    expect(brokerError('mqtt://ha.local/topic')).toMatch(/host and a port/);
    expect(brokerError('mqtt://ha.local?x=1')).toMatch(/host and a port/);
    expect(brokerError('mqtt://ha.local:0')).toMatch(/1–65535/);
    expect(brokerError('mqtt://ha.local:70000')).toMatch(/1–65535/);
    expect(brokerError('mqtt://')).not.toBe('');
  });
  test('isTls and PEM', () => {
    expect(isTls('mqtts://x')).toBe(true);
    expect(isTls('mqtt://x')).toBe(false);
    expect(looksLikePem(PEM)).toBe(true);
    expect(looksLikePem('MIIB')).toBe(false);
  });
});

describe('form', () => {
  test('the password is sent only when typed, "" when forgotten', () => {
    const f = formOf(saved);
    expect(f.password).toBe('');
    expect(patchOf(f, saved)).toEqual({});
    expect(patchOf({ ...f, password: 'pw' }, saved)).toEqual({ password: 'pw' });
    expect(patchOf({ ...f, clearPassword: true, password: 'ignored' }, saved)).toEqual({ password: '' });
    expect(patchOf({ ...f, url: ' mqtts://ha.local:8883 ', username: 'ha ' }, saved)).toEqual({ url: 'mqtts://ha.local:8883', username: 'ha' });
  });
  test('formError', () => {
    const f = formOf(saved);
    expect(formError(f, saved)).toBe('');
    expect(formError({ ...f, url: 'x' }, saved)).toMatch(/mqtt:\/\//);
    expect(formError({ ...f, username: '' }, saved)).toMatch(/needs a user name/); // the saved password stays
    expect(formError({ ...f, username: '', clearPassword: true }, saved)).toBe('');
    expect(formError({ ...f, ca: PEM }, saved)).toMatch(/mqtts/);
    expect(formError({ ...f, url: 'mqtts://ha.local', ca: 'nope' }, saved)).toMatch(/PEM/);
    expect(formError({ ...f, url: 'mqtts://ha.local', ca: PEM }, saved)).toBe('');
  });
});

describe('status line', () => {
  test('off, checking, connected, error, connecting', () => {
    expect(statusLine(null, saved).tone).toBe('muted');
    const on = { ...saved, enabled: true };
    expect(statusLine(null, on).text).toBe('Checking…');
    expect(statusLine({ enabled: true, connected: true, broker: 'ha.local:1883', entities: 12 }, on))
      .toEqual({ text: 'Connected to ha.local:1883 · 12 entities', tone: 'ok' });
    expect(statusLine({ enabled: true, connected: true, entities: 1 }, on).text).toMatch(/1 entity$/);
    expect(statusLine({ enabled: true, connected: false, error: 'bad user name or password', entities: 0 }, on))
      .toEqual({ text: 'bad user name or password', tone: 'err' });
    expect(statusLine({ enabled: true, connected: false, broker: 'ha.local:1883', entities: 0 }, on).text).toBe('Connecting to ha.local:1883…');
  });
});

describe('plainWithPassword', () => {
  const f = (url: string, password = '', clearPassword = false) => ({ url, username: 'u', password, clearPassword, ca: '' });
  test('warns only when a password would travel over plain mqtt://', () => {
    expect(plainWithPassword(f('mqtt://ha.local:1883', 'x'), false)).toBe(true);
    expect(plainWithPassword(f('mqtt://ha.local:1883'), true)).toBe(true);
    expect(plainWithPassword(f('mqtt://ha.local:1883', '', true), true)).toBe(false);
    expect(plainWithPassword(f('mqtt://ha.local:1883'), false)).toBe(false);
    expect(plainWithPassword(f('mqtts://ha.local:8883', 'x'), true)).toBe(false);
  });
});
