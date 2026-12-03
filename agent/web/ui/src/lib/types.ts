// SPDX-License-Identifier: GPL-3.0-or-later
// Shapes of what the agent sends (docs/PROTOCOL.md 3, 22; docs/V3-API.md). Every field is optional on purpose:
// device data comes from other PCs and phones, so the UI never trusts that a field is there or well-formed.

export interface Battery { level: number; charging?: boolean; plugged?: boolean }
export interface Network { type?: string; ssid?: string; signal?: number; lanIp?: string; tailscaleIp?: string; latencyMs?: number }
export interface Location { lat: number; lon: number; accuracyM?: number; time?: string; source?: string }
export interface Media {
  app?: string; title?: string; artist?: string; album?: string; state?: 'playing' | 'paused' | 'stopped';
  positionMs?: number; durationMs?: number; at?: string; canPrev?: boolean; canNext?: boolean; canSeek?: boolean;
  art?: string; output?: string;
}

export type Trust = 'full' | 'control' | 'ask' | 'custom';

export interface Device {
  id: string; name?: string; kind?: string; os?: string; source?: string; agent?: boolean; online?: boolean;
  lastSeen?: string; host?: string; dns?: string; port?: number; battery?: Battery; network?: Network;
  parentId?: string; connected?: boolean; lastConnected?: string; location?: Location;
  wake?: { mac?: string; broadcast?: string }; actions?: string[]; customActions?: { id: string; label: string; output?: boolean }[];
  via?: string; note?: string; hidden?: boolean; updatedAt?: string; media?: Media;
  volume?: { level: number; muted?: boolean }; keepAwake?: boolean; pending?: { action: string; at: string };
  // v3 (docs/V3-API.md 3)
  caps?: string[]; trust?: Trust; primary?: string;
  // Do Not Disturb (docs/SYNC.md 4): dndSettable = Orbit can switch it (caps "dnd"); dndFollowing = this PC can't
  // switch Windows' own and keeps Orbit's toasts quiet for that device
  dnd?: boolean; dndSettable?: boolean; dndFollowing?: string;
}

export type ActionState = 'pending' | 'done' | 'failed';
export interface Action {
  actionId: string; device: string; action: string; state: ActionState;
  message?: string; error?: string; undoUntil?: string;
}

export type CallState = 'ringing' | 'answering' | 'active' | 'ended';
export interface Call {
  phoneId: string; phoneName?: string; callId?: string; name?: string; number?: string; incoming?: boolean;
  state: CallState; since?: string;
}

export interface FeedItem {
  id: string; from?: string; fromName?: string; time?: string; key?: string; pkg?: string; app?: string;
  title?: string; text?: string; category?: string; actions?: NotifAction[];
}

// One button of a phone notification (PROTOCOL 47): index on the phone, reply = it takes typed text.
export interface NotifAction { index: number; title: string; reply?: boolean; hint?: string }

export interface Modules { calls: boolean; notifications: boolean; remote: boolean }
// Media island and sync settings (docs/SYNC.md 1, 2a).
export interface IslandPos { monitor: string; x: number; y: number }
export interface Island {
  media: boolean; thisPc: boolean; snoozeUntil: string | null; snoozedDevices: string[]; pos: IslandPos | null;
  hideAfter: number; callHideAfter: number; bar: boolean; reveal: boolean; popUp: boolean; // quiet island (2a)
  shortcuts: boolean; // Home's shortcuts on the island (SYNC 2b)
  opening: Opening; // the Mac Island's opening style (SYNC 2a)
  side: Side; // where on the top edge the Mac Island sits (SYNC 2a)
  width: IslandWidth; // how wide the open island is
  inShare: boolean; // both islands show in screen shares and recordings (off: hidden)
  timerPill: boolean; // a small pill with the time left stays while a timer runs or focus is on (SYNC 2d)
  layout: IslandLayout; // how the Windows island looks (SYNC 2a)
  batteryRing: boolean; // one ring with every device's battery (SYNC 2e); off wherever batteryRingAt points
  batteryRingAt: RingPlace; // where it shows: in the taskbar (the default) or on the island (Windows)
  floatShortcuts: boolean; // the shortcuts float in their own pill beside the open island
}
export type IslandLayout = 'minimal' | 'compact' | 'classic';
export type RingPlace = 'island' | 'taskbar';
export type IslandWidth = 'normal' | 'wide' | 'wider';
export type Opening = 'classic' | 'swell' | 'bouncy' | 'snappy';
export type Side = 'center' | 'left' | 'right';
export interface SyncFlags { media: boolean; dnd: boolean }

// Quiet: when one kind of notification is not shown (lib/quiet.ts): daily hours ("22:00" to "07:00", this PC's
// clock; to earlier than from = past midnight), a pause until a time, or both.
export interface Quiet { hours?: boolean; from?: string; to?: string; until?: string }

export interface Config {
  name?: string; kind?: string; autostart?: boolean; lanAuto?: boolean; leftHomeNotice?: boolean;
  popups?: { mode?: string; apps?: string[]; quiet?: Quiet; inOrbitOnly?: boolean }; // PROTOCOL 33
  lan?: { enabled?: boolean; port?: number; networks?: string[]; anyNetwork?: boolean; full?: boolean };
  labs?: { screen?: boolean; iosPush?: boolean }; modules?: Partial<Modules>; lock?: { mode?: string }; lanPrompt?: boolean;
  island?: Partial<Island>; sync?: Partial<SyncFlags> & { at?: string };
  [k: string]: unknown;
}

export interface SceneStep { deviceId: string; action: string; delaySec?: number; value?: number }
export interface Scene { id: string; name: string; icon?: string; steps: SceneStep[] }

export interface Paired {
  id: string; name: string; kind?: string; os?: string; host?: string; agent?: boolean; mutual?: boolean;
  perms?: Record<string, string>; trust?: Trust; pairedAt?: string; lastSeen?: string;
}

export interface SmsMessage { body: string; time: string; inbound: boolean }
export interface SmsThread { threadId?: string; address: string; name?: string; messages: SmsMessage[] }

// --- timers/focus/calendar (PROTOCOL 25) ---
export interface Timer {
  id: string; label: string; minutes: number; pomodoro: boolean; state: 'running' | 'paused' | 'done'; phase: number;
  ends?: string; left: number; by: string; at: string; focus: boolean;
}
export interface FocusState { on: boolean; device?: string; since?: string; timer?: string }
export interface CalendarEvent { id: string; title: string; start: string; end: string; location?: string; url?: string; busy?: boolean }
// island.meetings / island.meetingLead live in Config.island (read with timers.ts meetingOf)
// --- end timers/focus/calendar ---
