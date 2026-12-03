// SPDX-License-Identifier: GPL-3.0-or-later
// Live timers, focus and the phone's calendar (docs/PROTOCOL.md 25), fed by the event stream (store.svelte.ts hands
// over `hello` and the `timers` / `focus` / `calendar` events) with one GET each as a fallback for the first paint.
// Countdowns roll forward on the client (timers.ts), so nothing here polls. Must not import store.svelte.ts (it
// imports this).
import { api, enc, post } from './api';
import { normCalendar, normFocus, normTimer, normTimers } from './timers';
import type { CalendarEvent, FocusState, Timer } from './types';
import { toast } from './ui.svelte';

export const tf = $state({
  timers: [] as Timer[],
  focus: { on: false } as FocusState,
  cal: { events: [], next: null } as { events: CalendarEvent[]; next: CalendarEvent | null },
  ok: false, // the agent has timers (PROTOCOL 25): hides the Home row and palette commands on older agents
  busy: false, // a focus switch is on its way
});

const isObj = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);

// onTimeEvent: one stream event (store.svelte.ts handle()).
export function onTimeEvent(type: string, data: unknown) {
  if (!isObj(data)) return;
  if (type === 'hello') {
    if (Array.isArray(data.timers)) { tf.timers = normTimers(data.timers); tf.ok = true; }
    if (isObj(data.focus)) tf.focus = normFocus(data.focus);
    if (isObj(data.calendar)) tf.cal = normCalendar(data.calendar);
  } else if (type === 'timers' && Array.isArray(data.timers)) { tf.timers = normTimers(data.timers); tf.ok = true; }
  else if (type === 'focus') tf.focus = normFocus(data.focus);
  else if (type === 'calendar') tf.cal = normCalendar(data);
}

let loaded = false;
// loadTimeState: once, in case the stream is slow or down (an older agent answers 404: tf.ok stays false).
export async function loadTimeState() {
  if (loaded) return;
  loaded = true;
  try { const r = await api('/api/timers', { timeout: 8000 }); if (Array.isArray(r.timers)) { tf.timers = normTimers(r.timers); tf.ok = true; } } catch { loaded = false; return; }
  api('/api/focus', { timeout: 8000 }).then((r) => { tf.focus = normFocus(r.focus); }).catch(() => {});
  api('/api/calendar', { timeout: 8000 }).then((r) => { tf.cal = normCalendar(r); }).catch(() => {});
}

function upsert(v: unknown) {
  const t = normTimer(v);
  if (!t) return;
  const i = tf.timers.findIndex((x) => x.id === t.id);
  if (i >= 0) tf.timers[i] = t; else tf.timers.push(t);
}
const fail = (e: unknown) => { toast((e as Error).message, { error: true }); return false; };

export async function startTimer(minutes: number, label = '', pomodoro = false) {
  try {
    const r = await post('/api/timers', { ...(label ? { label } : {}), minutes, ...(pomodoro ? { pomodoro: true } : {}) });
    upsert(r.timer);
    toast(pomodoro ? 'Pomodoro started · 25 min focus' : `Timer started · ${minutes} min${label ? ` · ${label}` : ''}`);
    return true;
  } catch (e) { return fail(e); }
}

export async function timerAct(id: string, action: 'pause' | 'resume' | 'add', minutes?: number) {
  try { upsert((await post(`/api/timers/${enc(id)}`, { action, ...(minutes ? { minutes } : {}) })).timer); return true; }
  catch (e) { return fail(e); }
}

export async function stopTimer(id: string) {
  const before = tf.timers;
  tf.timers = tf.timers.filter((t) => t.id !== id);
  try { await api(`/api/timers/${enc(id)}`, { method: 'DELETE' }); return true; }
  catch (e) { tf.timers = before; return fail(e); }
}

// toggleFocus: the Home button, the `focus` shortcut and the palette (a 25 min Pomodoro on every device).
export async function toggleFocus() {
  if (tf.busy) return false;
  const on = !tf.focus.on;
  tf.busy = true;
  try {
    const r = await post('/api/focus', { on });
    tf.focus = normFocus(r.focus ?? { on });
    toast(on ? 'Focus on · 25 min Pomodoro' : 'Focus off');
    return true;
  } catch (e) { return fail(e); } finally { tf.busy = false; }
}
