// SPDX-License-Identifier: GPL-3.0-or-later
// First-run setup (docs/ONBOARDING.md): the desktop slideshow's checks, fixes, connection test and "send to my
// phone" pairing (§2, §3), plus the pure helpers the slides use. Windows and macOS only; Linux / --demo (and agents
// without GET /api/setup) keep the old three-step welcome.
import { api, enc, post, type ApiError } from './api';

export type CheckState = 'ok' | 'warn' | 'bad' | 'unknown';
export type CheckGroup = 'tailscale' | 'network' | 'permissions' | 'phone';
export interface Fix { id: string; label: string }
export interface Check { id: string; group: CheckGroup; title: string; detail: string; state: CheckState; optional?: boolean; fix?: Fix }
export interface SetupInfo { platform: string; checks: Check[] }
export interface FixResult { ok: boolean; checks?: Check[]; error?: string }
export interface TestResult {
  id?: string; name: string; ip: string; kind: 'pc' | 'phone'; paired: boolean; ok: boolean;
  ms?: number; via?: 'direct' | 'relay' | 'lan'; error?: string;
}
export interface TailnetPhone { name: string; host: string; ip: string; os: string; online: boolean; paired: boolean }

// ---- slides ----
export const SLIDES = ['welcome', 'tailscale', 'network', 'permissions', 'phone', 'test', 'done'] as const;
export type Slide = (typeof SLIDES)[number];
export const SLIDE_TITLE: Record<Slide, string> = {
  welcome: 'Welcome', tailscale: 'Tailscale', network: 'Network & firewall', permissions: 'Permissions',
  phone: 'Your phone', test: 'Connection test', done: 'Done',
};

const STATES: CheckState[] = ['ok', 'warn', 'bad', 'unknown'];
const GROUPS: CheckGroup[] = ['tailscale', 'network', 'permissions', 'phone'];
// the order rows show in on their slide (§2's table); unknown ids keep the agent's order after these
const ORDER = ['tailscale.installed', 'tailscale.running', 'tailscale.login', 'tailscale.address', 'firewall', 'listen.tailscale', 'lan'];
const rank = (id: string) => {
  const i = ORDER.indexOf(id);
  if (i >= 0) return i;
  if (id.startsWith('os.')) return 100;
  if (id === 'autostart') return 200;
  return 150;
};

const str = (v: unknown) => (typeof v === 'string' ? v : '');

// normChecks: the agent's checks, junk dropped, fields defaulted (an unknown state reads as "unknown").
export function normChecks(raw: unknown): Check[] {
  if (!Array.isArray(raw)) return [];
  const out: Check[] = [];
  const seen = new Set<string>();
  for (const c of raw) {
    if (!c || typeof c !== 'object') continue;
    const id = str(c.id), group = str(c.group) as CheckGroup;
    if (!id || seen.has(id) || !GROUPS.includes(group)) continue;
    seen.add(id);
    const state = STATES.includes(c.state) ? (c.state as CheckState) : 'unknown';
    const fix = c.fix && typeof c.fix === 'object' && str(c.fix.id) ? { id: str(c.fix.id), label: str(c.fix.label) || 'Fix' } : undefined;
    out.push({ id, group, title: str(c.title) || id, detail: str(c.detail), state, ...(c.optional ? { optional: true } : {}), ...(fix ? { fix } : {}) });
  }
  return out;
}

// mergeChecks: a fix's answer replaces the rows it names; rows it leaves out stay.
export function mergeChecks(cur: Check[] | null, fresh: Check[]): Check[] {
  if (!cur) return fresh;
  const by = new Map(fresh.map((c) => [c.id, c]));
  const out = cur.map((c) => by.get(c.id) || c);
  for (const c of fresh) if (!cur.some((x) => x.id === c.id)) out.push(c);
  return out;
}

// desktopSetup: the platforms that get the slideshow.
export const desktopSetup = (platform: unknown) => platform === 'windows' || platform === 'darwin';

// slideGroup: the check group a slide lists (null: welcome, test, done).
export function slideGroup(s: Slide): CheckGroup | null {
  return s === 'tailscale' || s === 'network' || s === 'permissions' || s === 'phone' ? s : null;
}

// checksFor: a slide's rows, in §2's order (os.* permissions, then autostart). Done lists every row.
export function checksFor(checks: Check[] | null, s: Slide): Check[] {
  if (!checks) return [];
  const g = slideGroup(s);
  const rows = s === 'done' ? checks.slice() : g ? checks.filter((c) => c.group === g) : [];
  return rows.map((c, i) => ({ c, i })).sort((a, b) => rank(a.c.id) - rank(b.c.id) || a.i - b.i).map((x) => x.c);
}

// needsWork: a row that keeps its slide from being complete (and keeps the 3 s re-check running).
export const needsWork = (c: Check) => !c.optional && c.state !== 'ok';

// slideComplete: every required row is ok (unloaded checks: not complete). Welcome / done: always; the test slide:
// every result reachable once a test ran.
export function slideComplete(s: Slide, checks: Check[] | null, results?: TestResult[] | null): boolean {
  if (s === 'welcome' || s === 'done') return true;
  if (s === 'test') return !!results && results.length > 0 && results.every((r) => r.ok);
  if (!checks) return false;
  return !checksFor(checks, s).some(needsWork);
}

// shouldPoll: a slide whose rows are loaded and still have work (or not loaded yet) re-checks every 3 s.
export function shouldPoll(s: Slide, checks: Check[] | null): boolean {
  if (s === 'welcome' || s === 'test') return false;
  if (!checks) return true;
  return checksFor(checks, s).some(needsWork);
}

// summary: n of m required rows ready, and the ones still not ok (red first, then amber, then unknown).
export function summary(checks: Check[] | null): { ready: number; total: number; remaining: Check[] } {
  const req = checksFor(checks, 'done').filter((c) => !c.optional);
  const w: Record<CheckState, number> = { bad: 0, warn: 1, unknown: 2, ok: 3 };
  const remaining = req.filter((c) => c.state !== 'ok').map((c, i) => ({ c, i })).sort((a, b) => w[a.c.state] - w[b.c.state] || a.i - b.i).map((x) => x.c);
  return { ready: req.length - remaining.length, total: req.length, remaining };
}

// testRow: one connection-test result as a row: "Pixel 9" · "direct · 12 ms" / "via relay · 84 ms" / "not reachable".
export function testRow(r: TestResult): { title: string; detail: string; state: CheckState } {
  const title = r.name || r.ip || 'Device';
  if (!r.ok) return { title, detail: r.error ? `not reachable · ${r.error}` : 'not reachable', state: 'bad' };
  const via = r.via === 'relay' ? 'via relay' : r.via === 'lan' ? 'home network' : r.via === 'direct' ? 'direct' : '';
  const ms = typeof r.ms === 'number' && Number.isFinite(r.ms) ? `${Math.round(r.ms)} ms` : '';
  return { title, detail: [via, ms].filter(Boolean).join(' · ') || 'reachable', state: r.via === 'relay' ? 'warn' : 'ok' };
}

export function normResults(raw: unknown): TestResult[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter((r) => r && typeof r === 'object' && (str(r.name) || str(r.ip))).map((r) => ({
    ...(str(r.id) ? { id: str(r.id) } : {}), name: str(r.name), ip: str(r.ip), kind: r.kind === 'pc' ? 'pc' : 'phone',
    paired: !!r.paired, ok: !!r.ok, ...(typeof r.ms === 'number' ? { ms: r.ms } : {}),
    ...(r.via === 'direct' || r.via === 'relay' || r.via === 'lan' ? { via: r.via } : {}), ...(str(r.error) ? { error: str(r.error) } : {}),
  }));
}

export function normPhones(raw: unknown): TailnetPhone[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter((p) => p && typeof p === 'object' && str(p.ip)).map((p) => ({
    name: str(p.name) || str(p.host) || str(p.ip), host: str(p.host), ip: str(p.ip), os: str(p.os), online: !!p.online, paired: !!p.paired,
  }));
}

// osName: "android" → "Android", "iOS" → "iOS".
export const phoneOS = (os: string) => (/^android$/i.test(os) ? 'Android' : /^ios$/i.test(os) ? 'iOS' : os);

// newPhone: a phone in the paired list that wasn't there before (null: none).
export function newPhone<T extends { id: string; kind?: string }>(before: Iterable<string>, list: T[] | null | undefined): T | null {
  const b = new Set(before);
  return (list || []).find((p) => !b.has(p.id) && (p.kind === 'phone' || p.kind === 'tablet')) || null;
}

// ---- API (§2, §3) ----

// getSetup: null when the agent has no setup API (404: an older agent), so the old welcome shows.
export async function getSetup(signal?: AbortSignal): Promise<SetupInfo | null> {
  try {
    const r = await api('/api/setup', { timeout: 8000, signal });
    return { platform: str(r.platform), checks: normChecks(r.checks) };
  } catch (e) {
    if ((e as ApiError).status === 404) return null;
    throw e;
  }
}

export async function runFix(fix: string): Promise<FixResult> {
  try {
    const r = await post(`/api/setup/fix/${enc(fix)}`, {}, { timeout: 30000 }); // a UAC prompt can take a while
    if (r.ok === false) return { ok: false, error: str(r.error) || 'That didn’t work' };
    return { ok: true, checks: normChecks(r.checks) };
  } catch (e) {
    return { ok: false, error: (e as Error).message };
  }
}

export async function runTest(): Promise<TestResult[]> {
  const r = await post('/api/setup/test', {}, { timeout: 12000 });
  return normResults(r.results);
}

export async function tailnetPhones(): Promise<TailnetPhone[]> {
  const r = await api('/api/pair/tailnet', { timeout: 8000 });
  return normPhones(r.phones);
}

// offerPair: the phone shows "Pair with <PC>?" (throws the agent's error: not open there, busy, …).
export async function offerPair(ip: string): Promise<void> {
  try {
    await post('/api/pair/tailnet', { ip }, { timeout: 10000 });
  } catch (e) {
    throw new Error(offerError(e as ApiError));
  }
}
export function offerError(e: { status?: number; message?: string }): string {
  if (e.status === 409 || e.message === 'busy') return 'That phone is showing another request. Try again in a moment.';
  if (e.status === 429) return 'That phone said no a moment ago. Try again in a minute.';
  return e.message || 'Couldn’t reach that phone';
}
