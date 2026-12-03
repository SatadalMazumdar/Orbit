// SPDX-License-Identifier: GPL-3.0-or-later
// Smart triggers (PROTOCOL 26): templates, descriptions and what PUT /api/rules gets.
import { describe, expect, test } from 'vitest';
import { ALL_PCS, addMin, cleanRule, daysText, describeTrigger, newRule, ruleActs, ruleProblem, summary, templates, type Rule } from '../src/lib/rules';
import type { Device } from '../src/lib/types';

const SELF = 'self';
const desk: Device = { id: SELF, name: 'Desk', kind: 'pc', source: 'self', agent: true, online: true, actions: ['lock', 'sleep', 'shutdown', 'pause_media', 'screen', 'cancel'] };
const lap: Device = { id: 'lap', name: 'Laptop', kind: 'laptop', source: 'agent', agent: true, online: true, actions: ['lock', 'sleep'] };
const phone: Device = { id: 'px', name: 'Pixel 8', kind: 'phone', source: 'report', online: true, actions: ['ring'], battery: { level: 50, charging: false } as Device['battery'] };
const buds: Device = { id: 'acc:bt:AA', name: 'Buds', kind: 'earbuds', source: 'accessory', parentId: 'px' };
const devs = [desk, lap, phone, buds];

describe('rules', () => {
  test('the five templates match the examples', () => {
    const t = templates(devs, SELF, [{ id: 's:n', name: 'Goodnight', steps: [] }]);
    expect(t.map((x) => x.id)).toEqual(['leave', 'desk', 'battery', 'buds', 'night']);
    const [leave] = t[0].make();
    expect(leave.trigger).toEqual({ type: 'leave_home' });
    expect(leave.actions).toEqual([
      { type: 'device', deviceId: ALL_PCS, action: 'lock' }, { type: 'left_behind_alerts', on: true },
      { type: 'device', deviceId: SELF, action: 'sleep', delaySec: 600 }, // this PC is the desktop
    ]);
    expect(t[1].make()[0]).toMatchObject({ name: 'When I sit at Desk', trigger: { type: 'active_on', idleMin: 5 }, actions: [{ type: 'notifications_here' }] });
    expect(t[2].make().map((r) => r.trigger.type)).toEqual(['battery_below', 'battery_full']);
    expect(t[3].make()[0]).toMatchObject({ trigger: { type: 'accessory_connected', kind: 'earbuds' }, actions: [{ type: 'pause_media', target: 'all' }] });
    expect(t[4].make()[0]).toMatchObject({ trigger: { type: 'time', at: '23:30', windowMin: 120 }, conditions: [{ type: 'pc_idle', min: 15 }], actions: [{ type: 'scene', sceneId: 's:n' }] });
    // on the laptop the desktop is the other PC; without a Goodnight shortcut the night template sleeps this PC
    const onLap = templates([{ ...desk, source: 'agent' }, { ...lap, source: 'self' }, phone], 'lap', []);
    expect(onLap[0].make()[0].actions[2]).toEqual({ type: 'device', deviceId: SELF, action: 'sleep', delaySec: 600 });
    expect(onLap[4].make()[0].actions).toEqual([{ type: 'device', deviceId: 'lap', action: 'sleep' }]);
  });

  test('descriptions read like the examples', () => {
    expect(describeTrigger({ type: 'leave_home' })).toBe('A phone leaves home');
    expect(describeTrigger({ type: 'arrive_home', device: 'px' }, devs)).toBe('Pixel 8 comes home');
    expect(describeTrigger({ type: 'battery_below', percent: 20 })).toBe('Any battery drops below 20 %');
    expect(describeTrigger({ type: 'accessory_connected', kind: 'earbuds' })).toBe('Earbuds connect');
    expect(describeTrigger({ type: 'accessory_connected', device: 'bt:AA' }, devs)).toBe('Buds connects');
    expect(describeTrigger({ type: 'time', at: '23:30', days: [1, 2, 3, 4, 5], windowMin: 120 })).toBe('At 23:30 (Mon–Fri) · until 01:30');
    expect(addMin('23:30', 120)).toBe('01:30');
    expect(daysText([6, 0])).toBe('weekends');
    const r = templates(devs, SELF, [])[0].make()[0];
    expect(summary(r, devs)).toBe('A phone leaves home → Lock every PC, Turn on left-behind alerts, Sleep Desk after 10 min');
  });

  test('cleanRule keeps only what each type uses', () => {
    const r: Rule = {
      id: 'r:1', name: ' Night ', enabled: true, trigger: { type: 'time', at: '23:30', days: [5, 1, 1], windowMin: 60, percent: 20, device: 'px' },
      conditions: [{ type: 'pc_idle', min: 15, from: 'x' }],
      actions: [{ type: 'device', deviceId: SELF, action: 'lock', delaySec: 60, value: 3, text: 'x' }, { type: 'device', deviceId: SELF, action: 'pause_media', delaySec: 60 },
        { type: 'island_alert', text: ' hi ', target: 'all' }, { type: 'pause_media' }, { type: 'notifications_here', on: true }],
    };
    expect(cleanRule(r)).toEqual({
      id: 'r:1', name: 'Night', enabled: true, trigger: { type: 'time', at: '23:30', days: [1, 5], windowMin: 60 },
      conditions: [{ type: 'pc_idle', min: 15 }],
      actions: [{ type: 'device', deviceId: SELF, action: 'lock', delaySec: 60 }, { type: 'device', deviceId: SELF, action: 'pause_media' },
        { type: 'island_alert', text: 'hi' }, { type: 'pause_media', target: 'this' }, { type: 'notifications_here' }],
    });
  });

  test('problems are caught before saving; device steps skip client-side actions', () => {
    expect(ruleProblem(newRule())).toBe('Give the trigger a name');
    expect(ruleProblem({ ...newRule(), name: 'A' })).toBe('Add at least one action');
    expect(ruleProblem({ ...newRule(), name: 'A', trigger: { type: 'time', at: '' }, actions: [{ type: 'pause_media' }] })).toBe('Pick a time');
    expect(ruleProblem({ ...newRule(), name: 'A', actions: [{ type: 'island_alert', text: ' ' }] })).toBe('Write the alert text');
    expect(ruleProblem({ ...newRule(), name: 'A', actions: [{ type: 'pause_media' }] })).toBe('');
    expect(ruleActs(SELF, devs)).toEqual(['lock', 'sleep', 'shutdown', 'pause_media']);
    expect(ruleActs(ALL_PCS, devs)).toContain('lock');
  });
});
