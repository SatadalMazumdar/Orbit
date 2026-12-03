// SPDX-License-Identifier: GPL-3.0-or-later
// Timers & Pomodoro, focus and the phone's calendar (docs/PROTOCOL.md 25): normalising what the agent sends, the
// roll-forward every device does by itself (25.2), countdown texts, Pomodoro phase titles, the palette's
// "timer 25 tea" and the meeting settings. Pure functions — tested in test/timers.test.ts; the live state is in
// timers.svelte.ts.
import type { CalendarEvent, Config, FocusState, Timer } from './types';

const isObj = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown, max: number) => (typeof v === 'string' ? v.slice(0, max) : '');
const STATES = new Set(['running', 'paused', 'done']);

export const POMO_LAST = 7; // phases 0..7: even = focus round phase/2+1 of 4, 1/3/5 = short break, 7 = long break
const MIN = 60_000;

// ---- normalising (timers come from other devices too) ----
export function normTimer(v: unknown): Timer | null {
  if (!isObj(v) || typeof v.id !== 'string' || !v.id || !STATES.has(v.state)) return null;
  const minutes = Number(v.minutes);
  if (!Number.isFinite(minutes) || minutes <= 0) return null;
  const pomodoro = v.pomodoro === true, phase = pomodoro && Number.isInteger(v.phase) ? Math.max(0, Math.min(POMO_LAST, v.phase)) : 0;
  const t: Timer = {
    id: v.id, label: str(v.label, 48), minutes, pomodoro, state: v.state, phase,
    left: Math.max(0, Number(v.left) || 0), by: str(v.by, 200), at: str(v.at, 64), focus: v.focus === true,
  };
  if (typeof v.ends === 'string' && Number.isFinite(Date.parse(v.ends))) t.ends = v.ends;
  if (t.state === 'running' && !t.ends) return null;
  return t;
}
export const normTimers = (v: unknown): Timer[] => (Array.isArray(v) ? v : []).map(normTimer).filter((t): t is Timer => !!t);

export function normFocus(v: unknown): FocusState {
  if (!isObj(v) || v.on !== true) return { on: false };
  const f: FocusState = { on: true };
  if (typeof v.device === 'string') f.device = v.device;
  if (typeof v.since === 'string') f.since = v.since;
  if (typeof v.timer === 'string') f.timer = v.timer;
  return f;
}

export function normEvent(v: unknown): CalendarEvent | null {
  if (!isObj(v) || typeof v.id !== 'string' || !Number.isFinite(Date.parse(v.start)) || !Number.isFinite(Date.parse(v.end))) return null;
  const e: CalendarEvent = { id: v.id, title: str(v.title, 200) || 'Busy', start: v.start, end: v.end };
  if (typeof v.location === 'string' && v.location) e.location = v.location.slice(0, 200);
  if (typeof v.url === 'string' && /^https:\/\//i.test(v.url)) e.url = v.url.slice(0, 500);
  if (v.busy === true) e.busy = true;
  return e;
}
export function normCalendar(v: unknown): { events: CalendarEvent[]; next: CalendarEvent | null } {
  const o = isObj(v) ? v : {};
  return { events: (Array.isArray(o.events) ? o.events : []).map(normEvent).filter((e): e is CalendarEvent => !!e), next: normEvent(o.next) };
}

// ---- 25.2: phases and rolling forward ----
// phaseMs: the length of a phase (a plain timer has phase 0 only).
export const phaseMs = (t: Pick<Timer, 'minutes' | 'pomodoro'>, phase: number) =>
  !t.pomodoro || phase % 2 === 0 ? t.minutes * MIN : phase === POMO_LAST ? 15 * MIN : 5 * MIN;

// rollForward: the timer at `now` — while running and now ≥ ends, the next phase starts at the old ends; after the
// last one it is done (ends = when the last phase ended). Returns the same object when nothing changed.
export function rollForward(t: Timer, now: number): Timer {
  if (t.state !== 'running') return t;
  let ends = Date.parse(t.ends || ''), phase = t.phase, state: Timer['state'] = 'running';
  if (!Number.isFinite(ends) || now < ends) return t;
  for (let i = 0; i <= POMO_LAST && now >= ends; i++) {
    if (!t.pomodoro || phase >= POMO_LAST) { state = 'done'; break; }
    phase++;
    ends += phaseMs(t, phase);
  }
  return { ...t, state, phase, ends: new Date(ends).toISOString() };
}

// msLeft: what is left of the current phase (0 when done).
export function msLeft(t: Timer, now: number): number {
  const r = rollForward(t, now);
  if (r.state === 'paused') return r.left;
  if (r.state === 'done') return 0;
  return Math.max(0, Date.parse(r.ends || '') - now);
}

// fmtLeft: a countdown — "04:05", "12:30", "1:02:03" (rounded up, so it shows 00:01 until the very end).
export function fmtLeft(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000)), h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), x = s % 60;
  const p = (n: number) => String(n).padStart(2, '0');
  return h ? `${h}:${p(m)}:${p(x)}` : `${p(m)}:${p(x)}`;
}

// phaseName: "Focus 2/4", "Break 2/4", "Long break" for a Pomodoro; '' for a plain timer.
export function phaseName(t: Pick<Timer, 'pomodoro' | 'phase'>): string {
  if (!t.pomodoro) return '';
  if (t.phase % 2 === 0) return `Focus ${t.phase / 2 + 1}/4`;
  return t.phase === POMO_LAST ? 'Long break' : `Break ${(t.phase + 1) / 2}/4`;
}

// timerTitle: what the island and Home call it — "Tea", "Timer", "Focus 2/4 · Write report", "Break 2/4".
export function timerTitle(t: Timer): string {
  const label = t.label.trim();
  if (!t.pomodoro) return label || 'Timer';
  const p = phaseName(t);
  return t.phase % 2 === 0 && label && !/^(pomodoro|focus)$/i.test(label) ? `${p} · ${label}` : p;
}

// activeTimer: the first running or paused timer (rolled forward to now) and how many others are active.
export function activeTimer(timers: Timer[], now: number): { t: Timer | null; more: number } {
  const act = timers.map((t) => rollForward(t, now)).filter((t) => t.state !== 'done');
  return { t: act[0] || null, more: Math.max(0, act.length - 1) };
}

// ---- palette: "timer 25", "timer 10 tea", "timer 1h bread", "timer 90 min bake" ----
export function parseTimerCmd(q: unknown): { minutes: number; label: string } | null {
  const m = /^\s*(?:timer|countdown)\s+(\d{1,4}(?:[.,]\d+)?)\s*(m|min|mins|minutes?|h|hr|hrs|hours?)?(?:\s+(.*?))?\s*$/i.exec(String(q ?? ''));
  if (!m) return null;
  const n = Number(m[1].replace(',', '.')) * ((m[2] || 'm')[0].toLowerCase() === 'h' ? 60 : 1), minutes = Math.round(n);
  if (!Number.isFinite(minutes) || minutes < 1 || minutes > 600) return null;
  return { minutes, label: (m[3] || '').replace(/[\u0000-\u001f\u007f]/g, '').trim().slice(0, 48) };
}

// ---- 25.1: meeting settings and "Next up" ----
export function meetingOf(cfg: Config): { meetings: boolean; lead: number } {
  const i = isObj(cfg.island) ? (cfg.island as Record<string, unknown>) : {};
  const lead = i.meetingLead;
  return { meetings: i.meetings !== false, lead: typeof lead === 'number' && Number.isInteger(lead) && lead >= 1 && lead <= 15 ? lead : 5 };
}

// nextUp: the next event that starts within `within` ms (default 12 h), or null.
export function nextUp(cal: { events: CalendarEvent[]; next: CalendarEvent | null }, now: number, within = 12 * 3600_000): CalendarEvent | null {
  let best: CalendarEvent | null = null, bt = Infinity;
  for (const e of [...(cal.next ? [cal.next] : []), ...cal.events]) {
    const t = Date.parse(e.start);
    if (t > now && t - now <= within && t < bt) { best = e; bt = t; }
  }
  return best;
}

// hm: a local "10:00".
export const hm = (iso: string) => { const d = new Date(iso); return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`; };

// ---- 25.3: what reaches this PC during focus (Settings → Focus) ----
export type FocusCalls = 'all' | 'starred' | 'none';
export interface FocusPrefs { allowApps: string[]; calls: FocusCalls; repeatCallers: boolean }
export interface FocusApp { pkg: string; app: string }
export const MAX_ALLOW_APPS = 64;

// focusPrefsOf: config.focus with defaults (no apps, starred contacts' calls, repeat callers through) for an agent
// that predates it.
export function focusPrefsOf(cfg: Config): FocusPrefs {
  const f = isObj(cfg.focus) ? cfg.focus : {};
  const apps = (Array.isArray(f.allowApps) ? f.allowApps : []).filter((p: unknown): p is string => typeof p === 'string' && p !== '');
  return {
    allowApps: [...new Set(apps)].slice(0, MAX_ALLOW_APPS),
    calls: f.calls === 'all' || f.calls === 'none' ? f.calls : 'starred',
    repeatCallers: f.repeatCallers !== false,
  };
}

// normFocusApps: GET /api/focus/apps rows (pkg required; app name falls back to the package), deduped by pkg.
export function normFocusApps(v: unknown): FocusApp[] {
  const out: FocusApp[] = [];
  for (const a of Array.isArray(v) ? v : []) {
    const pkg = isObj(a) && typeof a.pkg === 'string' ? a.pkg.slice(0, 200) : '';
    if (!pkg || out.some((x) => x.pkg === pkg)) continue;
    out.push({ pkg, app: (typeof a.app === 'string' && a.app.trim()) ? a.app.trim().slice(0, 100) : pkg });
  }
  return out;
}

// filterApps: the picker's list — every word of q in the app's name or package (case and accents ignored); the
// allowed ones first (so they stay in view), then by name. Allowed packages the agent no longer lists still show.
export function filterApps(apps: FocusApp[], q: string, allowed: string[] = []): FocusApp[] {
  const fold = (s: string) => s.toLowerCase().normalize('NFD').replace(/[̀-ͯ]/g, '');
  const words = fold(q).split(/\s+/).filter(Boolean);
  const all = [...apps, ...allowed.filter((p) => !apps.some((a) => a.pkg === p)).map((p) => ({ pkg: p, app: p }))];
  return all.filter((a) => { const s = fold(`${a.app} ${a.pkg}`); return words.every((w) => s.includes(w)); })
    .sort((a, b) => Number(allowed.includes(b.pkg)) - Number(allowed.includes(a.pkg)) || a.app.localeCompare(b.app));
}
