// SPDX-License-Identifier: GPL-3.0-or-later
// Live state reconciliation: the SSE stream (V3-API 1) and the action lifecycle (V3-API 2).
import { describe, expect, test } from 'vitest';
import { applyEvent, cleanDevices, emptyLive, mergeAction, modulesOf, normCall, normCalls, normNotifs, pruneActions, ringState } from '../src/lib/events';

describe('stream events', () => {
  test('hello replaces the snapshot and sets the clock skew', () => {
    const s = emptyLive();
    s.devices = [{ id: 'old' }];
    applyEvent(s, 'hello', { devices: [{ id: 'a', online: true }, { name: 'no id' }, null, 'x'], calls: [{ phoneId: 'p', state: 'ringing' }], config: { labs: { screen: true } }, now: '2026-11-02T10:00:00Z' }, Date.parse('2026-11-02T10:00:02Z'));
    expect(s.devices.map((d) => d.id)).toEqual(['a']);
    expect(s.calls).toHaveLength(1);
    expect(s.config.labs?.screen).toBe(true);
    expect(s.skew).toBe(2000);
  });
  test('hello without a part keeps what is there', () => {
    const s = emptyLive();
    s.devices = [{ id: 'keep' }];
    applyEvent(s, 'hello', { now: 'nope' });
    expect(s.devices[0].id).toBe('keep');
    expect(applyEvent(s, 'hello', null)).toBeNull();
  });
  test('devices replaces the list (full objects, never deltas)', () => {
    const s = emptyLive();
    applyEvent(s, 'devices', { devices: [{ id: 'a' }, { id: 'b' }] });
    applyEvent(s, 'devices', { devices: [{ id: 'b', online: true }] });
    expect(s.devices).toEqual([{ id: 'b', online: true }]);
    applyEvent(s, 'devices', { nope: 1 });
    expect(s.devices).toHaveLength(1);
  });
  test('config merges labs and modules', () => {
    const s = emptyLive();
    applyEvent(s, 'config', { labs: { screen: false }, modules: { calls: true, notifications: false } });
    applyEvent(s, 'config', { modules: { notifications: true } });
    expect(s.config.modules).toEqual({ calls: true, notifications: true });
    expect(s.config.labs).toEqual({ screen: false });
  });
  test('notify prepends, dedupes, caps', () => {
    const s = emptyLive();
    expect(applyEvent(s, 'notify', { id: 1, app: 'A' })).toMatchObject({ kind: 'notify' });
    expect(applyEvent(s, 'notify', { id: '1', app: 'A' })).toBeNull();
    applyEvent(s, 'notify', { id: 2 });
    expect(s.notifs!.map((n) => n.id)).toEqual(['2', '1']);
    for (let i = 0; i < 250; i++) applyEvent(s, 'notify', { id: `x${i}` });
    expect(s.notifs!.length).toBe(200);
    expect(applyEvent(s, 'notify', { app: 'no id' })).toBeNull();
  });
  test('notify: an update of the same phone notification replaces it', () => {
    const s = emptyLive();
    applyEvent(s, 'notify', { id: 'a', from: 'p1', key: 'k', text: 'hi' });
    applyEvent(s, 'notify', { id: 'b', from: 'p2', key: 'k' });
    applyEvent(s, 'notify', { id: 'c', from: 'p1' });
    applyEvent(s, 'notify', { id: 'd', from: 'p1', key: 'k', text: 'hi again' });
    expect(s.notifs!.map((n) => n.id)).toEqual(['d', 'c', 'b']);
  });
  test('unknown events are ignored', () => {
    expect(applyEvent(emptyLive(), 'nope', {})).toBeNull();
  });
});

describe('calls', () => {
  test('v2 call states map onto v3', () => {
    expect(normCall({ phoneId: 'p', state: 'offhook' })!.state).toBe('active');
    expect(normCall({ phoneId: 'p', state: 'idle' })!.state).toBe('ended');
    expect(normCall({ phoneId: 'p', state: 'linking' })).toBeNull();
    expect(normCall({ phoneId: '', state: 'ringing' })).toBeNull();
    expect(normCall({ phoneId: 'p', state: 'weird' })).toBeNull();
    expect(normCalls([{ phoneId: 'p', state: 'idle' }, { phoneId: 'q', state: 'ringing' }]).map((c) => c.phoneId)).toEqual(['q']);
  });
  test('call upserts by phone; ended removes and is reported once', () => {
    const s = emptyLive();
    applyEvent(s, 'call', { phoneId: 'p', state: 'ringing', name: 'Mom' });
    applyEvent(s, 'call', { phoneId: 'p', state: 'answering' });
    expect(s.calls).toHaveLength(1);
    expect(s.calls[0].state).toBe('answering');
    const r = applyEvent(s, 'call', { phoneId: 'p', state: 'ended' });
    expect(r).toMatchObject({ kind: 'call', call: { state: 'ended' } });
    expect(s.calls).toHaveLength(0);
    applyEvent(s, 'calls', { calls: [{ phoneId: 'a', state: 'active' }, { phoneId: 'b', state: 'ended' }] });
    expect(s.calls.map((c) => c.phoneId)).toEqual(['a']);
  });
});

describe('action lifecycle', () => {
  test('pending → done; a late pending never regresses a finished action', () => {
    const s = emptyLive();
    applyEvent(s, 'action', { actionId: 'a1', device: 'd', action: 'lock', state: 'pending' }, 1000);
    applyEvent(s, 'action', { actionId: 'a1', device: 'd', action: 'lock', state: 'done', message: 'Locked' }, 2000);
    applyEvent(s, 'action', { actionId: 'a1', device: 'd', action: 'lock', state: 'pending', undoUntil: 'x' }, 3000);
    expect(s.actions.a1).toMatchObject({ state: 'done', message: 'Locked', undoUntil: 'x', at: 2000 });
    expect(applyEvent(s, 'action', { actionId: 'a2', state: 'weird' })).toBeNull();
    expect(applyEvent(s, 'action', { state: 'done' })).toBeNull();
  });
  test('failed after done (a relayed action) wins', () => {
    const a = mergeAction({ actionId: 'a', device: 'd', action: 'x', state: 'done', at: 1 }, { actionId: 'a', state: 'failed', error: 'nope' }, 5);
    expect(a).toMatchObject({ state: 'failed', error: 'nope', at: 5 });
  });
  test('ringState: sweep while pending, flash after done, shake after failed, then quiet', () => {
    const s = emptyLive();
    s.actions.a = { actionId: 'a', device: 'd', action: 'lock', state: 'pending', at: 1000 };
    expect(ringState(s, 'd', 1100)).toBe('busy');
    s.actions.a = { ...s.actions.a, state: 'done', at: 2000 };
    expect(ringState(s, 'd', 2500)).toBe('done');
    expect(ringState(s, 'd', 4000)).toBe('');
    s.actions.b = { actionId: 'b', device: 'd', action: 'sleep', state: 'failed', at: 5000 };
    expect(ringState(s, 'd', 5500)).toBe('failed');
    s.actions.c = { actionId: 'c', device: 'd', action: 'volume_set', state: 'pending', at: 6000, quiet: true };
    expect(ringState(s, 'd', 6100)).toBe('failed'); // quiet actions (sliders) don't sweep the ring
    expect(ringState(s, 'other', 6100)).toBe('');
  });
  test('pruneActions keeps undo windows and drops stale ones', () => {
    const s = emptyLive(), now = 100000;
    s.actions.old = { actionId: 'old', device: 'd', action: 'lock', state: 'done', at: now - 20000 };
    s.actions.undo = { actionId: 'undo', device: 'd', action: 'shutdown', state: 'done', at: now - 20000, undoUntil: new Date(now + 5000).toISOString() };
    s.actions.lost = { actionId: 'lost', device: 'd', action: 'lock', state: 'pending', at: now - 200000 };
    s.actions.fresh = { actionId: 'fresh', device: 'd', action: 'lock', state: 'pending', at: now - 1000 };
    pruneActions(s, now);
    expect(Object.keys(s.actions).sort()).toEqual(['fresh', 'undo']);
  });
});

test('modulesOf: v3 config is explicit; a config without modules (older agent) has everything on', () => {
  expect(modulesOf({})).toEqual({ calls: true, notifications: true, remote: true, screen: false });
  expect(modulesOf({ modules: { calls: false, notifications: true }, labs: { screen: true } })).toEqual({ calls: false, notifications: true, remote: true, screen: true });
  expect(modulesOf({ modules: {} }).calls).toBe(false); // default off (V3-API 5)
});

test('actions started elsewhere (no actionId) still drive the ring; lanPrompt clears when omitted', () => {
  const s = emptyLive();
  applyEvent(s, 'action', { device: 'lap', action: 'lock', state: 'pending' }, 1000);
  expect(ringState(s, 'lap', 1100)).toBe('busy');
  applyEvent(s, 'action', { device: 'lap', action: 'lock', state: 'done' }, 1200);
  expect(ringState(s, 'lap', 1300)).toBe('done');
  expect(s.actions['ext:lap:lock'].local).toBeUndefined();
  expect(applyEvent(s, 'action', { state: 'done' })).toBeNull();
  applyEvent(s, 'config', { labs: { screen: false }, modules: {}, lanPrompt: true });
  expect(s.config.lanPrompt).toBe(true);
  applyEvent(s, 'config', { labs: { screen: false }, modules: {} });
  expect(s.config.lanPrompt).toBe(false);
});

// Ids come from other machines: prototype-named ones must neither re-parent the actions map nor read inherited keys.
test('action ids named like Object.prototype keys', () => {
  const s = emptyLive();
  expect(applyEvent(s, 'action', { actionId: '__proto__', state: 'pending', device: 'd', action: 'ring' })).toBeNull();
  expect(Object.getPrototypeOf(s.actions)).toBe(Object.prototype);
  const r = applyEvent(s, 'action', { actionId: 'constructor', state: 'done', device: 'd', action: 'ring' });
  expect(r?.kind === 'action' && r.action.state).toBe('done');
  expect(ringState(s, 'd', Date.now())).toBe('done');
});

// Peer lists key Svelte's keyed {#each} blocks, which throw on a duplicate key (a stuck dashboard): ids once each.
test('duplicate ids from other machines are dropped', () => {
  const ds = cleanDevices([
    { id: 'a', actions: ['lock', 'custom:x', 'custom:x', 7], customActions: [{ id: 'x', label: 'X' }, { id: 'x', label: 'again' }, null, { id: 3 }] },
    { id: 'a', name: 'twin' }, { id: 'b', actions: 'lock' },
  ]);
  expect(ds.map((d) => d.id)).toEqual(['a', 'b']);
  expect(ds[0].actions).toEqual(['lock', 'custom:x']);
  expect(ds[0].customActions).toEqual([{ id: 'x', label: 'X' }]);
  expect(ds[1].actions).toEqual([]);
  expect(normCalls([{ phoneId: 'p', state: 'ringing' }, { phoneId: 'p', state: 'active' }]).length).toBe(1);
  expect(normNotifs([{ id: 1, text: 'a' }, { id: '1', text: 'b' }, null, { text: 'no id' }, { id: 2 }]).map((i) => [i.id, i.text]))
    .toEqual([['1', 'a'], ['2', undefined]]);
});
