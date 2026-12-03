// SPDX-License-Identifier: GPL-3.0-or-later
// Paired devices (PROTOCOL 19.7) with trust levels (docs/V3-API.md 6). Local-session routes only.
import { api, enc } from './api';
import { trustPerms, trustOf } from './devices';
import { host } from './session.svelte';
import { toast } from './ui.svelte';
import type { Decision } from './perms';
import type { Paired, Trust } from './types';

export const pairedState = $state({ list: null as Paired[] | null, perms: [] as string[], max: 32, error: '', levels: false });

export async function loadPaired() {
  try {
    const r = await api('/api/paired');
    pairedState.list = (Array.isArray(r.devices) ? r.devices : []).filter((p: Paired) => p && typeof p.id === 'string');
    pairedState.perms = Array.isArray(r.perms) ? r.perms.filter((p: unknown) => typeof p === 'string') : [];
    pairedState.max = Number(r.max) || 32;
    pairedState.levels = Array.isArray(r.trust); // the agent maps levels itself (V3-API 6)
    pairedState.error = '';
  } catch (e) { pairedState.error = (e as Error).message; pairedState.list ??= []; }
  return pairedState.list!;
}

const replace = (p: Paired) => { const l = pairedState.list; if (l) { const i = l.findIndex((x) => x.id === p.id); if (i >= 0) l[i] = { ...l[i], ...p }; } };

// setTrust sends the level and, for agents that predate levels, the permission table it stands for.
export async function setTrust(p: Paired, level: Exclude<Trust, 'custom'>) {
  const before = { ...p };
  replace({ ...p, trust: level });
  const names = pairedState.perms.length ? pairedState.perms : Object.keys(p.perms || {});
  try {
    // agents that know levels map them per device kind; older ones get the permission table
    const body = pairedState.levels ? { trust: level } : { perms: trustPerms(level, names) };
    const r = await api(`/api/paired/${enc(p.id)}`, { method: 'PATCH', body });
    replace({ ...p, ...r, trust: r?.trust ?? level });
  } catch (e) { replace(before); toast((e as Error).message, { error: true }); }
}

// setPerm changes one permission of one device (Settings → Permissions); the agent keeps the rest and names the
// level again (usually "custom").
export async function setPerm(p: Paired, name: string, d: Decision) {
  const cur = pairedState.list?.find((x) => x.id === p.id) || p;
  const before = { ...cur, perms: { ...(cur.perms || {}) } };
  replace({ ...cur, perms: { ...(cur.perms || {}), [name]: d }, trust: undefined }); // trustOf reads the table until the agent answers
  try {
    const r = await api(`/api/paired/${enc(p.id)}`, { method: 'PATCH', body: { perms: { [name]: d } } });
    if (r && typeof r === 'object') replace({ ...cur, ...r, perms: r.perms && typeof r.perms === 'object' ? r.perms : { ...(cur.perms || {}), [name]: d } });
  } catch (e) { replace(before); toast((e as Error).message, { error: true }); }
}

export async function renamePaired(p: Paired, name: string) {
  try { const r = await api(`/api/paired/${enc(p.id)}`, { method: 'PATCH', body: { name } }); replace({ ...p, ...r, name: r?.name || name }); toast('Renamed'); return true; }
  catch (e) { toast((e as Error).message, { error: true }); return false; }
}

export async function revoke(p: Paired) {
  try {
    await api(`/api/paired/${enc(p.id)}`, { method: 'DELETE' });
    pairedState.list = (pairedState.list || []).filter((x) => x.id !== p.id);
    toast(`${p.name} is unpaired and can’t use ${host.here} any more`);
  } catch (e) { toast((e as Error).message, { error: true }); }
}

export const levelOf = (p: Paired) => trustOf(p);
