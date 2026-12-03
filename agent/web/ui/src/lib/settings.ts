// SPDX-License-Identifier: GPL-3.0-or-later
// Settings categories and the search index (Settings.svelte). One category shows at a time: a sidebar on a wide
// window, a list you open on a narrow one. Deep links (ui.sheetArg, "settings:<anchor>") name a category or a row
// inside one; catOf maps either to its category.

export interface SettingsHost { mac: boolean; Here: string; login: string; hello: string }

export interface SettingsCat { id: string; label: string; icon: string; group: string; words: string }

// A setting the search finds. anchor = the row's element id without "s-"; none opens the category at its top.
export interface SettingsItem { cat: string; label: string; anchor?: string; words?: string }

// The sidebar's groups in order; '' and 'end' have no heading (About sits apart at the end).
export const GROUPS: { id: string; label: string }[] = [
  { id: '', label: '' }, { id: 'devices', label: 'Devices' }, { id: 'features', label: 'Features' }, { id: 'advanced', label: 'Advanced' }, { id: 'end', label: '' },
];

export const CATS: SettingsCat[] = [
  { id: 'general', label: 'General', icon: 'settings', group: '', words: 'this pc this mac computer' },
  { id: 'look', label: 'Appearance', icon: 'sun', group: '', words: 'look theme colour color' },
  { id: 'pair', label: 'Pair a device', icon: 'qr', group: 'devices', words: 'add new phone' },
  { id: 'paired', label: 'Paired devices', icon: 'link', group: 'devices', words: 'trust unpair' },
  { id: 'perms', label: 'Permissions', icon: 'shield', group: 'devices', words: 'privacy access allow' },
  { id: 'modules', label: 'Modules', icon: 'plug', group: 'features', words: 'features' },
  { id: 'island', label: 'Island', icon: 'app_window', group: 'features', words: 'media island notch' },
  { id: 'sync', label: 'Sync', icon: 'swap', group: 'features', words: '' },
  { id: 'focus', label: 'Focus', icon: 'moon', group: 'features', words: 'do not disturb dnd quiet' },
  { id: 'leave', label: 'Leaving', icon: 'map_pin', group: 'features', words: 'leave leaving trip travel checklist battery charge going out calendar' },
  { id: 'notes', label: 'Notes', icon: 'note', group: 'features', words: 'vault obsidian markdown files databases agents mcp' },
  { id: 'clips', label: 'Clipboard & screenshots', icon: 'clipboard', group: 'features', words: 'copy paste' },
  { id: 'conn', label: 'Connections', icon: 'wifi', group: 'advanced', words: 'network' },
  { id: 'lock', label: 'App lock', icon: 'lock', group: 'advanced', words: 'security' },
  { id: 'integrations', label: 'Integrations', icon: 'puzzle', group: 'advanced', words: 'home assistant developer mqtt' },
  { id: 'labs', label: 'Labs', icon: 'sparkles', group: 'advanced', words: 'experimental' },
  { id: 'about', label: 'About', icon: 'help', group: 'end', words: 'version' },
];

export const DEFAULT_CAT = 'general';

export function settingsItems(h: SettingsHost): SettingsItem[] {
  const os = h.mac ? 'macOS' : 'Windows';
  return [
    { cat: 'general', label: 'Name', anchor: 'name', words: 'rename' },
    { cat: 'general', label: 'Type', anchor: 'type', words: 'pc laptop kind' },
    { cat: 'general', label: h.login, anchor: 'login', words: 'autostart startup boot login' },
    { cat: 'general', label: 'Quick search', anchor: 'quick', words: 'hotkey shortcut launcher global keyboard' },
    { cat: 'look', label: 'Theme', anchor: 'theme', words: 'dark light system mode' },
    { cat: 'look', label: 'Colour', anchor: 'colour', words: 'color accent palette' },
    { cat: 'pair', label: 'Pairing code', anchor: 'pair', words: 'qr code phone tablet scan' },
    { cat: 'pair', label: 'Other PCs on your tailnet', anchor: 'agents', words: 'pc mac computer tailscale' },
    { cat: 'paired', label: 'Paired devices', anchor: 'paired', words: 'unpair remove rename label' },
    { cat: 'paired', label: 'Trust level', anchor: 'paired', words: 'trust full control ask' },
    { cat: 'paired', label: 'Hidden devices', anchor: 'hidden', words: 'hidden unhide show' },
    { cat: 'perms', label: 'Permissions', words: 'allow ask deny accessibility screen recording microphone notifications' },
    { cat: 'modules', label: 'Calls', anchor: 'm-calls', words: 'phone call answer sms text reply' },
    { cat: 'modules', label: 'Notifications', anchor: 'm-notifs', words: 'mirror sms' },
    { cat: 'modules', label: 'Notifications from other devices', anchor: 'popups-inorbit', words: 'in orbit only popup toast banner island hide keep inside phone' },
    { cat: 'modules', label: `Pop up in ${os}`, anchor: 'popups', words: 'popup toast banner important' },
    { cat: 'modules', label: 'Apps allowed to pop up', anchor: 'popups-apps', words: 'allow allowlist approved always popup toast' },
    { cat: 'modules', label: 'Quiet hours for phone notifications', anchor: 'popups-quiet', words: 'do not disturb dnd night sleep schedule silence popup toast' },
    { cat: 'modules', label: 'Pause phone notifications', anchor: 'popups-pause', words: 'snooze quiet mute silence hour tomorrow popup toast' },
    { cat: 'modules', label: 'Remote', anchor: 'm-remote', words: 'trackpad keyboard mouse' },
    { cat: 'island', label: 'Media island', anchor: 'i-media', words: 'now playing music song' },
    { cat: 'island', label: 'Call island', anchor: 'i-calls', words: 'calls fold' },
    { cat: 'island', label: 'Meeting reminders', anchor: 'i-meet', words: 'calendar meeting join' },
    { cat: 'island', label: 'Hide after', anchor: 'i-hide', words: 'tuck timeout' },
    { cat: 'island', label: 'Snooze', anchor: 'i-snooze', words: 'pause hide' },
    { cat: 'sync', label: 'Sync media across devices', anchor: 'y-media', words: 'pause play music' },
    { cat: 'sync', label: 'Sync Do Not Disturb', anchor: 'y-dnd', words: 'dnd quiet' },
    { cat: 'sync', label: 'Smart triggers', anchor: 'triggers', words: 'rules automation automate bedtime leave home battery' },
    { cat: 'focus', label: 'Calls during focus', anchor: 'f-calls', words: 'starred contacts repeat callers' },
    { cat: 'focus', label: 'Apps allowed during focus', anchor: 'f-apps', words: 'allow quiet' },
    { cat: 'notes', label: 'Vault folder', anchor: 'n-dir', words: 'notes folder location obsidian documents' },
    { cat: 'notes', label: 'Sync notes with my PCs', anchor: 'n-sync', words: 'notes vault sync files share' },
    { cat: 'notes', label: 'Notes for AI agents', anchor: 'n-ai', words: 'mcp claude codex agents notes databases' },
    { cat: 'notes', label: 'Agents on other machines', anchor: 'n-remote', words: 'remote server vm cloud laptop raspberry pi ssh tailscale agent-pair mcp claude codex agents' },
    { cat: 'notes', label: 'Orbit MCP connection', anchor: 'n-link', words: 'mcp agents allow revoke token connect claude codex' },
    { cat: 'notes', label: 'Questions from AI agents', anchor: 'n-questions', words: 'ask questions agents mcp claude codex' },
    { cat: 'notes', label: 'Quiet hours for AI agents', anchor: 'n-quiet', words: 'do not disturb dnd night sleep schedule silence agents mcp claude codex' },
    { cat: 'notes', label: 'Pause AI agents', anchor: 'n-pause', words: 'snooze quiet mute silence hour tomorrow agents mcp claude codex' },
    { cat: 'notes', label: 'Open alerts and calls over everything', anchor: 'n-fullpage', words: 'full page alert call window interrupt agents mcp' },
    { cat: 'notes', label: 'Gaming mode', anchor: 'n-gaming', words: 'game gaming play steam full screen silent quiet agents calls mcp' },
    { cat: 'notes', label: 'Gaming mode during full-screen games', anchor: 'n-gaming-auto', words: 'game gaming automatic full screen agents' },
    { cat: 'notes', label: 'Priority calls get through quiet time', anchor: 'n-quiet-priority', words: 'priority emergency sleep night quiet gaming calls agents' },
    { cat: 'notes', label: 'Muted agents', anchor: 'n-muted', words: 'mute silence block quiet agents mcp claude codex' },
    { cat: 'clips', label: 'Clipboard history', anchor: 'clips', words: 'clips copy paste' },
    { cat: 'clips', label: 'Show codes on the island', anchor: 'clips', words: 'otp one-time code sms 2fa' },
    { cat: 'clips', label: `Screenshots from ${h.Here}`, anchor: 'pcshots', words: 'screenshot send' },
    { cat: 'clips', label: 'Screenshots from phones', anchor: 'shots', words: 'screenshot folder' },
    { cat: 'conn', label: 'Tailscale', anchor: 'c-ts', words: 'vpn tailnet' },
    { cat: 'conn', label: 'Home network', anchor: 'c-lan', words: 'lan wifi local' },
    { cat: 'lock', label: 'Lock Orbit', anchor: 'lock', words: `pin password ${h.hello}` },
    { cat: 'integrations', label: 'Home Assistant', anchor: 'ha', words: 'mqtt broker smart home' },
    { cat: 'integrations', label: 'Share local ports', anchor: 'dev', words: 'developer dev server localhost port downloads' },
    { cat: 'labs', label: 'Screen view and control', anchor: 'labs', words: 'screen share remote desktop' },
    { cat: 'labs', label: 'iPhone push', anchor: 'labs-iospush', words: 'ios iphone apns push relay notifications' },
    { cat: 'about', label: 'Updates', anchor: 'version', words: 'update version' },
    { cat: 'about', label: 'Tour and what’s new', anchor: 'guide', words: 'tour quick start changelog help' },
    { cat: 'about', label: 'Run setup again', anchor: 'setup', words: 'onboarding firewall check' },
    { cat: 'about', label: 'Keyboard shortcuts', anchor: 'keys', words: 'keys hotkeys' },
    { cat: 'about', label: 'Log', anchor: 'log', words: 'log file port' },
  ];
}

// Deep-link anchors that aren't a category id themselves (the old one-page sections and their rows).
const ANCHOR_CAT: Record<string, string> = {
  pc: 'general', shots: 'clips', pcshots: 'clips', ha: 'integrations', dev: 'integrations',
};

// catOf: the category a deep link opens; '' when it names nothing.
export function catOf(anchor: string, items: SettingsItem[] = []): string {
  if (!anchor) return '';
  if (CATS.some((c) => c.id === anchor)) return anchor;
  return ANCHOR_CAT[anchor] || items.find((i) => i.anchor === anchor)?.cat || '';
}

const words = (s: string) => s.toLowerCase().replace(/[’']/g, '').split(/[^a-z0-9]+/).filter(Boolean);

// Every query word must start a word of the setting, its category, or their keywords: "dark" finds Theme,
// "pin" finds App lock, "scr rec" finds Permissions.
const hits = (q: string[], hay: string) => { const w = words(hay); return q.every((x) => w.some((y) => y.startsWith(x))); };

export interface SettingsHit { cat: SettingsCat; items: SettingsItem[] }

export function searchSettings(query: string, items: SettingsItem[]): SettingsHit[] {
  const q = words(query);
  if (!q.length) return [];
  const out: SettingsHit[] = [];
  for (const cat of CATS) {
    const found = items.filter((i) => i.cat === cat.id && hits(q, `${i.label} ${i.words || ''} ${cat.label}`));
    if (found.length || hits(q, `${cat.label} ${cat.words}`)) out.push({ cat, items: found });
  }
  return out;
}

// trustedWith is the trusted network list after "Trust this network" (PROTOCOL 20.1): net added once, and the
// entries macOS / Linux versions before 4.9 stored (adapter names such as en0, wlan0: GET /api/connections
// lan.legacy) dropped, since they name no network and match none.
export function trustedWith(networks: string[] | undefined, net: string, legacy: string[] | undefined): string[] {
  const old = new Set(legacy || []);
  return [...(networks || []).filter((x) => x !== net && !old.has(x)), net];
}
