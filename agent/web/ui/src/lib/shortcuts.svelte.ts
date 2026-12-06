// SPDX-License-Identifier: GPL-3.0-or-later
// Shortcuts (docs/V3-API.md 7): Orbit 2's Quick buttons and Scenes in one grid. A shortcut is a scene (one or more
// steps, stored by GET/PUT /api/scenes), a built-in (find phone, lock all, send clipboard) or a device shortcut
// pinned from a device, the screen viewer or the editor (one action, a PC's screen, an app on a PC; ids in
// prefs.ts). The order is remembered on this PC; keys 1–9 run the first nine.
import { dict, own } from './core';
import { FIND_HUB_URL, describePin, nameOf, pinSuggestions } from './devices';
import { DESTRUCTIVE_STEPS, sceneUndoable } from './scenes';
import { BUILTIN, K, MAX_SHORTCUTS, SHORTCUTS_DEFAULT, codeShortcut, load, normShortcuts, parseShortcut, pref, save, setPref, type DevRef } from './prefs';
import { actState, byId, clipAll, conn, devices, extra, findPhone, lockAll, media, mods, openUrl, run, runScene, selfId, sendClip } from './store.svelte';
import { openSheet, toast } from './ui.svelte';
import { tf, toggleFocus } from './timers.svelte'; // --- timers/focus (PROTOCOL 25) ---
import { leaveNow, startLeave } from './leave.svelte'; // leave prep
import { priv, togglePrivacy } from './privacy.svelte'; // Privacy mode
import { codeProgress, runCode } from './devflow.svelte'; // --- wake to coding (PROTOCOL 28.4) ---
import type { Device, Scene } from './types';
import type { TargetMem } from '../screen/stream';
import { openPhoneApp, phoneAppLabel } from '../screen/phoneapps.svelte'; // an app on a mirrored phone (PROTOCOL 24)

export const SCENE_ICONS: Record<string, string> = {
  moon: 'sleep', sun: 'sun', power: 'power', film: 'film', gamepad: 'gamepad', briefcase: 'briefcase', home: 'home', coffee: 'coffee',
};
const BUILT: Record<string, { label: string; icon: string; run: () => unknown }> = {
  find: { label: 'Find phone', icon: 'bell', run: findPhone },
  lockall: { label: 'Lock all', icon: 'lock', run: lockAll },
  clip: { label: 'Send clipboard', icon: 'clipboard', run: clipAll },
  focus: { label: 'Focus', icon: 'moon', run: toggleFocus }, // --- timers/focus (PROTOCOL 25) ---
  leave: { label: 'Leaving now', icon: 'map_pin', run: leaveNow }, // leave prep
  'leave:30': { label: 'Leaving in 30', icon: 'map_pin', run: () => startLeave(30) },
  privacy: { label: 'Privacy mode', icon: 'hide', run: togglePrivacy },
};

export const order = $state({ ids: normShortcuts(load(K.shortcuts, SHORTCUTS_DEFAULT)) });

// label: the full name (editor, toasts, screen readers: "Lock · Laptop"); short + sub: the tile's two lines
// ("Lock" / "Laptop · offline"). disabled: why it can't run ('' or absent = it can).
export interface Shortcut {
  id: string; label: string; short: string; sub: string; icon: string; hold: boolean; scene?: Scene; run: () => unknown;
  device?: string; offline?: boolean; disabled?: string;
}

const builtSub = (id: string, devs: Device[]) => {
  if (id === 'find') { const p = devs.find((d) => d.kind === 'phone' && !d.parentId && d.id === pref('phone', '')) || devs.find((d) => d.kind === 'phone' && !d.parentId); return p ? nameOf(p) : 'Pair a phone first'; }
  if (id === 'focus') return tf.focus.on ? 'On · tap to end' : '25 min Pomodoro'; // --- timers/focus (PROTOCOL 25) ---
  if (id === 'leave' || id === 'leave:30') return 'Checklist before you go';
  if (id === 'privacy') return priv.v?.on ? 'On · tap to turn off' : 'Off';
  return id === 'lockall' ? 'Every PC' : 'To every device';
};
const sceneSub = (s: Scene, devs: Device[]) => {
  const ids = [...new Set(s.steps.map((x) => x.deviceId))];
  if (ids.length === 1) { const d = devs.find((x) => x.id === ids[0]); if (d) return nameOf(d); }
  return `${s.steps.length} step${s.steps.length === 1 ? '' : 's'}`;
};

// shortcutList: pinned ids in order, then scenes not placed yet (a new scene shows up at the end).
export function shortcutList(scenes: Scene[] | null = extra.scenes): Shortcut[] {
  const sc = scenes || [], out: Shortcut[] = [], devs = devices(), sid = selfId(), m = mods();
  const ids = [...order.ids, ...sc.map((s) => `scene:${s.id}`).filter((k) => !order.ids.includes(k))];
  for (const id of ids) {
    if (id.startsWith('scene:')) {
      const s = sc.find((x) => `scene:${x.id}` === id);
      if (s) {
        const label = s.name || 'Shortcut';
        out.push({ id, label, short: label, sub: sceneSub(s, devs), icon: SCENE_ICONS[s.icon || ''] || 'play', hold: s.steps.some((x) => DESTRUCTIVE_STEPS.has(x.action)) && !sceneUndoable(s), scene: s, run: () => runScene(s) });
      }
      continue;
    }
    if (Object.hasOwn(BUILT, id)) { out.push({ id, ...BUILT[id], short: BUILT[id].label, sub: builtSub(id, devs), hold: false }); continue; }
    const r = parseShortcut(id);
    if (!r || r.t === 'builtin' || r.t === 'scene') continue;
    const v = describePin(r, devs, sid, { screen: m.screen && m.remote, loaded: conn.loaded, ringing: extra.ringing, appLabel: phoneAppLabel });
    out.push({ id, label: v.label, short: v.short, sub: codeProgress[id] || v.sub, icon: v.icon, hold: v.hold, device: r.dev, offline: v.offline, disabled: v.disabled, run: () => runPin(r) });
  }
  return out;
}

// runPin: a device shortcut, through the same runners as the device view and the palette.
async function runPin(r: DevRef): Promise<boolean> {
  if (r.t === 'mirror') { openSheet('mirror', r.dev); return true; }
  if (r.t === 'send') { const d = byId(r.dev); if (!d) return false; await sendClip(d); return true; } // PROTOCOL 27.3
  if (r.t === 'phoneapp') { openPhoneApp(r.dev, r.pkg); return true; }
  if (r.t === 'code') { // PROTOCOL 28.4: wake, start the app there, then its window here
    const id = codeShortcut(r.dev, r.app);
    try { await runCode(id, r.dev, r.app, () => openScreen(r.dev, r.app)); return true; } catch (e) { toast((e as Error).message, { error: true }); return false; }
  }
  if (r.t !== 'act') { openScreen(r.dev, r.t === 'app' ? r.app : ''); return true; }
  const d = byId(r.dev);
  if (!d) return false;
  const a = r.act;
  if (a === 'find') { openUrl(FIND_HUB_URL); return true; }
  if (a === 'send_clip') { await sendClip(d); return true; }
  if (a === 'play_pause' || a === 'next' || a === 'previous') { await media(d, a); return true; }
  const x = a === 'ring' ? (own(extra.ringing, d.id) ? 'ring_stop' : 'ring') : a === 'keep_awake' ? (d.keepAwake ? 'keep_awake_off' : 'keep_awake_on') : a;
  await run(d, x, {}, { toast: true });
  return actState(d.id, x) !== 'failed';
}

// ---- the screen viewer's per-device target (pref scrTarget, see ScreenViewer remember()) ----
type Mem = TargetMem & Record<string, unknown>;
const targets = () => dict<Mem>(pref<unknown>('scrTarget', null), (v) => (v && typeof v === 'object' ? v : {}));
// openScreen: the viewer on dev — its whole desktop, or (app) that app's window: the viewer's re-pick on connect
// finds it (the same window when it was the last one shared).
export function openScreen(dev: string, app = '') {
  const all = targets(), cur = all[dev] || {};
  const keep: Mem = { monitor: cur.monitor, area: cur.area };
  all[dev] = app ? { ...keep, app, ...(cur.app === app && typeof cur.title === 'string' ? { title: cur.title } : {}) } : keep;
  setPref('scrTarget', { ...all });
  openSheet('screen', dev);
}
// recentApps: apps lately shared from dev (the viewer notes them), newest first.
export function recentApps(dev: string): string[] {
  const last = targets()[dev]?.app, r = dict<unknown>(pref<unknown>('scrApps', null))[dev];
  const out: string[] = [];
  for (const a of [last, ...(Array.isArray(r) ? r : [])]) if (typeof a === 'string' && a.trim() && !out.includes(a)) out.push(a);
  return out.slice(0, 6);
}
export function noteApp(dev: string, app: string) {
  if (!app) return;
  const all = dict<unknown>(pref<unknown>('scrApps', null)), prev = Array.isArray(all[dev]) ? (all[dev] as unknown[]) : [];
  all[dev] = [app, ...prev.filter((x) => typeof x === 'string' && x !== app)].slice(0, 6);
  setPref('scrApps', { ...all });
}
// pinnedApps: the app shortcuts pinned for dev.
export const pinnedApps = (dev: string) => order.ids.map(parseShortcut).flatMap((r) => (r?.t === 'app' && r.dev === dev ? [r.app] : []));

// ---- order and pins ----
export function setOrder(ids: string[]) {
  order.ids = normShortcuts(ids);
  save(K.shortcuts, order.ids);
}
// Privacy mode only where the agent has it (an older Orbit answers no /api/privacy).
export const builtins = () => BUILTIN.filter((id) => id !== 'privacy' || !!priv.v).map((id) => ({ id, ...BUILT[id] }));
export const isPinned = (id: string) => order.ids.includes(id);
export function pin(id: string, label = '', quiet = false): boolean {
  if (order.ids.includes(id)) return true;
  if (!normShortcuts([id]).length) return false;
  if (order.ids.length >= MAX_SHORTCUTS || shortcutList().length >= MAX_SHORTCUTS) {
    toast(`Home holds ${MAX_SHORTCUTS} shortcuts · remove one in Edit shortcuts first`, { error: true });
    return false;
  }
  setOrder([...order.ids, id]);
  if (!quiet) toast(`Pinned to Home${label ? ` · ${label}` : ''}`);
  return true;
}
export function unpin(id: string, label = '', quiet = false) {
  setOrder(order.ids.filter((x) => x !== id));
  if (!quiet) toast(`Removed from Home${label ? ` · ${label}` : ''}`);
}
export const togglePin = (id: string, label = '', quiet = false) => (isPinned(id) ? (unpin(id, label, quiet), false) : pin(id, label, quiet));
// suggestions: one-tap ideas for an empty Home.
export const suggestions = () => pinSuggestions(devices(), selfId(), order.ids, mods().screen && mods().remote);

// Running state per shortcut for the tile's spinner / check.
export const status = $state({} as Record<string, 'busy' | 'ok' | 'err'>);
export async function go(s: Shortcut) {
  if (s.disabled) { toast(s.disabled, { error: true }); return; }
  if (status[s.id] === 'busy') return;
  status[s.id] = 'busy';
  let ok = true;
  try { ok = (await s.run()) !== false; } catch { ok = false; }
  status[s.id] = ok ? 'ok' : 'err';
  setTimeout(() => { if (status[s.id] !== 'busy') delete status[s.id]; }, 1400);
}
