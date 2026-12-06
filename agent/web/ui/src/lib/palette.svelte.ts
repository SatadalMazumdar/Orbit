// SPDX-License-Identifier: GPL-3.0-or-later
// The command palette's live state, shared by the dashboard's palette (components/Palette.svelte: Ctrl+K or just
// type) and the quick launcher window (components/Launcher.svelte, PROTOCOL 23.4: the global hotkey). It holds the
// query, the selection, the second Enter that confirms what can't be undone, the phone's contacts ("call mom") and
// the clipboard history ("clip …", Ctrl+Shift+V, PROTOCOL 27), and builds the items (lib/palette.ts palItems).
// What "open" means is the host's: the palette opens a device or a sheet in this window, the launcher asks the Orbit
// window to (window intents, lib/launcher.ts). Item runs return what they start (a promise when async) so the
// launcher can wait for the outcome; the palette ignores it.
// Construct it while a component initialises: its effects (debounced searches) belong to that component.
import { agents } from './agentmsg.svelte'; // docs/NOTES.md 6
import { api, enc, post } from './api';
import { clipPalItems, clipQuery, fetchClips, type Clip } from './clips';
import { parseCommand } from './core';
import { contactQuery, delayHint, palItems, type Contact, type PalItem } from './palette';
import { host } from './session.svelte';
import { callAct, defaultPhone, devices, extra, loadDevices, media, mods, openLatestShot, run, runScene, selfId, sendClip, takeShot } from './store.svelte';
import { rollForward, timerTitle } from './timers'; // --- timers/focus (PROTOCOL 25) ---
import { startTimer, stopTimer, tf, toggleFocus } from './timers.svelte';
import { cancelLeave, lv, startLeave } from './leave.svelte'; // leave prep
import { loadPrivacy, pause, priv, resume, togglePrivacy } from './privacy.svelte'; // Privacy mode and Pause Orbit
import { PAUSE_HOURS, hoursLabel, pausedText } from './privacy';
import type { Device } from './types';
import type { Sheet } from './ui.svelte';

export interface PaletteHost {
  device: (id: string) => unknown; // open a device's view
  sheet: (s: Sheet, arg?: string) => unknown; // open a sheet (arg: a Settings section, a device id, a clips search)
  copy: (c: Clip) => unknown; // Enter on a clipboard-history row: copy it here
}

export class PaletteState {
  q = $state('');
  sel = $state(0);
  confirm = $state(''); // the hold item waiting for its second Enter
  clipMode = $state(false); // Ctrl+Shift+V: the results are the clipboard history
  contacts = $state<{ q: string; items: Contact[] } | null>(null);
  clipRes = $state<{ q: string; items: Clip[] } | null>(null);
  h: PaletteHost;

  constructor(h: PaletteHost, init = '') {
    this.h = h;
    this.q = init;
    loadPrivacy(); // the Privacy mode and Pause commands (also in the quick launcher's own window)
    $effect(() => { void this.items.length; if (this.sel >= this.items.length) this.sel = Math.max(0, this.items.length - 1); });
    $effect(() => {
      // contacts come from the phone's cached list on the agent (debounced)
      const cq = contactQuery(parseCommand(this.q).text), phone = this.phone;
      if (!phone || cq.length < 2 || /^\+?[\d\s\-().]+$/.test(cq) || this.contacts?.q === cq) return;
      const id = phone.id;
      const t = window.setTimeout(async () => {
        try {
          const r = await api(`/api/contacts/${enc(id)}?q=${enc(cq)}`, { timeout: 6000 });
          const list = (Array.isArray(r.contacts) ? r.contacts : []).map((c: Contact) => ({ ...c, numbers: (Array.isArray(c.numbers) ? c.numbers : []).filter((n) => n && typeof n.number === 'string') }))
            .filter((c: Contact) => c.numbers.length).slice(0, 4);
          this.contacts = { q: cq, items: list };
        } catch { this.contacts = { q: cq, items: [] }; }
      }, 160);
      return () => clearTimeout(t);
    });
    // --- clipboard history (PROTOCOL 27) ---
    $effect(() => {
      const cq = this.clipQ;
      if (cq == null || this.clipRes?.q === cq) return;
      const t = window.setTimeout(() => fetchClips(cq).then((r) => (this.clipRes = { q: cq, items: r.on ? r.items : [] })).catch(() => (this.clipRes = { q: cq, items: [] })), 120);
      return () => clearTimeout(t);
    });
  }

  // The settings and screens the palette finds ("pair", "permissions", "triggers"…), opened by the host.
  settings = $derived.by(() => {
    const open = this.h.sheet;
    return [
      { label: 'Pair a device', icon: 'qr', words: 'pair phone tablet pc add new code qr', run: () => open('settings', 'pair') },
      { label: 'Settings', icon: 'settings', words: 'settings preferences options config', run: () => open('settings') },
      { label: 'Paired devices & trust', icon: 'shield', words: 'trust paired unpair', run: () => open('settings', 'paired') },
      { label: 'Permissions', icon: 'shield', words: 'permissions allow ask deny access privacy accessibility screen recording', run: () => open('settings', 'perms') },
      { label: 'Calls and notifications settings', icon: 'bell', words: 'modules calls notifications remote enable pop ups', run: () => open('settings', 'modules') },
      { label: 'App lock', icon: 'lock', words: 'app lock pin hello touch id password', run: () => open('settings', 'lock') },
      { label: 'Edit shortcuts', icon: 'edit', words: 'shortcuts scenes quick buttons pin', run: () => open('shortcuts') },
      { label: 'Notes', icon: 'note', words: 'notes vault notebook obsidian markdown files share database databases inbox journal', run: () => open('notes') }, // docs/NOTES.md
      { label: 'Agent inbox', icon: 'sparkles', words: 'agent agents inbox messages questions reports alerts ask claude codex ai answer', run: () => { agents.inbox = true; } }, // docs/NOTES.md 6
      ...(import.meta.env?.DEV ? [ // dev mock only (mock/agentmsg.ts): a new message arrives a moment later
        { label: 'Mock: an agent asks a question', icon: 'help', words: 'mock dev agent question ask incoming', run: () => { post('/api/dev/agentmsg', { kind: 'question' }).catch(() => {}); } },
        { label: 'Mock: an agent calls me (urgent)', icon: 'call', words: 'mock dev agent urgent call me alert incoming', run: () => { post('/api/dev/agentmsg', { kind: 'urgent' }).catch(() => {}); } },
        { label: 'Mock: an agent calls about its question', icon: 'call', words: 'mock dev agent call escalate incoming', run: () => { post('/api/dev/agentmsg', { kind: 'call' }).catch(() => {}); } },
        { label: 'Mock: an agent makes a priority call', icon: 'alert', words: 'mock dev agent priority call emergency incoming', run: () => { post('/api/dev/agentmsg', { kind: 'priority' }).catch(() => {}); } },
        { label: 'Mock: an agent sends an alert', icon: 'bell', words: 'mock dev agent alert incoming', run: () => { post('/api/dev/agentmsg', { kind: 'alert' }).catch(() => {}); } },
      ] : []),
      // Privacy mode and Pause Orbit (lib/privacy.svelte.ts), where the agent has them
      ...(priv.v ? [
        { label: priv.v.on ? 'Turn off privacy mode' : 'Turn on privacy mode', icon: 'hide', words: 'privacy mode private hide notifications screen share sharing presenting', run: togglePrivacy },
        ...(priv.v.paused
          ? [{ label: `Resume Orbit · ${pausedText(priv.v)}`, icon: 'play', words: 'resume unpause pause orbit back on', run: resume }]
          : PAUSE_HOURS.map((h) => ({ label: `Pause Orbit for ${hoursLabel(h)}`, icon: 'pause', words: `pause orbit off break stop ${h} hours hour`, run: () => pause(h) }))),
      ] : []),
      { label: 'Smart triggers', icon: 'sparkles', words: 'triggers rules automation automate when leave home battery bedtime', run: () => open('rules') }, // PROTOCOL 26
      { label: 'Refresh devices', icon: 'refresh', words: 'refresh reload rescan', run: () => loadDevices(true) },
    ];
  });
  phone = $derived(mods().calls ? defaultPhone() : null);

  // act: a device action row; what opens UI goes to the host.
  act = (d: Device, a: string, x: Record<string, unknown>) => {
    if (a === 'send_clip') return sendClip(d);
    if (a === 'send_file') return this.h.device(d.id);
    if (a === 'screen') return this.h.sheet('screen', d.id);
    if (a === 'mirror') return this.h.sheet('mirror', d.id);
    if (a === 'screenshot') return takeShot(d); // PROTOCOL 31.2
    if (a === 'play_pause' || a === 'next' || a === 'previous') return media(d, a);
    return run(d, a, x, { toast: true });
  };

  base: PalItem[] = $derived(palItems(this.q, {
    devices: devices(), selfId: selfId(), here: host.Here, scenes: extra.scenes || [], ringing: extra.ringing, phone: this.phone, contacts: this.contacts, act: this.act, latestShot: openLatestShot,
    settings: this.settings,
    openDevice: (d) => this.h.device(d.id), runScene: (s) => runScene(s),
    dial: (p, n) => callAct(p.id, 'dial', { number: n }),
    // --- timers/focus (PROTOCOL 25) ---
    time: tf.ok ? {
      focus: tf.focus.on, start: startTimer, focusToggle: toggleFocus, stop: stopTimer,
      active: tf.timers.map((t) => rollForward(t, Date.now())).filter((t) => t.state !== 'done').map((t) => ({ id: t.id, title: timerTitle(t) })),
    } : null,
    leave: lv.ok ? { on: !!lv.plan, start: (m) => startLeave(m), cancel: cancelLeave } : null, // leave prep (lib/leave.svelte.ts)
  }, mods().screen && mods().remote, mods().screen));
  hint = $derived(delayHint(this.q));

  // --- clipboard history (PROTOCOL 27): "clip …" / "v …", or Ctrl+Shift+V switches the results to clips ---
  clipQ = $derived(this.clipMode ? this.q.trim() : clipQuery(this.q));
  items: PalItem[] = $derived(this.clipQ == null ? this.base
    : clipPalItems(this.clipRes?.q === this.clipQ ? this.clipRes.items : [], { here: host.Here, copy: (c) => this.h.copy(c), open: () => this.h.sheet('clips', this.clipQ ?? '') }));

  // typed: the query changed (the input's oninput).
  typed() { this.sel = 0; this.confirm = ''; }
  hover(i: number) { if (this.sel !== i) { this.sel = i; this.confirm = ''; } }
  // reset: a fresh search (the launcher, each time it shows).
  reset() { this.q = ''; this.sel = 0; this.confirm = ''; this.clipMode = false; this.contacts = null; this.clipRes = null; }

  // pick: Enter (or a click) on row i — the item to run, or null: nothing there, or the first Enter on an action
  // that can't be undone (it asks for a second one).
  pick(i: number): PalItem | null {
    const it = this.items[i];
    if (!it) return null;
    if (it.hold && this.confirm !== it.id) { this.confirm = it.id; this.sel = i; return null; }
    this.confirm = '';
    return it;
  }

  // nav: the keys the palette and the launcher share — ↑/↓ choose (list: keeps the choice in view), Ctrl+Shift+V
  // clips, Tab stays in the field. True when it was one of them.
  nav(e: KeyboardEvent, list?: HTMLElement | null): boolean {
    const n = this.items.length;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (n) { this.sel = (this.sel + (e.key === 'ArrowDown' ? 1 : n - 1)) % n; this.confirm = ''; }
      requestAnimationFrame(() => list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }));
      return true;
    }
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === 'v') { e.preventDefault(); this.clipMode = !this.clipMode; this.sel = 0; this.confirm = ''; return true; } // PROTOCOL 27
    if (e.key === 'Tab') { e.preventDefault(); return true; }
    return false;
  }
}

// The quick launcher's hotkey as the dashboard last heard it (GET /api/app/shell `launcher.name`, PROTOCOL 23.4):
// the palette's footer mentions it. Read once per page; Settings keeps it current.
export const quickKey = $state({ name: '', loaded: false });
export function loadQuickKey() {
  if (quickKey.loaded) return;
  quickKey.loaded = true;
  api('/api/app/shell', { timeout: 5000, raw: true }).then((r) => setQuickKey(r)).catch(() => { /* older agent, or not this PC */ });
}
// setQuickKey: from a GET / PUT /api/app/shell answer.
export function setQuickKey(r: unknown) {
  const l = (r as { launcher?: { supported?: boolean; on?: boolean; name?: unknown; error?: unknown } } | null)?.launcher;
  quickKey.name = l?.supported && l.on && !l.error && typeof l.name === 'string' ? l.name : '';
}
