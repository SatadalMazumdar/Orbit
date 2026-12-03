// SPDX-License-Identifier: GPL-3.0-or-later
// Leave prep (agent server/leave.go): "I'm leaving now / in 30" from the palette, the quick launcher, Home's and the
// island's shortcuts, or a calendar event that reads like leaving. The plan and its checklist (devices low on
// battery, the user's own items) come from the agent: the `leave` event keeps them live, one GET for first paint.
// Must not import store.svelte.ts (it imports this).
import { api, post } from './api';
import { toast } from './ui.svelte';

export interface LeavePlan { id: string; at: string; title: string; source: 'manual' | 'calendar' | 'home' }
export interface LeaveItem { id: string; text: string; kind: 'battery' | 'custom'; done: boolean; device?: string; level?: number }
export interface LeavePrefs { off?: boolean; keywords: string[]; lead: number; battery: number; checklist: string[] }

export const lv = $state({
  plan: null as LeavePlan | null,
  items: [] as LeaveItem[],
  prefs: null as LeavePrefs | null,
  ok: false, // the agent has leave prep (older agents answer 404)
});

const isObj = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);

function apply(v: unknown) {
  if (!isObj(v)) return;
  lv.plan = isObj(v.plan) && typeof v.plan.at === 'string' ? (v.plan as LeavePlan) : null;
  lv.items = Array.isArray(v.items) ? v.items.filter((i: unknown) => isObj(i) && typeof i.id === 'string') : [];
  if (isObj(v.prefs)) lv.prefs = {
    off: !!v.prefs.off, lead: Number(v.prefs.lead) || 30, battery: Number(v.prefs.battery) || 50,
    keywords: Array.isArray(v.prefs.keywords) ? v.prefs.keywords : [], checklist: Array.isArray(v.prefs.checklist) ? v.prefs.checklist : [],
  };
  lv.ok = true;
}

export function onLeaveEvent(type: string, data: unknown) { if (type === 'leave') apply(data); }

let loaded = false;
export async function loadLeave() {
  if (loaded) return;
  loaded = true;
  try { apply(await api('/api/leave', { timeout: 8000 })); } catch { loaded = false; }
}

const fail = (e: unknown) => { toast((e as Error).message, { error: true }); return false; };
async function send(body: Record<string, unknown>) {
  try { apply(await post('/api/leave', body)); return true; } catch (e) { return fail(e); }
}

// startLeave: minutes 0 = now.
export async function startLeave(minutes: number, title = '') {
  const ok = await send({ in: Math.max(0, Math.round(minutes)), ...(title ? { title } : {}) });
  if (ok) toast(minutes > 0 ? `Leaving in ${Math.round(minutes)} min · checklist on the island` : 'You are leaving');
  return ok;
}
export const cancelLeave = () => send({ cancel: true });
export const leaveNow = () => send({ now: true }); // the plan that is on moves to now (its ticks kept)
export const snoozeLeave = (minutes: number) => send({ snooze: minutes });
export const tickLeave = (id: string, on: boolean) => {
  const it = lv.items.find((i) => i.id === id);
  if (it) it.done = on; // at once; the event confirms
  return send({ done: id, on });
};

export async function putLeavePrefs(p: LeavePrefs) {
  try { apply(await api('/api/leave/prefs', { method: 'PUT', body: p })); toast('Saved'); return true; } catch (e) { return fail(e); }
}
