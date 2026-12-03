// SPDX-License-Identifier: GPL-3.0-or-later
// Command palette (Ctrl+K or just type): devices, their actions ("lock laptop", "shutdown desk in 30"), shortcuts,
// settings and, with the calls module on, contacts ("call mom"). Pure: the caller passes what to search and what
// running an item does; covered by test/palette.test.ts.
import { humanDelay, matchScore, own, parseCommand, tokens } from './core';
import { ALIAS, DELAYABLE, HOLD, KIND_LABEL, actIcon, actLabel, can, isAcc, isPC, isSelf, kindIcon, metaLine, nameOf, unpaired } from './devices';
import { parseTimerCmd } from './timers';
import { leaveCmd } from './leave';
import type { Device, Scene } from './types';

export interface PalItem {
  k: 'Action' | 'Device' | 'Shortcut' | 'Settings' | 'Call' | 'Contact' | 'Clip'; // Clip: clipboard history (lib/clips.ts)
  id: string; label: string; sub?: string; icon: string; text: string; hold?: boolean; boost?: number; score?: number;
  run: () => unknown; // a promise when it does something async (the launcher waits for it, Launcher.svelte)
}

export interface Contact { name?: string; starred?: boolean; numbers: { number: string; label?: string }[] }

export interface PalCtx {
  devices: Device[];
  selfId: string;
  here?: string; // how this computer is named: "This PC" / "This Mac" (host.Here)
  scenes: Scene[];
  ringing: Record<string, number>;
  usage?: (deviceId: string, action: string) => number;
  phone: Device | null; // the phone calls go through (calls module on), else null
  contacts?: { q: string; items: Contact[] } | null;
  settings: { label: string; icon: string; words: string; run: () => unknown }[];
  act: (d: Device, a: string, extra: Record<string, unknown>) => unknown;
  openDevice: (d: Device) => unknown;
  runScene: (s: Scene) => unknown;
  dial: (phone: Device, number: string) => unknown;
  time?: TimeCtx | null; // the agent has timers and focus (PROTOCOL 25), else absent
  latestShot?: (() => unknown) | null; // opens the newest screenshot received here (PROTOCOL 31.3)
  leave?: LeaveCtx | null; // leave prep (agent leave.go), else absent
}

// Leave prep: "I'm leaving now", "leaving in 30", "cancel leaving".
export interface LeaveCtx {
  on: boolean; // a plan is on
  start: (minutes: number) => unknown;
  cancel: () => unknown;
}

// --- timers/focus (PROTOCOL 25) ---
export interface TimeCtx {
  focus: boolean; // a focus session is on
  active: { id: string; title: string }[]; // running or paused timers
  start: (minutes: number, label: string, pomodoro: boolean) => unknown;
  focusToggle: () => unknown;
  stop: (id: string) => unknown;
}
// --- end timers/focus ---

// What the palette offers per device, in the device's usual order.
const ORDER_PC = ['wake', 'lock', 'sleep', 'screen_off', 'shutdown', 'restart', 'logoff', 'hibernate', 'play_pause', 'next', 'previous',
  'mute', 'volume_up', 'volume_down', 'keep_awake_on', 'keep_awake_off', 'ring', 'send_clip', 'screen', 'screenshot'];
const ORDER_PHONE = ['ring', 'send_clip', 'play_pause', 'next', 'previous', 'mirror'];

// remote = the remote sheet may open (modules screen + remote); shots = "Screenshot" may show (module screen only,
// same as the device page's button, PROTOCOL 31.2).
export function devActions(d: Device, selfId: string, ringing: Record<string, number> = {}, remote = false, shots = remote): string[] {
  if (unpaired(d)) return [];
  const order = isAcc(d) ? ['ring'] : d.kind === 'phone' || d.kind === 'tablet' ? ORDER_PHONE : ORDER_PC;
  const out = order.filter((a) => {
    if (a === 'screen') return remote && can(d, a, selfId);
    if (a === 'screenshot') return shots && isPC(d, selfId) && can(d, a, selfId);
    if (a === 'keep_awake_on') return can(d, a, selfId) && !d.keepAwake;
    if (a === 'keep_awake_off') return can(d, a, selfId) && !!d.keepAwake;
    if (a === 'play_pause' && d.source === 'report') return !!d.media && !!d.online;
    return can(d, a, selfId);
  }).map((a) => (a === 'ring' && own(ringing, d.id) ? 'ring_stop' : a));
  if (d.online) out.push(...(d.actions || []).filter((a) => typeof a === 'string' && a.startsWith('custom:')));
  return out;
}

// contactQuery: what a query means as a contact search: "call mom" → "mom".
export const contactQuery = (text: string) => String(text || '').replace(/^(call|dial|phone|ring up|text|sms|message|msg)\s+/i, '').trim();

export function palItems(q: string, c: PalCtx, remote = false, shots = remote): PalItem[] {
  const { text, delaySec, capped } = parseCommand(q), toks = tokens(text), out: PalItem[] = [];
  const add = (it: PalItem) => {
    const s = toks.length ? matchScore(toks, it.text) : 1;
    if (s > 0) out.push({ ...it, score: s + Math.min(25, (it.boost || 0) * 3) });
  };
  for (const d of c.devices.filter((x) => !unpaired(x))) {
    for (const a of devActions(d, c.selfId, c.ringing, remote, shots)) {
      if (delaySec != null && !DELAYABLE.has(a)) continue;
      const l = actLabel(d, a);
      const when = delaySec != null ? ` in ${humanDelay(delaySec)}${capped ? ' (max 1 h)' : ''}` : '';
      add({
        k: 'Action', id: `a|${d.id}|${a}|${delaySec ?? ''}`, label: `${l} ${nameOf(d)}${when}`, icon: actIcon(a),
        sub: [isSelf(d, c.selfId) ? c.here || 'This PC' : KIND_LABEL[d.kind || ''] || 'Device', metaLine(d)].join(' · '),
        text: `${l} ${ALIAS[a] || ''} ${nameOf(d)} ${d.kind || ''} ${isSelf(d, c.selfId) ? (c.here || 'this pc').toLowerCase() : ''}`,
        hold: HOLD.has(a), boost: c.usage?.(d.id, a) || 0,
        run: () => c.act(d, a, delaySec != null ? { delaySec } : {}),
      });
    }
    if (delaySec == null) add({ k: 'Device', id: `d|${d.id}`, label: nameOf(d), sub: metaLine(d), icon: kindIcon(d), text: `${nameOf(d)} ${d.kind || ''} ${d.dns || ''}`, run: () => c.openDevice(d) });
  }
  if (delaySec != null) return rank(out, toks);
  for (const sc of c.scenes) {
    add({ k: 'Shortcut', id: `s|${sc.id}`, label: sc.name || 'Shortcut', sub: `${sc.steps?.length || 0} step${sc.steps?.length === 1 ? '' : 's'}`, icon: 'play', text: `shortcut scene run ${sc.name || ''}`, boost: 2, run: () => c.runScene(sc) });
  }
  // --- timers/focus (PROTOCOL 25): "timer 25 tea", "pomodoro", "focus", "stop timer" ---
  if (c.time) {
    const t = c.time, tm = parseTimerCmd(text);
    if (tm) add({ k: 'Action', id: `t|start|${tm.minutes}|${tm.label}`, label: `Start a ${tm.minutes} min timer${tm.label ? ` · ${tm.label}` : ''}`, icon: 'timer', text: `timer countdown ${text}`, boost: 9, run: () => t.start(tm.minutes, tm.label, false) });
    add({ k: 'Action', id: 't|pomodoro', label: 'Start a Pomodoro', sub: '25 min focus, then a 5 min break · 4 rounds', icon: 'timer', text: 'pomodoro timer tomato', run: () => t.start(25, '', true) });
    add({ k: 'Action', id: 't|focus', label: t.focus ? 'End focus' : 'Focus', sub: t.focus ? 'Ends the focus session on every device' : '25 min Pomodoro · Do Not Disturb on your devices', icon: 'moon', text: 'focus mode do not disturb dnd concentrate', run: t.focusToggle });
    for (const a of t.active) add({ k: 'Action', id: `t|stop|${a.id}`, label: `Stop ${a.title}`, sub: 'Timer', icon: 'stop', text: `stop end cancel timer ${a.title}`, run: () => t.stop(a.id) });
  }
  // --- end timers/focus ---
  if (c.leave) {
    const L = c.leave, lc = leaveCmd(text, delaySec), words = 'leave leaving going out head out heading trip depart travel';
    const label = (m: number) => (m ? `I'm leaving in ${humanDelay(m * 60)}` : "I'm leaving now");
    const sub = 'Checklist before you go: low batteries, your own items';
    if (lc) add({ k: 'Action', id: `l|${lc.minutes}`, label: label(lc.minutes), sub, icon: 'map_pin', text: `${words} ${text}`, boost: 9, run: () => L.start(lc.minutes) });
    else if (delaySec == null) {
      add({ k: 'Action', id: 'l|0', label: label(0), sub, icon: 'map_pin', text: `${words} now`, run: () => L.start(0) });
      add({ k: 'Action', id: 'l|30', label: label(30), sub, icon: 'map_pin', text: `${words} in 30 soon`, run: () => L.start(30) });
    }
    if (L.on) add({ k: 'Action', id: 'l|cancel', label: 'Cancel leaving', sub: 'Drops the leave checklist', icon: 'close', text: `cancel stop ${words}`, run: L.cancel });
  }
  if (c.phone) {
    const m = /^(?:call|dial|ring up)\s+(\+?\d[\d\s\-().]{2,})$/i.exec(text);
    if (m) add({ k: 'Call', id: `n|${m[1]}`, label: `Call ${m[1].trim()}`, sub: `with ${nameOf(c.phone)}`, icon: 'call', text: `call dial ${m[1]}`, boost: 9, run: () => c.dial(c.phone!, m[1].trim()) });
    const cts = c.contacts;
    if (cts && cts.q === contactQuery(text)) {
      for (const ct of cts.items) for (const n of ct.numbers.slice(0, 2)) {
        add({
          k: 'Contact', id: `c|${n.number}`, label: `Call ${ct.name || n.number}`, sub: `${n.label ? `${n.label} · ` : ''}${n.number} · ${nameOf(c.phone)}`,
          icon: 'call', text: `call dial phone ${ct.name || ''} ${n.number}`, boost: ct.starred ? 4 : 2, run: () => c.dial(c.phone!, n.number),
        });
      }
    }
  }
  if (c.latestShot) add({ k: 'Action', id: 'x|latest-shot', label: 'Open the latest screenshot', sub: 'From a phone, or grabbed from a PC', icon: 'image', text: 'latest last newest screenshot screen shot phone picture image open', run: c.latestShot });
  for (const s of c.settings) add({ k: 'Settings', id: `x|${s.label}`, label: s.label, icon: s.icon, text: `${s.label} ${s.words}`, run: s.run });
  return rank(out, toks);
}

function rank(items: PalItem[], toks: string[]): PalItem[] {
  if (!toks.length) {
    // nothing typed: shortcuts and the most used actions
    return items.filter((i) => i.k === 'Shortcut' || (i.k === 'Action' && (i.boost || 0) > 0))
      .sort((a, b) => (b.boost || 0) - (a.boost || 0)).slice(0, 8);
  }
  return items.sort((a, b) => (b.score || 0) - (a.score || 0) || a.label.localeCompare(b.label)).slice(0, 10);
}

// The palette hint when a typed delay keeps only delayable power actions.
export const delayHint = (q: string) => { const p = parseCommand(q); return p.delaySec != null ? `Runs in ${humanDelay(p.delaySec)}${p.capped ? ' (the most)' : ''}` : ''; };
