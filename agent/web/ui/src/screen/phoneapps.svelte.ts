// SPDX-License-Identifier: GPL-3.0-or-later
// The phone mirror's apps and dropped files (PROTOCOL 24): the launch a Home shortcut (phoneapp:<device>:<pkg>) asks
// the viewer for, the recently launched apps per phone (pref mirApps, newest first, with their names for Home's
// tiles) and the upload of one dropped file with progress.
import { dict } from '../lib/core';
import { hooks, enc } from '../lib/api';
import { pref, setPref } from '../lib/prefs';
import { openSheet } from '../lib/ui.svelte';
import type { PhoneApp } from './mirror'; // types only: Home's chunk doesn't load the viewer's code

// A launch waiting for the viewer of dev (its injector must be up first); at = when it was asked.
export const phoneLaunch = $state({ dev: '', pkg: '', at: 0 });
export function openPhoneApp(dev: string, pkg: string) {
  phoneLaunch.dev = dev; phoneLaunch.pkg = pkg; phoneLaunch.at = Date.now();
  openSheet('mirror', dev);
}

type Mem = { recent: string[]; labels: Record<string, string> };
const mems = () => dict<Mem>(pref<unknown>('mirApps', null), (v) => {
  const o = (v && typeof v === 'object' ? v : {}) as Record<string, unknown>;
  return { recent: Array.isArray(o.recent) ? o.recent.filter((x): x is string => typeof x === 'string').slice(0, 8) : [],
    labels: dict<string>(o.labels, (x) => (typeof x === 'string' ? x.slice(0, 80) : '')) };
});
export const phoneRecents = (dev: string): string[] => mems()[dev]?.recent || [];
export const phoneAppLabel = (dev: string, pkg: string): string => mems()[dev]?.labels[pkg] || '';
// noteRecent: pkg to the front of the recently launched list (at most max).
export const noteRecent = (recent: string[], pkg: string, max = 8) => [pkg, ...recent.filter((p) => p !== pkg)].slice(0, max);
// notePhoneApp: app launched on dev — to the front of its recents; its name kept for Home's tile.
export function notePhoneApp(dev: string, app: PhoneApp) {
  const all = mems(), cur = all[dev] || { recent: [], labels: {} };
  const recent = noteRecent(cur.recent, app.pkg), labels: Record<string, string> = {};
  for (const [k, v] of Object.entries(cur.labels).slice(-40)) labels[k] = v;
  labels[app.pkg] = app.label;
  all[dev] = { recent, labels };
  setPref('mirApps', { ...all });
}

// pushFile: one file onto dev's Download folder; progress = bytes sent to Orbit (the copy to the phone follows).
export function pushFile(dev: string, file: File, progress: (sent: number, total: number) => void, signal?: AbortSignal):
  Promise<{ name: string; path: string; size: number }> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest();
    x.open('POST', `/api/devices/${enc(dev)}/mirror/push`);
    x.setRequestHeader('X-Orbit-Name', enc(file.name));
    x.setRequestHeader('Content-Type', 'application/octet-stream');
    x.upload.onprogress = (e) => progress(e.loaded, e.lengthComputable ? e.total : file.size);
    x.onload = () => {
      let j: Record<string, unknown> | null = null;
      try { j = JSON.parse(x.responseText); } catch { /* not JSON */ }
      if (x.status === 401 && j?.error === 'unauthorized') hooks.lost();
      if (x.status >= 200 && x.status < 300 && typeof j?.name === 'string') resolve({ name: j.name, path: String(j.path || ''), size: Number(j.size) || 0 });
      else reject(new Error(typeof j?.error === 'string' ? j.error : `Couldn’t send it (${x.status})`));
    };
    x.onerror = () => reject(new Error("Can't reach Orbit"));
    x.onabort = () => reject(new Error('Cancelled'));
    signal?.addEventListener('abort', () => x.abort());
    x.send(file);
  });
}
