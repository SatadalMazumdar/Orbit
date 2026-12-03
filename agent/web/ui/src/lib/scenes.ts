// SPDX-License-Identifier: GPL-3.0-or-later
// Scene (shortcut) steps (PROTOCOL 16): what a step may do and how a scene is confirmed. Pure.
import { DELAYABLE, UNDOABLE, UNDO_DELAY, acts, isAcc, isSelf, unpaired } from './devices';
import type { Device, Scene, SceneStep } from './types';

export const DESTRUCTIVE_STEPS = new Set(['shutdown', 'restart', 'logoff', 'hibernate']);
const SKIP = new Set(['screen', 'call', 'sms', 'cancel', 'ring_stop', 'power_saver_on', 'power_saver_off']);

// A scene can be undone when every destructive step is a delayed shutdown/restart (Undo = cancel on those devices).
export const sceneUndoable = (sc: Scene) => sc.steps.some((st) => DESTRUCTIVE_STEPS.has(st.action))
  && sc.steps.every((st) => !DESTRUCTIVE_STEPS.has(st.action) || (UNDOABLE.has(st.action) && (st.delaySec || 0) >= UNDO_DELAY));

export const sceneDevices = (devs: Device[], selfId: string) =>
  devs.filter((d) => !isAcc(d) && !unpaired(d) && (d.agent || isSelf(d, selfId) || acts(d).includes('wake')));
export const stepActs = (d: Device | undefined) => (d ? acts(d) : []).filter((a) => !SKIP.has(a) && !a.startsWith('custom:'));

export const DELAYS: [number, string][] = [[0, 'Now'], [60, 'in 1 min'], [300, 'in 5 min'], [900, 'in 15 min'], [1800, 'in 30 min'], [3600, 'in 1 h']];

// cleanStep: what PUT /api/scenes gets for a step (delay only where it applies, value only for volume).
export function cleanStep(st: SceneStep): SceneStep {
  return {
    deviceId: st.deviceId, action: st.action,
    ...(DELAYABLE.has(st.action) && (st.delaySec || 0) > 0 ? { delaySec: st.delaySec } : {}),
    ...(st.action === 'volume_set' ? { value: Math.max(0, Math.min(100, Math.round(Number(st.value ?? 50)) || 0)) } : {}),
  };
}
