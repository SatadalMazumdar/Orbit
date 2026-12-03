// SPDX-License-Identifier: GPL-3.0-or-later
// Smart triggers (PROTOCOL 26): the rules this PC runs by itself, their ready-made templates and how they read.
// Pure: covered by test/rules.test.ts.
import { DELAYABLE, actLabel, isAcc, isPC, isPhone, isSelf, nameOf, unpaired } from './devices';
import type { Device, Scene } from './types';

export type TriggerType = 'leave_home' | 'arrive_home' | 'active_on' | 'battery_below' | 'battery_full'
  | 'accessory_connected' | 'accessory_disconnected' | 'time';
export interface RuleTrigger {
  type: TriggerType; device?: string; kind?: string; percent?: number; idleMin?: number; at?: string; days?: number[]; windowMin?: number;
}
export interface RuleCondition { type: 'pc_idle' | 'between'; min?: number; from?: string; to?: string }
export type ActionType = 'device' | 'scene' | 'island_alert' | 'pause_media' | 'notifications_here' | 'left_behind_alerts';
export interface RuleAction {
  type: ActionType; deviceId?: string; action?: string; delaySec?: number; value?: number; sceneId?: string; text?: string;
  target?: 'this' | 'all'; on?: boolean;
}
export interface Rule { id: string; name: string; enabled: boolean; trigger: RuleTrigger; conditions: RuleCondition[]; actions: RuleAction[] }
export interface RuleRun { time: string; ruleId: string; name: string; trigger: string; ok: boolean; message: string }

export const MAX_RULES = 32;
export const ALL_PCS = '*pc';

export const TRIGGERS: [TriggerType, string, string][] = [
  ['leave_home', 'I leave home', 'home'],
  ['arrive_home', 'I come home', 'home'],
  ['active_on', 'I sit down at this PC', 'pointer'],
  ['battery_below', 'A battery drops below', 'battery_low'],
  ['battery_full', 'A battery is full', 'battery_full'],
  ['accessory_connected', 'An accessory connects', 'bluetooth'],
  ['accessory_disconnected', 'An accessory disconnects', 'bluetooth'],
  ['time', 'At a time', 'timer'],
];
export const ACTIONS: [ActionType, string][] = [
  ['device', 'Device action'], ['scene', 'Run a shortcut'], ['island_alert', 'Alert on the island'], ['pause_media', 'Pause media'],
  ['notifications_here', 'Show phone notifications on this PC'],
  ['left_behind_alerts', 'Left-behind alerts'],
];
export const ACC_KINDS: [string, string][] = [['', 'Any accessory'], ['earbuds', 'Earbuds'], ['headphones', 'Headphones'], ['speaker', 'Speaker'], ['watch', 'Watch']];
export const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
// device actions a rule may run (no client-side or confirm-only ones)
const SKIP = new Set(['screen', 'call', 'sms', 'cancel', 'ring_stop', 'power_saver_on', 'power_saver_off', 'wake']);
const PC_ACTS = ['lock', 'sleep', 'screen_off', 'shutdown', 'restart', 'hibernate', 'logoff', 'pause_media', 'mute_on', 'mute_off', 'keep_awake_on', 'keep_awake_off'];

export const trigLabel = (t: TriggerType) => TRIGGERS.find(([k]) => k === t)?.[1] || t;
export const trigIcon = (t: TriggerType) => TRIGGERS.find(([k]) => k === t)?.[2] || 'sparkles';

/** What a rule's device step may target: "*pc" (every PC) plus the PCs and phones it can act on. */
export function ruleDevices(devs: Device[], selfId: string): Device[] {
  return devs.filter((d) => !isAcc(d) && !unpaired(d) && (isPC(d, selfId) || isPhone(d)));
}
/** Actions a device step may run on id ("*pc": what PCs usually do). */
export function ruleActs(id: string, devs: Device[]): string[] {
  if (id === ALL_PCS) return PC_ACTS;
  const d = devs.find((x) => x.id === id);
  return (Array.isArray(d?.actions) ? d!.actions! : []).filter((a) => typeof a === 'string' && !SKIP.has(a) && !a.startsWith('custom:'));
}

const pad = (n: number) => String(n).padStart(2, '0');
export const validHHMM = (v: unknown) => /^([01]\d|2[0-3]):[0-5]\d$/.test(String(v || ''));
const delayText = (s = 0) => (s >= 3600 ? `${Math.round(s / 360) / 10} h` : s >= 60 ? `${Math.round(s / 60)} min` : `${s} s`);

/** One line for a trigger: "Pixel 8 leaves home", "At 23:30 (Mon–Fri) · until 01:30". */
export function describeTrigger(t: RuleTrigger, devs: Device[] = []): string {
  const dn = (id?: string, any = 'any device') => (id ? nameOf(devs.find((d) => d.id === id || d.id === `acc:${id}`)) || id : any);
  switch (t.type) {
    case 'leave_home': return `${dn(t.device, 'A phone')} leaves home`;
    case 'arrive_home': return `${dn(t.device, 'A phone')} comes home`;
    case 'active_on': return `You sit down here after ${t.idleMin || 5} min away`;
    case 'battery_below': return `${t.device ? dn(t.device) : 'Any battery'} drops below ${t.percent || 20} %`;
    case 'battery_full': return `${t.device ? dn(t.device) : 'Any battery'} reaches ${t.percent || 100} % while charging`;
    case 'accessory_connected':
    case 'accessory_disconnected': {
      const what = t.device ? dn(t.device) : t.kind ? `${t.kind[0].toUpperCase()}${t.kind.slice(1)}` : 'An accessory';
      return `${what} ${t.type === 'accessory_connected' ? 'connect' : 'disconnect'}${t.device || !t.kind ? 's' : ''}`;
    }
    case 'time': {
      const days = !t.days?.length || t.days.length === 7 ? '' : ` (${daysText(t.days)})`;
      const win = t.windowMin ? ` · until ${addMin(t.at || '00:00', t.windowMin)}` : '';
      return `At ${t.at || '--:--'}${days}${win}`;
    }
  }
  return t.type;
}

export function daysText(days: number[]): string {
  const s = [...new Set(days)].sort((a, b) => a - b).join(',');
  if (s === '1,2,3,4,5') return 'Mon–Fri';
  if (s === '0,6') return 'weekends';
  return [...new Set(days)].sort((a, b) => a - b).map((d) => DAYS[d]).join(', ');
}

/** "23:30" + 120 → "01:30" (wraps at midnight). */
export function addMin(hhmm: string, min: number): string {
  const [h, m] = hhmm.split(':').map(Number);
  const t = (((h * 60 + m + min) % 1440) + 1440) % 1440;
  return `${pad(Math.floor(t / 60))}:${pad(t % 60)}`;
}

export function describeCondition(c: RuleCondition): string {
  return c.type === 'pc_idle' ? `this PC idle for ${c.min || 0} min` : `between ${c.from || '--:--'} and ${c.to || '--:--'}`;
}

export function describeAction(a: RuleAction, devs: Device[] = [], scenes: Scene[] = []): string {
  const dev = (id?: string) => (id === ALL_PCS ? 'every PC' : nameOf(devs.find((d) => d.id === id)) || id || '?');
  switch (a.type) {
    case 'device': {
      const d = devs.find((x) => x.id === a.deviceId);
      const verb = actLabel(d || { id: '' }, a.action || '');
      const later = a.delaySec && DELAYABLE.has(a.action || '') ? ` after ${delayText(a.delaySec)}` : '';
      return `${verb} ${dev(a.deviceId)}${a.action === 'volume_set' ? ` to ${a.value ?? 0} %` : ''}${later}`;
    }
    case 'scene': return `Run ${scenes.find((s) => s.id === a.sceneId)?.name || 'a shortcut'}`;
    case 'island_alert': return `Alert: “${a.text || ''}”`;
    case 'pause_media': return a.target === 'all' ? 'Pause media on every PC' : 'Pause media here';
    case 'notifications_here': return 'Show phone notifications on this PC';
    case 'left_behind_alerts': return `${a.on ? 'Turn on' : 'Turn off'} left-behind alerts${a.deviceId ? ` on ${dev(a.deviceId)}` : ''}`;
  }
  return a.type;
}

export const summary = (r: Rule, devs: Device[] = [], scenes: Scene[] = []) =>
  [describeTrigger(r.trigger, devs), ...r.conditions.map((c) => `if ${describeCondition(c)}`)].join(', ') + ' → ' +
  (r.actions.map((a) => describeAction(a, devs, scenes)).join(', ') || 'nothing');

/** What PUT /api/rules gets: only the fields each type uses. */
export function cleanRule(r: Rule): Rule {
  const t = r.trigger, tr: RuleTrigger = { type: t.type };
  if (['leave_home', 'arrive_home', 'battery_below', 'battery_full', 'accessory_connected', 'accessory_disconnected'].includes(t.type) && t.device) tr.device = t.device;
  if (t.type.startsWith('accessory_') && t.kind) tr.kind = t.kind;
  if (t.type === 'battery_below' || t.type === 'battery_full') tr.percent = Math.round(Number(t.percent)) || (t.type === 'battery_full' ? 100 : 20);
  if (t.type === 'active_on') tr.idleMin = Math.round(Number(t.idleMin)) || 5;
  if (t.type === 'time') { tr.at = t.at || ''; tr.days = [...new Set(t.days || [])].sort((a, b) => a - b); tr.windowMin = Math.max(0, Math.round(Number(t.windowMin)) || 0); }
  const conditions = r.conditions.map((c): RuleCondition => (c.type === 'pc_idle' ? { type: 'pc_idle', min: Math.round(Number(c.min)) || 0 } : { type: 'between', from: c.from || '', to: c.to || '' }));
  const actions = r.actions.map((a): RuleAction => {
    switch (a.type) {
      case 'device': return {
        type: 'device', deviceId: a.deviceId || '', action: a.action || '',
        ...(DELAYABLE.has(a.action || '') && (a.delaySec || 0) > 0 ? { delaySec: Math.round(Number(a.delaySec)) } : {}),
        ...(a.action === 'volume_set' ? { value: Math.max(0, Math.min(100, Math.round(Number(a.value ?? 50)) || 0)) } : {}),
      };
      case 'scene': return { type: 'scene', sceneId: a.sceneId || '' };
      case 'island_alert': return { type: 'island_alert', text: (a.text || '').trim() };
      case 'pause_media': return { type: 'pause_media', target: a.target === 'all' ? 'all' : 'this' };
      case 'left_behind_alerts': return { type: 'left_behind_alerts', on: !!a.on, ...(a.deviceId ? { deviceId: a.deviceId } : {}) };
      default: return { type: a.type };
    }
  });
  return { id: r.id || '', name: r.name.trim(), enabled: !!r.enabled, trigger: tr, conditions, actions };
}

/** A problem the user can fix before saving, or ''. */
export function ruleProblem(r: Rule): string {
  if (!r.name.trim()) return 'Give the trigger a name';
  if (r.trigger.type === 'time' && !validHHMM(r.trigger.at)) return 'Pick a time';
  if (r.conditions.some((c) => c.type === 'between' && (!validHHMM(c.from) || !validHHMM(c.to)))) return 'Pick both times';
  if (r.conditions.some((c) => c.type === 'pc_idle' && !(Number(c.min) >= 1))) return 'Idle needs at least 1 min';
  if (!r.actions.length) return 'Add at least one action';
  if (r.actions.some((a) => a.type === 'device' && (!a.deviceId || !a.action))) return 'Pick a device and an action for every step';
  if (r.actions.some((a) => a.type === 'scene' && !a.sceneId)) return 'Pick a shortcut';
  if (r.actions.some((a) => a.type === 'island_alert' && !(a.text || '').trim())) return 'Write the alert text';
  return '';
}

export const newRule = (): Rule => ({ id: '', name: '', enabled: true, trigger: { type: 'leave_home' }, conditions: [], actions: [] });

// ---- ready-made templates (the user's five examples) ----
export interface Template { id: string; label: string; icon: string; hint: string; make: () => Rule[] }

export function templates(devs: Device[], selfId: string, scenes: Scene[]): Template[] {
  const pcs = devs.filter((d) => isPC(d, selfId) && !unpaired(d));
  const self = pcs.find((d) => isSelf(d, selfId));
  // "the desktop": this PC unless it is a laptop, else the first other PC that isn't one
  const desk = self && self.kind !== 'laptop' ? self : pcs.find((d) => d.kind !== 'laptop' && d.kind !== 'server');
  const night = scenes.find((s) => /good ?night|night|sleep|bed/i.test(s.name || ''));
  const rule = (name: string, trigger: RuleTrigger, actions: RuleAction[], conditions: RuleCondition[] = []): Rule =>
    ({ id: '', name, enabled: true, trigger, conditions, actions });
  return [
    {
      id: 'leave', label: 'When I leave home', icon: 'home', hint: 'Lock all PCs, turn on left-behind alerts, sleep the desktop after 10 minutes',
      make: () => [rule('When I leave home', { type: 'leave_home' }, [
        { type: 'device', deviceId: ALL_PCS, action: 'lock' },
        { type: 'left_behind_alerts', on: true },
        ...(desk ? [{ type: 'device' as const, deviceId: desk.id, action: 'sleep', delaySec: 600 }] : []),
      ])],
    },
    {
      id: 'desk', label: 'When I sit at this PC', icon: 'pointer', hint: 'Show the phone’s notifications here',
      make: () => [rule(`When I sit at ${self ? nameOf(self) : 'this PC'}`, { type: 'active_on', idleMin: 5 }, [{ type: 'notifications_here' }])],
    },
    {
      id: 'battery', label: 'Battery low / full', icon: 'battery_low', hint: 'Below 20 %: alert on the island. Full: remind you to unplug',
      make: () => [
        rule('Battery low', { type: 'battery_below', percent: 20 }, [{ type: 'island_alert', text: '{device} is at {level} % — charge it soon' }]),
        rule('Battery full', { type: 'battery_full', percent: 100 }, [{ type: 'island_alert', text: '{device} is charged — unplug it' }]),
      ],
    },
    {
      id: 'buds', label: 'Earbuds connect → pause PCs', icon: 'headphones', hint: 'When earbuds connect to your phone, pause media on your PCs',
      make: () => [rule('Earbuds on the phone', { type: 'accessory_connected', kind: 'earbuds' }, [{ type: 'pause_media', target: 'all' }])],
    },
    {
      id: 'night', label: 'Goodnight at 23:30', icon: 'moon', hint: `At 23:30, once ${self ? nameOf(self) : 'this PC'} has been idle 15 min (until 01:30): ${night ? `run ${night.name}` : 'sleep this PC'}`,
      make: () => [rule('Goodnight', { type: 'time', at: '23:30', days: [], windowMin: 120 },
        [night ? { type: 'scene', sceneId: night.id } : { type: 'device', deviceId: self?.id || selfId, action: 'sleep' }],
        [{ type: 'pc_idle', min: 15 }])],
    },
  ];
}
