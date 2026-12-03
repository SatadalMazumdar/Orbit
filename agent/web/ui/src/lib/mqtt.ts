// SPDX-License-Identifier: GPL-3.0-or-later
// Settings → Home Assistant (docs/PROTOCOL.md 30): the MQTT bridge's settings and status. The password is
// write-only: the agent only says whether one is saved ("set").
import { api, post } from './api';

export interface MqttSettings { enabled: boolean; url: string; username: string; set: boolean; ca: string; powerActions: boolean }
export interface MqttStatus { enabled: boolean; connected: boolean; broker?: string; error?: string; entities: number; since?: string }
export interface MqttForm { url: string; username: string; password: string; clearPassword: boolean; ca: string }
export type MqttPatch = Partial<Omit<MqttSettings, 'set'>> & { password?: string };

export const getMqtt = () => api<MqttSettings>('/api/mqtt');
export const putMqtt = (patch: MqttPatch) => api<MqttSettings>('/api/mqtt', { method: 'PUT', body: patch });
export const getMqttStatus = () => api<MqttStatus>('/api/mqtt/status');
export const testMqtt = (patch: MqttPatch) => post<{ ok: boolean; error?: string }>('/api/mqtt/test', patch, { timeout: 20000 });

export const formOf = (s: MqttSettings): MqttForm => ({ url: s.url, username: s.username, password: '', clearPassword: false, ca: s.ca });

// brokerError: why a broker address won't do (the agent checks again), or '' when it looks right.
export function brokerError(raw: string): string {
  const s = raw.trim();
  if (!s) return 'Enter the broker, e.g. mqtt://homeassistant.local:1883';
  const m = /^(mqtts?):\/\/(.*)$/i.exec(s);
  if (!m) return 'Start with mqtt:// or mqtts://';
  let rest = m[2];
  if (rest.endsWith('/')) rest = rest.slice(0, -1);
  if (rest.includes('@')) return 'Put the user name and password in their own fields';
  if (/[/?#]/.test(rest)) return 'Only a host and a port';
  const hp = /^(\[[0-9a-fA-F:.]+\]|[^:[\]]+)(?::(\d{1,5}))?$/.exec(rest);
  if (!hp) return 'Not a host and port';
  if (hp[2] !== undefined && (+hp[2] < 1 || +hp[2] > 65535)) return 'The port must be 1–65535';
  return '';
}

export const isTls = (url: string) => /^mqtts:\/\//i.test(url.trim());
// plainWithPassword: a password would go over plain mqtt:// (saved one kept, or a new one typed).
export const plainWithPassword = (f: MqttForm, saved: boolean) =>
  /^mqtt:\/\//i.test(f.url.trim()) && (f.password !== '' || (saved && !f.clearPassword));

// looksLikePem: at least one PEM certificate block.
export const looksLikePem = (s: string) => /-----BEGIN CERTIFICATE-----[\s\S]+?-----END CERTIFICATE-----/.test(s);

// formError: what keeps the form from being saved, or ''.
export function formError(f: MqttForm, saved: MqttSettings): string {
  const u = brokerError(f.url);
  if (u) return u;
  const ca = f.ca.trim();
  if (ca && !looksLikePem(ca)) return 'The CA certificate must be PEM (-----BEGIN CERTIFICATE-----)';
  if (ca && !isTls(f.url)) return 'A CA certificate needs an mqtts:// broker';
  const hasPass = f.clearPassword ? false : f.password !== '' || saved.set;
  if (hasPass && !f.username.trim()) return 'A password needs a user name';
  return '';
}

// patchOf: what changed in the form. The password goes only when typed, or "" when it is to be forgotten.
export function patchOf(f: MqttForm, saved: MqttSettings): MqttPatch {
  const p: MqttPatch = {};
  if (f.url.trim() !== saved.url) p.url = f.url.trim();
  if (f.username.trim() !== saved.username) p.username = f.username.trim();
  if (f.ca.trim() !== saved.ca) p.ca = f.ca.trim();
  if (f.clearPassword) p.password = '';
  else if (f.password !== '') p.password = f.password;
  return p;
}

// statusLine: the one line under the switch.
export function statusLine(st: MqttStatus | null, s: MqttSettings | null): { text: string; tone: 'ok' | 'err' | 'muted' } {
  if (!s?.enabled) return { text: 'Off. Nothing connects to a broker.', tone: 'muted' };
  if (!st) return { text: 'Checking…', tone: 'muted' };
  if (st.connected) {
    const n = st.entities;
    return { text: `Connected to ${st.broker || 'the broker'} · ${n} ${n === 1 ? 'entity' : 'entities'}`, tone: 'ok' };
  }
  if (st.error) return { text: st.error, tone: 'err' };
  return { text: `Connecting to ${st.broker || 'the broker'}…`, tone: 'muted' };
}
