// SPDX-License-Identifier: GPL-3.0-or-later
// Live state reconciliation (docs/V3-API.md 1–4): applies one event of GET /api/events (or a poll result) to the
// state. Pure (mutates only the state passed in), so the same code runs on a Svelte $state proxy and in tests.
// Events carry full objects, never deltas: a reconnect's "hello" simply replaces everything.
import type { Action, Call, Config, Device, FeedItem } from './types';

export interface TrackedAction extends Action { at: number; local?: boolean; quiet?: boolean }

export interface LiveState {
  devices: Device[];
  selfId: string;
  skew: number; // our clock minus the agent's (ms)
  calls: Call[];
  config: Config;
  actions: Record<string, TrackedAction>;
  notifs: FeedItem[] | null;
}

export const emptyLive = (): LiveState => ({ devices: [], selfId: '', skew: 0, calls: [], config: {}, actions: {}, notifs: null });

const STATES = new Set(['pending', 'done', 'failed']);
const isObj = (v: unknown): v is Record<string, any> => !!v && typeof v === 'object' && !Array.isArray(v);

// cleanDevices: rows with a string id only (device data comes from other machines). Ids, actions and custom
// command ids are made unique: they key Svelte's keyed {#each} blocks, which throw on a duplicate key.
export function cleanDevices(v: unknown): Device[] {
  const seen = new Set<string>(), out: Device[] = [];
  for (const d of Array.isArray(v) ? v : []) {
    if (!isObj(d) || typeof d.id !== 'string' || d.id === '' || seen.has(d.id)) continue;
    seen.add(d.id);
    const row = { ...d } as Device;
    if ('actions' in d) row.actions = Array.isArray(d.actions) ? [...new Set(d.actions.filter((a: unknown) => typeof a === 'string'))] as string[] : [];
    if ('customActions' in d) {
      const ids = new Set<string>();
      row.customActions = (Array.isArray(d.customActions) ? d.customActions : [])
        .filter((c: unknown) => isObj(c) && typeof c.id === 'string' && c.id !== '' && !ids.has(c.id) && !!ids.add(c.id));
    }
    out.push(row);
  }
  return out;
}

// normCall maps a v2 call (state ringing|offhook|idle) and a v3 call onto the v3 shape; null when unusable.
export function normCall(c: unknown): Call | null {
  if (!isObj(c) || typeof c.phoneId !== 'string' || !c.phoneId) return null;
  const st = c.state === 'offhook' ? 'active' : c.state === 'idle' ? 'ended' : c.state;
  if (!['ringing', 'answering', 'active', 'ended'].includes(st)) return null;
  return { ...c, state: st } as Call;
}
export const normCalls = (v: unknown): Call[] => (Array.isArray(v) ? v : []).map(normCall)
  .filter((c, i, a): c is Call => !!c && c.state !== 'ended' && a.findIndex((x) => x?.phoneId === c.phoneId) === i);
// normNotifs: the feed with string ids, each id once (GET /api/notifications; Notifications keys rows by id).
export function normNotifs(v: unknown): FeedItem[] {
  const seen = new Set<string>(), out: FeedItem[] = [];
  for (const i of Array.isArray(v) ? v : []) {
    if (!isObj(i) || i.id == null || seen.has(String(i.id))) continue;
    seen.add(String(i.id));
    out.push({ ...i, id: String(i.id) } as FeedItem);
  }
  return out;
}

// mergeAction: a finished action never goes back to pending (events can arrive after the HTTP answer).
export function mergeAction(prev: TrackedAction | undefined, next: Partial<Action> & { actionId: string }, at: number): TrackedAction {
  if (!prev) return { device: '', action: '', state: 'pending', ...next, at } as TrackedAction;
  if (prev.state !== 'pending' && next.state === 'pending') return { ...prev, undoUntil: next.undoUntil ?? prev.undoUntil };
  return { ...prev, ...next, at: next.state && next.state !== prev.state ? at : prev.at };
}

export function mergeConfig(cfg: Config, patch: unknown): Config {
  if (!isObj(patch)) return cfg;
  const out: Config = { ...cfg, ...patch };
  // lanPrompt is only sent while true (V3-API 5): a config without it means "no prompt"
  if ('labs' in patch || 'modules' in patch || 'lanPrompt' in patch) out.lanPrompt = patch.lanPrompt === true;
  if (isObj(patch.labs)) out.labs = { ...cfg.labs, ...patch.labs };
  if (isObj(patch.modules)) out.modules = { ...cfg.modules, ...patch.modules };
  if (isObj(patch.island)) out.island = { ...cfg.island, ...patch.island }; // docs/SYNC.md 1
  if (isObj(patch.sync)) out.sync = { ...cfg.sync, ...patch.sync };
  return out;
}

export type Applied =
  | { kind: 'action'; action: TrackedAction }
  | { kind: 'call'; call: Call }
  | { kind: 'notify'; item: FeedItem }
  | null;

// applyEvent applies one event and says what changed (for toasts and one-shot animations).
export function applyEvent(s: LiveState, type: string, data: any, now = Date.now()): Applied {
  switch (type) {
    case 'hello': {
      if (!isObj(data)) return null;
      if (Array.isArray(data.devices)) s.devices = cleanDevices(data.devices);
      if (Array.isArray(data.calls)) s.calls = normCalls(data.calls);
      if (isObj(data.config)) s.config = mergeConfig(s.config, data.config);
      if (typeof data.self === 'string' && data.self) s.selfId = data.self;
      const t = Date.parse(data.now);
      if (Number.isFinite(t)) s.skew = now - t;
      return null;
    }
    case 'devices':
      if (isObj(data) && Array.isArray(data.devices)) {
        s.devices = cleanDevices(data.devices);
        if (typeof data.self === 'string' && data.self) s.selfId = data.self;
        const t = Date.parse(data.time);
        if (Number.isFinite(t)) s.skew = now - t;
      }
      return null;
    case 'action': {
      if (!isObj(data) || !STATES.has(data.state)) return null;
      // actions started elsewhere (phone, tray, another client) come without our id: still animate the ring
      const id = typeof data.actionId === 'string' && data.actionId ? data.actionId : typeof data.device === 'string' && typeof data.action === 'string' ? `ext:${data.device}:${data.action}` : '';
      if (!id || id === '__proto__') return null;
      const a = mergeAction(Object.hasOwn(s.actions, id) ? s.actions[id] : undefined, { ...(data as Action), actionId: id }, now);
      s.actions[id] = a;
      return { kind: 'action', action: a };
    }
    case 'call': {
      const c = normCall(data);
      if (!c) return null;
      const i = s.calls.findIndex((x) => x.phoneId === c.phoneId);
      if (c.state === 'ended') { if (i >= 0) s.calls.splice(i, 1); }
      else if (i >= 0) s.calls[i] = c;
      else s.calls.push(c);
      return { kind: 'call', call: c };
    }
    case 'calls':
      if (isObj(data) && Array.isArray(data.calls)) s.calls = normCalls(data.calls);
      return null;
    case 'notify': {
      if (!isObj(data) || data.id == null) return null;
      const item = { ...data, id: String(data.id) } as FeedItem;
      const list = s.notifs || [];
      if (list.some((x) => x.id === item.id)) return null;
      // an update of the same phone notification (a new message, or the phone's answer to a reply, PROTOCOL 47)
      // replaces it, as in the agent's feed
      const same = (x: FeedItem) => !!item.key && x.key === item.key && x.from === item.from;
      s.notifs = [item, ...list.filter((x) => !same(x))].slice(0, 200);
      return { kind: 'notify', item };
    }
    case 'config':
      s.config = mergeConfig(s.config, data);
      return null;
  }
  return null;
}

// pruneActions drops finished actions older than ms (they only drive short animations and the undo window).
export function pruneActions(s: LiveState, now = Date.now(), ms = 15000) {
  for (const [k, a] of Object.entries(s.actions)) {
    const until = Date.parse(a.undoUntil || '') || 0;
    if (a.state !== 'pending' && now - a.at > ms && now > until) delete s.actions[k];
    else if (a.state === 'pending' && now - a.at > 120000) delete s.actions[k]; // lost: never confirmed
  }
}

// ringState: what a device's ring shows for its newest action: sweep while pending, flash just after done, shake
// just after failing.
export function ringState(s: Pick<LiveState, 'actions'>, deviceId: string, now = Date.now()): 'busy' | 'done' | 'failed' | '' {
  let best: TrackedAction | null = null;
  for (const a of Object.values(s.actions)) if (a.device === deviceId && !a.quiet && (!best || a.at >= best.at)) best = a;
  if (!best) return '';
  if (best.state === 'pending') return 'busy';
  if (now - best.at < (best.state === 'failed' ? 1600 : 1200)) return best.state;
  return '';
}

// modulesOf: which optional modules are on. A config without `modules` comes from an agent that predates them,
// where every feature was available: treat them as on.
export function modulesOf(cfg: Config) {
  const m = isObj(cfg.modules) ? cfg.modules : null;
  return {
    calls: m ? m.calls === true : true,
    notifications: m ? m.notifications === true : true,
    remote: m ? m.remote !== false : true,
    screen: cfg.labs?.screen === true, // experimental: off unless switched on (REDESIGN 9.4)
  };
}
